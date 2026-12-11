package accommodationhttp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	servicerequestapp "github.com/celikbros/kapsora/internal/servicerequest/application"
	servicerequestdomain "github.com/celikbros/kapsora/internal/servicerequest/domain"
)

func pendingBookingForWithdrawal(t *testing.T, s *server, roomTypes ...uuid.UUID) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	roomType := s.roomType
	if len(roomTypes) > 0 {
		roomType = roomTypes[0]
	}
	held, err := s.svc.CreateHold(ctx, s.memberContext(), s.holdInput(s.person, roomType))
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := s.svc.ConfirmBooking(ctx, s.memberContext(), held.Booking.ID)
	if err != nil || confirmed.Booking.ServiceRequestID == nil || confirmed.Booking.Status != "PENDING_APPROVAL" {
		t.Fatalf("pending booking: status=%s err=%v", confirmed.Booking.Status, err)
	}
	return held.Booking.ID, *confirmed.Booking.ServiceRequestID
}

func bookingOnlyContext(s *server, desk bool) identity.RequestContext {
	if desk {
		rc := s.deskContext()
		rc.App = identity.AppProvider
		rc.Permissions = map[string]struct{}{"accommodation.booking.manage": {}}
		grant := identity.Scope{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: s.providerOr, Valid: true}}
		rc.Scopes = []identity.Scope{grant}
		rc.PermissionScopes = map[string][]identity.Scope{"accommodation.booking.manage": {grant}}
		return rc
	}
	rc := s.memberContext()
	rc.App = identity.AppMember
	rc.Permissions = map[string]struct{}{"accommodation.booking.create": {}}
	rc.PermissionScopes = map[string][]identity.Scope{
		"accommodation.booking.create": {{Type: identity.ScopePerson, ID: rc.PersonID}},
	}
	return rc
}

