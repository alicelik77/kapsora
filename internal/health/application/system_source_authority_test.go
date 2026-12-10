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

// A decided request alone cannot fund a stay. The actorless gateway must prove the
// locked stay's person and provider before the ordinary outbox delivery takes its hold.
func TestStayDecisionSystemSourceRejectsWrongOwnerWithoutFunding(t *testing.T) {
	f := newStayFixture(t)
	caseID := f.newCase(t, f.provider)
	stay := f.mustCreateStay(t, caseID, 3)
	reviewer := f.reviewerRC()
	request, err := f.requests.Get(context.Background(), reviewer, stay.Stay.ServiceRequestID)
	if err != nil {
		t.Fatalf("read request: %v", err)
	}
	if _, err := f.requests.Approve(context.Background(), reviewer, request.Request.ID,
		servicerequestapp.DecisionInput{
			ReasonCode: "MEDICALLY_NECESSARY", ExpectedVersion: request.Request.RowVersion,
		}); err != nil {
		t.Fatalf("approve request: %v", err)
	}

	before := f.balances(t)
	worker := healthgw.NewAuthorizations(f.authorizations)
	source := application.StayAuthorizationSource{
		Kind: application.StayAuthorizationSourceStay, SourceID: stay.Stay.ID,
		RequestID: stay.Stay.ServiceRequestID, PersonID: stay.Stay.PersonID,
		ProviderOrganizationID: stay.Stay.ProviderOrganizationID,
	}
	for _, mismatch := range []string{"person", "provider"} {
		claimed := source
		switch mismatch {
		case "person":
			claimed.PersonID = uuid.New()
		case "provider":
			claimed.ProviderOrganizationID = uuid.New()
		}
		err := db.WithTenantTx(context.Background(), f.pool, db.TenantContext{TenantID: f.tenant},
			func(ctx context.Context, tx pgx.Tx) error {
				_, callErr := worker.CreateForRequestSystemInTx(ctx, tx,
					identity.RequestContext{TenantID: f.tenant}, application.StayAuthorizationInput{
						RequestID: source.RequestID, ValidFrom: stay.Stay.AdmissionAt,
						ValidTo: stay.Stay.ExpectedDischargeAt, IdempotencyKey: "bad-source-" + mismatch,
					}, claimed)
				return callErr
			})
		if !errors.Is(err, authorizationapp.ErrRequestNotFound) {
			t.Fatalf("%s source mismatch = %v, want hidden request", mismatch, err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM service.authorization WHERE tenant_id = $1`, f.tenant); n != 0 {
		t.Fatalf("authorizations after source refusals = %d, want 0", n)
	}
	after := f.balances(t)
	if before.Reserved.Cmp(after.Reserved) != 0 {
		t.Fatalf("reserved changed on source refusal: %s -> %s", before.Reserved, after.Reserved)
	}

	f.deliverDecisions(t)
	if n := f.count(t, `SELECT count(*) FROM service.authorization WHERE tenant_id = $1`, f.tenant); n != 1 {
		t.Fatalf("authorizations after valid worker delivery = %d, want 1", n)
	}
	f.assertConservation(t)
}
