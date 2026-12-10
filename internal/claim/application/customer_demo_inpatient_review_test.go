package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/claim/application"
	claimdomain "github.com/celikbros/kapsora/internal/claim/domain"
	servicerequestapp "github.com/celikbros/kapsora/internal/servicerequest/application"
	servicerequestdomain "github.com/celikbros/kapsora/internal/servicerequest/domain"
)

// The ordinary claim fixture already has a published NIGHT mapping, tariff and real
// authorization account for f.inpatient. Changing only the catalogue code exercises
// the configured demo service without weakening those business preconditions.
func dedicatedInpatientService(t *testing.T, f *fixture) {
	t.Helper()
	f.h.AdminExec(`UPDATE catalog.service_definition SET code='REVIEW_DEMO_INPATIENT_DAY' WHERE id=$1`, f.inpatient)
}

func TestDedicatedInpatientServiceSourcesClaimAndConsumesOnlyActualNights(t *testing.T) {
	f := newFixture(t)
	dedicatedInpatientService(t, f)
	caseID, _, original, extension := f.inpatientStayFixture(t, 6)
	source, err := f.claims.GetCaseSource(context.Background(), f.providerRC(), caseID)
	if err != nil {
		t.Fatalf("dedicated inpatient case source: %v", err)
	}
	if len(source.Lines) != 1 || source.Lines[0].ServiceID != f.inpatient ||
		source.Lines[0].Code != "REVIEW_DEMO_INPATIENT_DAY" || source.Lines[0].Quantity != "6.000000" {
		t.Fatalf("dedicated inpatient source lines = %+v", source.Lines)
	}
	draft, err := f.claims.CreateFromCase(context.Background(), f.providerRC(), caseID,
		source.RowVersion, []application.CaseCharge{{ServiceID: f.inpatient, Quantity: "6", LineAmount: "2400"}})
	if err != nil {
		t.Fatalf("draft dedicated inpatient claim: %v", err)
	}
	submitted := submitClaim(t, f, draft)
	if submitted.Claim.Status != claimdomain.StatusApproved {
		t.Fatalf("dedicated inpatient claim status = %s, want APPROVED", submitted.Claim.Status)
	}
	if got := f.consumedTotal(t, original); got != "5" {
		t.Fatalf("original authorization consumed %s, want 5", got)
	}
	if got := f.consumedTotal(t, extension); got != "1" {
		t.Fatalf("extension authorization consumed %s, want 1", got)
	}
	ready, err := f.claims.InvoiceReadiness(context.Background(), f.financialRC(), submitted.Claim.ID)
	if err != nil || !ready.Ready || ready.ApprovedTotal != "2400" {
		t.Fatalf("dedicated inpatient invoice readiness = %+v, err %v", ready, err)
	}
}

