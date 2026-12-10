package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestClaimExplicitAccessRequestControlsCreateSubmitAndDecideResponse(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE' WHERE tenant_id=$1 AND id=$2`, f.tenant, f.caseID)
	f.publishAdjudicationRule(t, "CLAIM_ACCESS_MEDICAL", `serviceCode == "CONSULT"`, actionMedicalReview)
	rc := f.providerRC()
	rc.Permissions[application.PermissionClinicalRead] = struct{}{}
	rc.Permissions[application.PermissionSensitiveRead] = struct{}{}
	rc.PermissionScopes[application.PermissionClinicalRead] = []identity.Scope{{Type: "TENANT"}}
	rc.PermissionScopes[application.PermissionSensitiveRead] = []identity.Scope{{Type: "TENANT"}}
	in := application.NewClaimInput{PersonID: f.person, ProgramID: f.program, EnrollmentID: f.enrollment,
		ProviderOrganizationID: f.provider, CaseID: &f.caseID, ServiceDateFrom: serviceDay,
		ServiceDateTo: serviceDay, Lines: []application.NewLineInput{f.consultLine(1)}}
	if _, err := f.claims.CreateClaim(ctx, rc, in, application.AccessRequest{}); !errors.Is(err, application.ErrAccessPurposeRequired) {
		t.Fatalf("sensitive create without purpose: %v", err)
	}
	financial, err := f.claims.CreateClaim(ctx, rc, in, application.AccessRequest{FinancialOnly: true})
	if err != nil || financial.Projection != application.ProjectionFinancial {
		t.Fatalf("explicit financial create: %s, %v", financial.Projection, err)
	}
	purpose := application.AccessRequest{PurposeCode: "TREATMENT", ReasonText: "claim review"}
	clinical, err := f.claims.CreateClaim(ctx, rc, in, purpose)
	if err != nil || clinical.Projection != application.ProjectionClinical {
		t.Fatalf("valid-purpose sensitive create: %s, %v", clinical.Projection, err)
	}
	submitted, err := f.claims.Submit(ctx, rc, clinical.Claim.ID, clinical.Claim.RowVersion, purpose)
	if err != nil || submitted.Projection != application.ProjectionClinical || submitted.Claim.Status != domain.StatusPendingMedical {
		t.Fatalf("valid-purpose sensitive submit: %s %s, %v", submitted.Projection, submitted.Claim.Status, err)
	}
	decided, err := f.claims.DecideLines(ctx, f.medicalRC(), submitted.Claim.ID,
		application.DecideInput{Decisions: []application.DecisionInput{{LineNo: 1,
			Decision: domain.DecisionApproved, ApprovedQuantity: "1", ApprovedAmount: consultPrice,
			PayerAmount: consultPayer, MemberAmount: consultMember, ReasonCode: "MEDICALLY_NECESSARY"}},
			ExpectedVersion: submitted.Claim.RowVersion}, purpose)
	if err != nil || decided.Projection != application.ProjectionClinical {
		t.Fatalf("valid-purpose sensitive decision: %s, %v", decided.Projection, err)
	}
	financialDecision := application.AccessRequest{FinancialOnly: true}
	// A new submitted claim proves the decision path also honors an explicit
	// financial-only request from a caller who holds clinical and sensitive grants.
	other, err := f.claims.CreateClaim(ctx, rc, in, financialDecision)
	if err != nil {
		t.Fatal(err)
	}
	otherSubmitted, err := f.claims.Submit(ctx, rc, other.Claim.ID, other.Claim.RowVersion, financialDecision)
	if err != nil || otherSubmitted.Projection != application.ProjectionFinancial {
		t.Fatalf("financial-only submit: %s, %v", otherSubmitted.Projection, err)
	}
	otherDecided, err := f.claims.DecideLines(ctx, f.medicalRC(), otherSubmitted.Claim.ID,
		application.DecideInput{Decisions: []application.DecisionInput{{LineNo: 1,
			Decision: domain.DecisionApproved, ApprovedQuantity: "1", ApprovedAmount: consultPrice,
			PayerAmount: consultPayer, MemberAmount: consultMember, ReasonCode: "MEDICALLY_NECESSARY"}},
			ExpectedVersion: otherSubmitted.Claim.RowVersion}, financialDecision)
	if err != nil || otherDecided.Projection != application.ProjectionFinancial {
		t.Fatalf("financial-only decision: %s, %v", otherDecided.Projection, err)
	}
}
