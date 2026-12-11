package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	identitydomain "github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func eligibilityReviewBaseline(t *testing.T, h *dbtest.Harness, tenant uuid.UUID) (*application.Service, identity.RequestContext, application.ActivateBatchEligibility) {
	t.Helper()
	ctx := context.Background()
	maker := policyCaller(h, tenant, "eligibility_review_maker_"+uuid.NewString()[:8])
	checker := policyCaller(h, tenant, "eligibility_review_checker_"+uuid.NewString()[:8])
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	draft, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{
		Key: "eligibility-create-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		Rules: []application.BatchEligibilityRule{{EffectiveFrom: "0001-01-01", Grouping: application.BatchGroupingNone}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := svc.PublishBatchEligibilitySchedule(ctx, checker, application.PublishBatchEligibilitySchedule{
		ScheduleID: draft.ScheduleID, Key: "eligibility-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := svc.PreviewBatchEligibilityActivation(ctx, checker, pub.PublicationID)
	if err != nil || !preview.Ready {
		t.Fatalf("preview %+v %v", preview, err)
	}
	return svc, checker, application.ActivateBatchEligibility{
		ExpectedPublicationID: pub.PublicationID, ReviewFingerprint: preview.ReviewFingerprint,
		AcknowledgementCode: application.BatchEligibilityAcknowledgement,
		ReasonCode:          "OPERATING_REQUIREMENT", Key: "eligibility-activate-" + uuid.NewString(),
	}
}

func TestBatchEligibilityActivationReplayRequiresCurrentAuthorityReview(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ELIGIBILITY_REPLAY_REVIEW")
	_, checker, command := eligibilityReviewBaseline(t, h, tenant)
	ctx := context.Background()
	var role uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'HF_ELIGIBILITY_REVIEW','Eligibility review') RETURNING id`, tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES ($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.publish')`, tenant, role)
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type) VALUES($1,$2,$3,'TENANT')`, tenant, checker.MembershipID, role)
	checker.SessionID = "hf-eligibility-session-" + uuid.NewString()
	checker.ClientType = identity.ClientBrowser
	checker.App = identity.AppBackoffice
	hash := identitydomain.TokenHash(checker.SessionID)
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until) VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`, hash, checker.Principal.ActorID, tenant)
	svc := application.NewService(NewPublicationRepository(h.App, identitypg.NewHealthFinancePolicyAuthority(30*time.Minute)))
	first, err := svc.ActivateBatchEligibility(ctx, checker, command)
	if err != nil || first.ActivationID == uuid.Nil {
		t.Fatalf("authorized activation %+v %v", first, err)
	}
	replay, err := svc.ActivateBatchEligibility(ctx, checker, command)
	if err != nil || !replay.Replayed || replay.ActivationID != first.ActivationID {
		t.Fatalf("authorized replay %+v %v", replay, err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, hash)
	if _, err = svc.ActivateBatchEligibility(ctx, checker, command); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("expired step-up replay: %v", err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, hash)
	h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='health_finance_policy.read'`, tenant, role)
	if _, err = svc.ActivateBatchEligibility(ctx, checker, command); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("revoked read replay: %v", err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'health_finance_policy.read')`, tenant, role)
	h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1`, hash)
	if _, err = svc.ActivateBatchEligibility(ctx, checker, command); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("revoked session replay: %v", err)
	}
}

func TestBatchEligibilityActivationAuditFailureRollsBackReview(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ELIGIBILITY_AUDIT_REVIEW")
	good, checker, command := eligibilityReviewBaseline(t, h, tenant)
	bad := application.NewService(NewPublicationRepository(h.App, allowPolicy{}, failAudit{}))
	if _, err := bad.ActivateBatchEligibility(context.Background(), checker, command); err == nil {
		t.Fatal("activation committed despite audit failure")
	}
	var activations, receipts int
	ctx := context.Background()
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_batch_eligibility_activation WHERE tenant_id=$1`, tenant).Scan(&activations); err != nil {
		t.Fatal(err)
	}
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_batch_eligibility_receipt WHERE tenant_id=$1 AND operation_code='eligibility.activate'`, tenant).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if activations != 0 || receipts != 0 {
		t.Fatalf("audit failure left activation=%d receipts=%d", activations, receipts)
	}
	if result, err := good.ActivateBatchEligibility(ctx, checker, command); err != nil || result.ActivationID == uuid.Nil {
		t.Fatalf("same command retry %+v %v", result, err)
	}
}
