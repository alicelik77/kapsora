package accommodationhttp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/accommodation/application"
	accommodationdomain "github.com/celikbros/kapsora/internal/accommodation/domain"
	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	servicerequestdomain "github.com/celikbros/kapsora/internal/servicerequest/domain"
)

// A member's booking grant owns confirmation's request create/submit. The worker then
// funds the approved request from persisted booking evidence without an actor grant.
func TestBookingConfirmationDelegatesOnlyBookingAuthority(t *testing.T) {
	s := newServer(t)
	s.grantNights(t, 10)
	s.putLodgingTerms(t)
	s.clock.At(t, insideFreeWindow)
	ctx, cancel := s.h.Ctx()
	defer cancel()
	member := s.memberContext()
	for _, permission := range []string{
		"service_request.create", "service_request.submit", "authorization.manage",
	} {
		delete(member.Permissions, permission)
		delete(member.PermissionScopes, permission)
	}
	held, err := s.svc.CreateHold(ctx, member, s.holdInput(s.person, s.roomType))
	if err != nil {
		t.Fatalf("hold with booking authority: %v", err)
	}
	confirmed, err := s.svc.ConfirmBooking(ctx, member, held.Booking.ID)
	if err != nil {
		t.Fatalf("confirm with booking authority: %v", err)
	}
	if confirmed.Booking.ServiceRequestID == nil {
		t.Fatal("confirmation raised no request")
	}
	s.decideRequest(t, *confirmed.Booking.ServiceRequestID, servicerequestdomain.StatusApproved)
	s.deliverDecision(t, *confirmed.Booking.ServiceRequestID)
	final, err := s.svc.GetBooking(ctx, s.deskContext(), held.Booking.ID)
	if err != nil {
		t.Fatalf("read worker result: %v", err)
	}
	if final.Booking.Status != accommodationdomain.BookingConfirmed ||
		final.Booking.AuthorizationID == nil || final.Booking.VoucherID == nil {
		t.Fatalf("worker result = status %s, authorization %v, voucher %v",
			final.Booking.Status, final.Booking.AuthorizationID, final.Booking.VoucherID)
	}
	s.assertConservation(t, "after booking-only delegation and actorless decision")
}

// Initial issue has a separate actorless source contract. A forged provider cannot
// mint a second voucher even when it names a real confirmed booking and hold.
func TestBookingInitialVoucherSystemSourceRejectsWrongProvider(t *testing.T) {
	s := newServer(t)
	s.grantNights(t, 10)
	s.putLodgingTerms(t)
	s.clock.At(t, insideFreeWindow)
	booking := s.confirmBooking(t, s.person, s.roomType)
	if booking.Booking.AuthorizationID == nil || booking.Booking.ServiceRequestID == nil {
		t.Fatal("confirmed booking lacks request or authorization")
	}
	ctx, cancel := s.h.Ctx()
	defer cancel()
	var before int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM service.voucher WHERE tenant_id=$1`,
		s.tenant).Scan(&before); err != nil {
		t.Fatalf("count vouchers: %v", err)
	}
	err := db.WithTenantTx(ctx, s.h.App, db.TenantContext{TenantID: s.tenant},
		func(ctx context.Context, tx pgx.Tx) error {
			_, callErr := s.deps.Authorizations.IssueInitialVoucher(ctx, tx,
				identity.RequestContext{TenantID: s.tenant}, application.BookingVoucherInput{
					AuthorizationID: *booking.Booking.AuthorizationID,
					ValidFrom:       booking.Booking.CheckIn,
					ValidTo:         booking.Booking.CheckOut.Add(24 * time.Hour),
				}, application.BookingDecisionSource{
					BookingID:              booking.Booking.ID,
					RequestID:              *booking.Booking.ServiceRequestID,
					PersonID:               booking.Booking.PersonID,
					ProviderOrganizationID: uuid.New(),
				})
			return callErr
		})
	if !errors.Is(err, authorizationapp.ErrRequestNotFound) {
		t.Fatalf("forged provider = %v, want hidden request", err)
	}
	var after int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM service.voucher WHERE tenant_id=$1`,
		s.tenant).Scan(&after); err != nil {
		t.Fatalf("count vouchers after denial: %v", err)
	}
	if after != before {
		t.Fatalf("voucher rows changed on source denial: %d -> %d", before, after)
	}
	if _, err := s.svc.IssueBookingVoucher(ctx, s.memberContext(), booking.Booking.ID); err != nil {
		t.Fatalf("interactive rotation after worker source denial: %v", err)
	}
	s.assertConservation(t, "after source denial and interactive voucher rotation")
}
