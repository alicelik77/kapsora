package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	claimpg "github.com/celikbros/kapsora/internal/claim/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
)

type claimReviewRoles struct{ roles []string }

func (p claimReviewRoles) Resolve(context.Context, identity.RequestContext, application.PolicyLookup) (application.PolicyAnswer, error) {
	return application.PolicyAnswer{Found: true, RequiredRoleCodes: p.roles}, nil
}

func TestClaimAutoReviewCommandsUseProviderAuthorizedSelectedStage(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.publishAdjudicationRule(t, "AUTO_COMPAT_MEDICAL", `serviceCode == "CONSULT"`, actionMedicalReview)
	seedAuto := func() application.ClaimView {
		t.Helper()
		submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{f.consultLine(1)}, nil))
		decided, err := f.claims.DecideLines(ctx, f.medicalRC(), submitted.Claim.ID,
			application.DecideInput{Decisions: []application.DecisionInput{{LineNo: 1,
				Decision: domain.DecisionApproved, ApprovedQuantity: "1", ApprovedAmount: consultPrice,
				PayerAmount: consultPayer, MemberAmount: consultMember, ReasonCode: "MEDICALLY_NECESSARY"}},
				ExpectedVersion: submitted.Claim.RowVersion}, application.AccessRequest{})
		if err != nil {
			t.Fatalf("seed decided line: %v", err)
		}
		// The current pipeline resolves an all-automatic claim directly to a
		// terminal status. Existing AUTO_ADJUDICATED rows remain a supported
		// review transition, so exercise that persisted state explicitly after
		// a real line decision makes approval meaningful.
		f.h.AdminExec(`UPDATE claim.claim SET status = 'AUTO_ADJUDICATED', row_version = row_version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, decided.Claim.ID)
		view, err := f.claims.GetClaim(ctx, f.financialRC(), decided.Claim.ID, application.AccessRequest{})
		if err != nil || view.Claim.Status != domain.StatusAutoAdjudicated {
			t.Fatalf("seed AUTO: %+v, %v", view.Claim, err)
		}
		return view
	}
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	reviewer := func(medical, financial uuid.UUID) identity.RequestContext {
		rc := f.medicalRC()
		rc.Permissions[application.PermissionFinancialReview] = struct{}{}
		rc.PermissionScopes[application.PermissionMedicalReview] = []identity.Scope{org(medical)}
		rc.PermissionScopes[application.PermissionFinancialReview] = []identity.Scope{org(financial)}
		return rc
	}
	serviceFor := func(roles ...string) *application.Service {
		t.Helper()
		svc, err := application.New(application.Deps{Pool: f.h.App, Repo: claimpg.New(),
			Policies: claimReviewRoles{roles}, Audit: auditpg.New(), Now: func() time.Time { return fixtureNow }})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	// An unrelated financial B grant cannot review an AUTO A claim. Restoring
	// medical A allows approval under the selected stage.
	approve := seedAuto()
	wrong := reviewer(f.otherOrg, f.otherOrg)
	if _, err := serviceFor().Approve(ctx, wrong, approve.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: approve.Claim.RowVersion}); !errors.Is(err, application.ErrClaimNotFound) {
		t.Fatalf("AUTO approval borrowed provider B: %v", err)
	}
	valid := reviewer(f.provider, f.otherOrg)
	if _, err := serviceFor().Approve(ctx, valid, approve.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: approve.Claim.RowVersion}); err != nil {
		t.Fatalf("AUTO medical A approval: %v", err)
	}

	// A recognized financial-only policy can select the financial candidate
	// when it covers A; it cannot borrow a B-only financial grant.
	policy := seedAuto()
	if _, err := serviceFor("FINANCIAL_REVIEWER").Approve(ctx, valid, policy.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: policy.Claim.RowVersion}); !errors.Is(err, application.ErrApprovalNotPermitted) {
		t.Fatalf("AUTO policy borrowed financial B: %v", err)
	}
	both := reviewer(f.provider, f.provider)
	if _, err := serviceFor("FINANCIAL_REVIEWER").Approve(ctx, both, policy.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: policy.Claim.RowVersion}); err != nil {
		t.Fatalf("AUTO financial policy approval: %v", err)
	}

	unknown := seedAuto()
	if _, err := serviceFor("UNKNOWN_REVIEWER").Approve(ctx, both, unknown.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: unknown.Claim.RowVersion}); !errors.Is(err, application.ErrApprovalNotPermitted) {
		t.Fatalf("unknown policy role granted AUTO approval: %v", err)
	}

	reject := seedAuto()
	financialA := reviewer(f.otherOrg, f.provider)
	if _, err := serviceFor().Reject(ctx, financialA, reject.Claim.ID,
		application.ReasonInput{ReasonCode: "MEDICAL_NOT_NEEDED", ExpectedVersion: reject.Claim.RowVersion}); err != nil {
		t.Fatalf("AUTO financial A reject: %v", err)
	}
	var stage string
	if err := f.h.Admin.QueryRow(ctx, `SELECT stage FROM claim.line_decision WHERE tenant_id=$1 AND stage <> 'AUTO' AND line_id IN
		(SELECT id FROM claim.claim_line WHERE tenant_id=$1 AND version_id IN
		 (SELECT id FROM claim.claim_version WHERE tenant_id=$1 AND claim_id=$2)) ORDER BY decided_at DESC, id DESC LIMIT 1`, f.tenant, reject.Claim.ID).Scan(&stage); err != nil || stage != domain.StageFinancial {
		t.Fatalf("AUTO reject wrote stage %q: %v", stage, err)
	}

	returned := seedAuto()
	if _, err := serviceFor().Return(ctx, wrong, returned.Claim.ID,
		application.ReasonInput{ReasonCode: "NEEDS_CORRECTION", ExpectedVersion: returned.Claim.RowVersion}); !errors.Is(err, application.ErrClaimNotFound) {
		t.Fatalf("AUTO return borrowed provider B: %v", err)
	}
	if view, err := serviceFor().Return(ctx, both, returned.Claim.ID,
		application.ReasonInput{ReasonCode: "NEEDS_CORRECTION", ExpectedVersion: returned.Claim.RowVersion}); err != nil || view.Claim.Status != domain.StatusReturned {
		t.Fatalf("AUTO return under A grant: %+v, %v", view.Claim, err)
	}
}