func TestMixedInpatientAuthorizationServiceDoesNotConsumeEitherHold(t *testing.T) {
	f := newFixture(t)
	dedicatedInpatientService(t, f)
	caseID, stayID, original, extension := f.inpatientStayFixture(t, 6)
	wrong := f.authorizeService(t, f.physio, "SESSION", "3")
	var wrongRequest uuid.UUID
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT request_id FROM service.authorization WHERE id=$1`, wrong).Scan(&wrongRequest); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`UPDATE health.stay_extension SET authorization_id=$1, service_request_id=$2
		WHERE tenant_id=$3 AND stay_id=$4`, wrong, wrongRequest, f.tenant, stayID)
	source, err := f.claims.GetCaseSource(context.Background(), f.providerRC(), caseID)
	if err != nil || len(source.Lines) != 1 {
		t.Fatalf("original inpatient source = %+v, err %v; want one line", source.Lines, err)
	}
	draft, err := f.claims.CreateFromCase(context.Background(), f.providerRC(), caseID,
		source.RowVersion, []application.CaseCharge{{ServiceID: f.inpatient, Quantity: "6", LineAmount: "2400"}})
	if err != nil {
		t.Fatalf("draft claim before extension lineage check: %v", err)
	}
	submitted, err := f.claims.Submit(context.Background(), f.providerRC(), draft.Claim.ID,
		draft.Claim.RowVersion, application.AccessRequest{})
	if err == nil && submitted.Claim.Status == claimdomain.StatusApproved {
		t.Fatal("mixed inpatient authorization service approved a claim")
	}
	// Adjudication refuses the extension source without consuming either hold.
	for _, authorizationID := range []struct {
		label string
		id    uuid.UUID
	}{{"original", original}, {"old extension", extension}, {"wrong extension", wrong}} {
		var consumed string
		if scanErr := f.h.Admin.QueryRow(context.Background(), `SELECT trim_scale(consumed_total)::text FROM service.authorization WHERE id=$1`, authorizationID.id).Scan(&consumed); scanErr != nil {
			t.Fatal(scanErr)
		}
		if domain.MustQuantity(consumed).IsPositive() {
			t.Fatalf("%s authorization consumed %s after mixed-source refusal", authorizationID.label, consumed)
		}
	}
}

func authorizeOtherProviderNight(t *testing.T, f *fixture) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	rc := f.requestRC()
	provider := f.otherOrg
	draft, err := f.requests.Create(ctx, rc, servicerequestapp.NewRequestInput{
		RequestType: "PREAUTHORIZATION", PersonID: f.person, ProgramID: f.program,
		EnrollmentID: f.enrollment, ProviderOrganizationID: &provider,
		ServiceDate: serviceDay, Channel: "PROVIDER_PORTAL",
		Items: []servicerequestdomain.ItemInput{{
			ServiceDefinitionID: f.inpatient.String(), RequestedQuantity: "3", UnitType: "NIGHT",
		}},
	})
	if err != nil {
		t.Fatalf("other-provider preauthorization: %v", err)
	}
	submitted, err := f.requests.Submit(ctx, rc, draft.Request.ID, nil, draft.Request.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	if submitted.Request.Status != "APPROVED" {
		if _, err := f.requests.Approve(ctx, rc, draft.Request.ID, servicerequestapp.DecisionInput{
			ReasonCode: "MEDICALLY_NECESSARY", ExpectedVersion: submitted.Request.RowVersion,
		}); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := f.authorizations.Create(ctx, rc, authorizationapp.NewAuthorizationInput{
		RequestID: draft.Request.ID, ValidTo: serviceDay.AddDate(0, 3, 0),
		IdempotencyKey: "review-other-provider-" + draft.Request.ID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return draft.Request.ID, auth.Authorization.ID
}

func TestOtherProviderExtensionCannotDrawOnInpatientClaim(t *testing.T) {
	f := newFixture(t)
	dedicatedInpatientService(t, f)
	caseID, stayID, original, _ := f.inpatientStayFixture(t, 6)
	requestID, wrong := authorizeOtherProviderNight(t, f)
	f.h.AdminExec(`UPDATE health.stay_extension SET authorization_id=$1, service_request_id=$2
		WHERE tenant_id=$3 AND stay_id=$4`, wrong, requestID, f.tenant, stayID)
	source, err := f.claims.GetCaseSource(context.Background(), f.providerRC(), caseID)
	if err != nil || len(source.Lines) != 1 {
		t.Fatalf("original inpatient source = %+v, err %v; want one line", source.Lines, err)
	}
	draft, err := f.claims.CreateFromCase(context.Background(), f.providerRC(), caseID,
		source.RowVersion, []application.CaseCharge{{ServiceID: f.inpatient, Quantity: "6", LineAmount: "2400"}})
	if err != nil {
		t.Fatalf("draft claim before provider lineage check: %v", err)
	}
	submitted, err := f.claims.Submit(context.Background(), f.providerRC(), draft.Claim.ID,
		draft.Claim.RowVersion, application.AccessRequest{})
	if err == nil && submitted.Claim.Status == claimdomain.StatusApproved {
		t.Fatal("other-provider extension approved an inpatient claim")
	}
	for _, id := range []uuid.UUID{original, wrong} {
		if consumed := f.consumedTotal(t, id); consumed != "0" {
			t.Fatalf("authorization %s consumed %s after provider mismatch", id, consumed)
		}
	}
}