func requestAndBookingStatus(t *testing.T, s *server, bookingID, requestID uuid.UUID) (string, string, int) {
	t.Helper()
	ctx, cancel := s.h.Ctx()
	defer cancel()
	var requestStatus, bookingStatus string
	var cancellations int
	if err := s.h.Admin.QueryRow(ctx, `SELECT status FROM service.service_request WHERE tenant_id=$1 AND id=$2`,
		s.tenant, requestID).Scan(&requestStatus); err != nil {
		t.Fatal(err)
	}
	if err := s.h.Admin.QueryRow(ctx, `SELECT status FROM accommodation.booking WHERE tenant_id=$1 AND id=$2`,
		s.tenant, bookingID).Scan(&bookingStatus); err != nil {
		t.Fatal(err)
	}
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM workflow.status_event
		WHERE tenant_id=$1 AND aggregate_id=$2 AND transition_code='CANCEL'`,
		s.tenant, requestID).Scan(&cancellations); err != nil {
		t.Fatal(err)
	}
	return requestStatus, bookingStatus, cancellations
}

func TestBookingOnlyGrantWithdrawsItsPendingRequest(t *testing.T) {
	for _, desk := range []bool{false, true} {
		name := "member_create"
		if desk {
			name = "provider_manage"
		}
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			s.putLodgingTerms(t)
			bookingID, requestID := pendingBookingForWithdrawal(t, s)
			rc := bookingOnlyContext(s, desk)
			if _, err := s.requests.Get(context.Background(), rc, requestID); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
				t.Fatalf("public request read with booking-only grant = %v", err)
			}
			if _, err := s.requests.Cancel(context.Background(), rc, requestID,
				servicerequestapp.ReasonInput{ReasonCode: "BOOKING_CANCEL", ExpectedVersion: 1}); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
				t.Fatalf("public request cancel with booking-only grant = %v", err)
			}
			if _, err := s.svc.CancelBooking(context.Background(), rc, bookingID, ""); err != nil {
				t.Fatalf("source-bound booking cancel = %v", err)
			}
			requestStatus, bookingStatus, events := requestAndBookingStatus(t, s, bookingID, requestID)
			if requestStatus != servicerequestdomain.StatusCancelled || bookingStatus != "CANCELLED" || events != 1 {
				t.Fatalf("withdrawal: request=%s booking=%s events=%d", requestStatus, bookingStatus, events)
			}
			if _, err := s.svc.CancelBooking(context.Background(), rc, bookingID, ""); err == nil {
				t.Fatal("duplicate booking cancellation accepted")
			}
			_, _, events = requestAndBookingStatus(t, s, bookingID, requestID)
			if events != 1 {
				t.Fatalf("duplicate cancellation produced %d request events", events)
			}
		})
	}
}

func TestResolvedProviderReservationRoleWithdrawsItsPendingRequest(t *testing.T) {
	s := newServer(t)
	s.putLodgingTerms(t)
	bookingID, requestID := pendingBookingForWithdrawal(t, s)
	ctx := context.Background()
	provisioner := identityapp.NewProvisioner(identitypg.NewProvisioningRepository(s.h.App), nil)
	if _, err := provisioner.SyncSystemRoles(ctx, s.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := provisioner.GrantRole(ctx, identityapp.GrantRoleInput{
		TenantID: s.tenant, ActorID: s.actor, RoleCode: "PROVIDER_RESERVATION",
		ScopeType: identityapp.ScopeOrganization,
		ScopeID:   uuid.NullUUID{UUID: s.providerOr, Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	authorizer := identityapp.NewAuthorizer(identitypg.NewAuthorizationRepository(s.h.App),
		identitypg.NewSessionStore(s.h.App), nil, nil)
	rc, err := authorizer.ResolveTenantContext(ctx, identity.Session{
		ID: "booking-cancel-role-test", ActorID: s.actor,
		ActiveTenantID: uuid.NullUUID{UUID: s.tenant, Valid: true},
	}, s.tenant, identity.AppProvider, "booking-cancel-role-test")
	if err != nil {
		t.Fatal(err)
	}
	if !rc.Has("accommodation.booking.manage") || rc.Has("service_request.read") ||
		rc.Has("service_request.cancel") {
		t.Fatalf("resolved provider reservation permissions: booking manage=%v request read=%v cancel=%v",
			rc.Has("accommodation.booking.manage"), rc.Has("service_request.read"),
			rc.Has("service_request.cancel"))
	}
	if _, err := s.svc.CancelBooking(ctx, rc, bookingID, ""); err != nil {
		t.Fatalf("resolved provider reservation cancellation = %v", err)
	}
	requestStatus, bookingStatus, events := requestAndBookingStatus(t, s, bookingID, requestID)
	if requestStatus != servicerequestdomain.StatusCancelled || bookingStatus != "CANCELLED" || events != 1 {
		t.Fatalf("resolved role withdrawal: request=%s booking=%s events=%d", requestStatus, bookingStatus, events)
	}
}

func TestBookingWithdrawalRejectsUnprovenAndMalformedSources(t *testing.T) {
	s := newServer(t)
	s.grantNights(t, 10)
	s.putLodgingTerms(t)
	s.openAllotment(t, s.gapRoomType, 10)
	firstBooking, firstRequest := pendingBookingForWithdrawal(t, s)
	secondBooking, secondRequest := pendingBookingForWithdrawal(t, s, s.gapRoomType)
	rc := bookingOnlyContext(s, true)
	withdraw := func(bookingID, requestID uuid.UUID, caller identity.RequestContext) error {
		return s.requests.CancelForBooking(context.Background(), caller,
			servicerequestapp.BookingCancellationSource{BookingID: bookingID, RequestID: requestID},
			"BOOKING_CANCEL", nil)
	}
	for _, pair := range [][2]uuid.UUID{
		{firstBooking, secondRequest}, {secondBooking, firstRequest},
		{uuid.New(), firstRequest}, {firstBooking, uuid.New()},
	} {
		if err := withdraw(pair[0], pair[1], rc); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
			t.Fatalf("unproven source %s/%s = %v", pair[0], pair[1], err)
		}
	}
	wrongProvider := bookingOnlyContext(s, true)
	wrongProvider.PermissionScopes["accommodation.booking.manage"] = []identity.Scope{{
		Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: s.otherOr, Valid: true},
	}}
	if err := withdraw(firstBooking, firstRequest, wrongProvider); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
		t.Fatalf("foreign provider grant = %v", err)
	}
	wrongProvider.PermissionScopes["accommodation.booking.manage"] = []identity.Scope{{
		Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: uuid.Nil, Valid: true},
	}}
	if err := withdraw(firstBooking, firstRequest, wrongProvider); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
		t.Fatalf("zero provider grant = %v", err)
	}
	mixed := bookingOnlyContext(s, true)
	mixed.App = identity.AppAny
	mixed.Permissions["service_request.read"] = struct{}{}
	mixed.Permissions["service_request.cancel"] = struct{}{}
	mixed.PermissionScopes["accommodation.booking.manage"] = []identity.Scope{{
		Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: s.otherOr, Valid: true},
	}}
	mixed.PermissionScopes["service_request.read"] = []identity.Scope{{
		Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: s.providerOr, Valid: true},
	}}
	mixed.PermissionScopes["service_request.cancel"] = []identity.Scope{{
		Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: s.providerOr, Valid: true},
	}}
	if err := withdraw(firstBooking, firstRequest, mixed); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
		t.Fatalf("booking B plus ordinary request A grants = %v", err)
	}
	foreignTenant := bookingOnlyContext(s, true)
	foreignTenant.TenantID = uuid.New()
	if err := withdraw(firstBooking, firstRequest, foreignTenant); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
		t.Fatalf("foreign tenant source = %v", err)
	}
	member := bookingOnlyContext(s, false)
	member.PersonID = uuid.NullUUID{}
	if err := withdraw(firstBooking, firstRequest, member); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
		t.Fatalf("member without binding = %v", err)
	}
	foreignPerson := bookingOnlyContext(s, false)
	foreignPerson.PersonID = uuid.NullUUID{UUID: uuid.New(), Valid: true}
	foreignPerson.PermissionScopes["accommodation.booking.create"] = []identity.Scope{{
		Type: identity.ScopePerson, ID: foreignPerson.PersonID,
	}}
	if err := withdraw(firstBooking, firstRequest, foreignPerson); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
		t.Fatalf("foreign person source = %v", err)
	}
	for _, pair := range [][2]uuid.UUID{{firstBooking, firstRequest}, {secondBooking, secondRequest}} {
		requestStatus, bookingStatus, events := requestAndBookingStatus(t, s, pair[0], pair[1])
		if requestStatus != servicerequestdomain.StatusPendingReview || bookingStatus != "PENDING_APPROVAL" || events != 0 {
			t.Fatalf("denial changed source: request=%s booking=%s events=%d", requestStatus, bookingStatus, events)
		}
	}
	// The schema has no unique booking.service_request_id constraint. Reject a
	// duplicated persisted source instead of accepting either booking as proof.
	ctx, cancel := s.h.Ctx()
	defer cancel()
	if _, err := s.h.Admin.Exec(ctx, `UPDATE accommodation.booking SET service_request_id=$3
		WHERE tenant_id=$1 AND id=$2`, s.tenant, secondBooking, firstRequest); err != nil {
		t.Fatal(err)
	}
	if err := withdraw(firstBooking, firstRequest, rc); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
		t.Fatalf("duplicate persisted booking source = %v", err)
	}
}

func TestBookingWithdrawalRetryAfterBookingWriteFailure(t *testing.T) {
	s := newServer(t)
	s.putLodgingTerms(t)
	bookingID, requestID := pendingBookingForWithdrawal(t, s)
	rc := bookingOnlyContext(s, false)
	s.h.AdminExec(`CREATE FUNCTION accommodation.i1004_refuse_booking_cancel() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.status='CANCELLED' THEN RAISE EXCEPTION 'synthetic booking cancel failure'; END IF; RETURN NEW; END $$`)
	s.h.AdminExec(`CREATE TRIGGER i1004_refuse_booking_cancel BEFORE UPDATE ON accommodation.booking
		FOR EACH ROW EXECUTE FUNCTION accommodation.i1004_refuse_booking_cancel()`)
	if _, err := s.svc.CancelBooking(context.Background(), rc, bookingID, ""); err == nil {
		t.Fatal("booking cancellation unexpectedly succeeded under write failure")
	}
	requestStatus, bookingStatus, events := requestAndBookingStatus(t, s, bookingID, requestID)
	if requestStatus != servicerequestdomain.StatusCancelled || bookingStatus != "PENDING_APPROVAL" || events != 1 {
		t.Fatalf("failed booking write: request=%s booking=%s events=%d", requestStatus, bookingStatus, events)
	}
	s.h.AdminExec(`DROP TRIGGER i1004_refuse_booking_cancel ON accommodation.booking`)
	if _, err := s.svc.CancelBooking(context.Background(), rc, bookingID, ""); err != nil {
		t.Fatalf("retry booking cancellation = %v", err)
	}
	requestStatus, bookingStatus, events = requestAndBookingStatus(t, s, bookingID, requestID)
	if requestStatus != servicerequestdomain.StatusCancelled || bookingStatus != "CANCELLED" || events != 1 {
		t.Fatalf("retry result: request=%s booking=%s events=%d", requestStatus, bookingStatus, events)
	}
}

func TestBookingWithdrawalProvenDecidedSourceIsNoop(t *testing.T) {
	s := newServer(t)
	s.putLodgingTerms(t)
	bookingID, requestID := pendingBookingForWithdrawal(t, s)
	s.decideRequest(t, requestID, servicerequestdomain.StatusRejected)
	rc := bookingOnlyContext(s, false)
	if err := s.requests.CancelForBooking(context.Background(), rc,
		servicerequestapp.BookingCancellationSource{BookingID: bookingID, RequestID: requestID},
		"BOOKING_CANCEL", nil); err != nil {
		t.Fatalf("proven rejected source no-op = %v", err)
	}
	requestStatus, bookingStatus, events := requestAndBookingStatus(t, s, bookingID, requestID)
	if requestStatus != servicerequestdomain.StatusRejected || bookingStatus != "PENDING_APPROVAL" || events != 0 {
		t.Fatalf("decided no-op: request=%s booking=%s cancellationEvents=%d", requestStatus, bookingStatus, events)
	}
	if _, err := s.svc.CancelBooking(context.Background(), rc, bookingID, ""); err != nil {
		t.Fatalf("cancel booking after proven request decision = %v", err)
	}
	requestStatus, bookingStatus, events = requestAndBookingStatus(t, s, bookingID, requestID)
	if requestStatus != servicerequestdomain.StatusRejected || bookingStatus != "CANCELLED" || events != 0 {
		t.Fatalf("decided cancellation: request=%s booking=%s cancellationEvents=%d", requestStatus, bookingStatus, events)
	}
}

func TestBookingWithdrawalSerializesWithRequestReview(t *testing.T) {
	for _, winner := range []string{"review", "withdrawal"} {
		t.Run(winner, func(t *testing.T) {
			s := newServer(t)
			s.putLodgingTerms(t)
			bookingID, requestID := pendingBookingForWithdrawal(t, s)
			request, err := s.requests.Get(context.Background(), s.deskContext(), requestID)
			if err != nil {
				t.Fatal(err)
			}
			lock, err := s.h.Admin.Begin(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lock.Rollback(context.Background()) }()
			if _, err := lock.Exec(context.Background(), `SELECT id FROM service.service_request
				WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, s.tenant, requestID); err != nil {
				t.Fatal(err)
			}
			waitForWaiters := func(want int) {
				t.Helper()
				for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
					var n int
					if err := s.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
						WHERE datname=current_database() AND pid<>pg_backend_pid()
						  AND wait_event_type='Lock' AND query ILIKE '%service.service_request%'`).Scan(&n); err != nil {
						t.Fatal(err)
					}
					if n >= want {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Fatalf("only %d request lock waiters observed", want-1)
			}
			approve := make(chan error, 1)
			startApprove := func() {
				go func() {
					_, err := s.requests.Approve(context.Background(), s.deskContext(), requestID,
						servicerequestapp.DecisionInput{ReasonCode: "TEST",
							ExpectedVersion: request.Request.RowVersion})
					approve <- err
				}()
			}
			withdraw := make(chan error, 1)
			startWithdraw := func() {
				go func() {
					_, err := s.svc.CancelBooking(context.Background(), bookingOnlyContext(s, false), bookingID, "")
					withdraw <- err
				}()
			}
			if winner == "review" {
				startApprove()
				waitForWaiters(1)
				startWithdraw()
			} else {
				startWithdraw()
				waitForWaiters(1)
				startApprove()
			}
			waitForWaiters(2)
			if err := lock.Rollback(context.Background()); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-approve:
				if winner == "review" && err != nil {
					t.Fatalf("review-first decision = %v", err)
				}
				if winner == "withdrawal" && !errors.Is(err, servicerequestapp.ErrTransitionInvalid) {
					t.Fatalf("withdrawal-first review = %v, want transition invalid", err)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("review did not finish after request lock release")
			}
			select {
			case err := <-withdraw:
				if err != nil {
					t.Fatalf("booking cancellation after lock race = %v", err)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("withdrawal did not finish after request lock release")
			}
			requestStatus, bookingStatus, events := requestAndBookingStatus(t, s, bookingID, requestID)
			wantRequest, wantEvents := servicerequestdomain.StatusApproved, 0
			if winner == "withdrawal" {
				wantRequest, wantEvents = servicerequestdomain.StatusCancelled, 1
			}
			if requestStatus != wantRequest || bookingStatus != "CANCELLED" || events != wantEvents {
				t.Fatalf("%s wins: request=%s booking=%s cancel events=%d", winner,
					requestStatus, bookingStatus, events)
			}
		})
	}
}
