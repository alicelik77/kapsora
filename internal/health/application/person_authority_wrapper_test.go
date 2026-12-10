package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/health/application"
	healthgw "github.com/celikbros/kapsora/internal/health/infrastructure/gateway"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	servicerequestapp "github.com/celikbros/kapsora/internal/servicerequest/application"
)

// An AppAny account may be a member and a case manager at once. The case command's
// tenant grant independently authorizes opening a stay for another person, while
// the same context cannot use its member-only request read grant to read that file.
func TestDualRoleCaseManagerKeepsInternalRequestAuthoritySeparate(t *testing.T) {
	f := newStayFixture(t)
	caseID := f.newCase(t, f.provider)

	rc := f.rc()
	rc.App = identity.AppAny
	rc.PersonID = uuid.NullUUID{UUID: uuid.New(), Valid: true}
	rc.SelfPersonID = rc.PersonID
	rc.Scopes = []identity.Scope{{Type: identity.ScopePerson, ID: rc.PersonID}}
	rc.Permissions[servicerequestapp.PermissionRead] = struct{}{}
	rc.PermissionScopes[servicerequestapp.PermissionRead] = []identity.Scope{{Type: identity.ScopePerson, ID: rc.PersonID}}
	rc.NonPersonPermissions = map[string]struct{}{
		application.PermissionCaseManage: {},
		application.PermissionCaseRead:   {},
	}

	stay, err := f.health.CreateStay(context.Background(), rc, application.NewStayInput{
		CaseID: caseID, ProviderOrganizationID: f.provider,
		AdmissionAt: f.clock(), EstimatedDays: 3,
	}, application.AccessRequest{})
	if err != nil {
		t.Fatalf("case manager create stay with delegated request authority: %v", err)
	}
	if stay.Stay.ServiceRequestID == uuid.Nil {
		t.Fatal("stay has no service request")
	}
	if _, err := f.requests.Get(context.Background(), rc, stay.Stay.ServiceRequestID); !errors.Is(err, servicerequestapp.ErrRequestNotFound) {
		t.Fatalf("direct member-only request read = %v, want hidden foreign request", err)
	}

	reviewer := f.reviewerRC()
	request, err := f.requests.Get(context.Background(), reviewer, stay.Stay.ServiceRequestID)
	if err != nil {
		t.Fatalf("review request: %v", err)
	}
	if _, err := f.requests.Approve(context.Background(), reviewer, request.Request.ID,
		servicerequestapp.DecisionInput{
			ReasonCode: "MEDICALLY_NECESSARY", ExpectedVersion: request.Request.RowVersion,
		}); err != nil {
		t.Fatalf("approve request: %v", err)
	}

	authorizations := healthgw.NewAuthorizations(f.authorizations)
	var authorizationID uuid.UUID
	err = db.WithTenantTx(context.Background(), f.pool, db.TenantContext{TenantID: f.tenant},
		func(ctx context.Context, tx pgx.Tx) error {
			ref, err := authorizations.CreateForRequestInTx(ctx, tx, rc, application.StayAuthorizationInput{
				RequestID: request.Request.ID, ValidFrom: f.clock(),
				ValidTo: f.clock().AddDate(0, 0, 3), IdempotencyKey: "dual-role-stay-hold",
			})
			if err != nil {
				return err
			}
			authorizationID = ref.ID
			return authorizations.ExtendValidityInTx(ctx, tx, rc, ref.ID,
				f.clock().AddDate(0, 0, 4), "EXTENSION_APPROVED")
		})
	if err != nil {
		t.Fatalf("case manager authorize and extend foreign stay: %v", err)
	}
	if _, err := f.authorizations.Get(context.Background(), rc, authorizationID); !errors.Is(err, authorizationapp.ErrAuthorizationNotFound) {
		t.Fatalf("direct member-only authorization read = %v, want hidden foreign authorization", err)
	}
}
