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

func admissionReviewBaseline(t *testing.T, h *dbtest.Harness, tenant uuid.UUID) (*application.Service, identity.RequestContext, application.ActivateAdmissionCommand) {
	t.Helper()
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1`, tenant)
	maker := policyCaller(h, tenant, "admission_review_maker_"+uuid.NewString()[:8])
	checker := policyCaller(h, tenant, "admission_review_checker_"+uuid.NewString()[:8])
	service := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	proposal, err := service.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "admission-review-submit-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "admission-review-publish-"+uuid.NewString())); err != nil {
		t.Fatal(err)
	}
	in := application.AdmissionActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, err := service.PreviewAdmissionActivation(ctx, checker, in)
	if err != nil || !preview.Ready {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	return service, checker, application.ActivateAdmissionCommand{
		AdmissionActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint,
		TenantZone: preview.TenantZone, DateBasis: application.AdmissionDateBasis,
		DateTransitionAck: application.AdmissionDateTransitionAck,
		Key:               "admission-review-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	}
}

func TestAdmissionActivationReviewAuditFailureRollsBackProofAndReceipt(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADMISSION_REVIEW_AUDIT")
	_, checker, command := admissionReviewBaseline(t, h, tenant)
	bad := application.NewService(NewPublicationRepository(h.App, allowPolicy{}, failAudit{}))
	if _, err := bad.ActivateAdmission(context.Background(), checker, command); err == nil {
		t.Fatal("activation committed despite failed audit")
	}
	var proofCount, receiptCount int
	if err := h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM platform.health_finance_policy_admission_activation WHERE tenant_id=$1`, tenant).Scan(&proofCount); err != nil {
		t.Fatal(err)
	}
	if err := h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM platform.health_finance_policy_command_receipt WHERE tenant_id=$1 AND operation_code='admission.activate'`, tenant).Scan(&receiptCount); err != nil {
		t.Fatal(err)
	}
	if proofCount != 0 || receiptCount != 0 {
		t.Fatalf("failed audit left proof=%d receipt=%d", proofCount, receiptCount)
	}
	good := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	result, err := good.ActivateAdmission(context.Background(), checker, command)
	if err != nil || result.ActivationID == uuid.Nil || result.Replayed {
		t.Fatalf("retry after rollback: %+v %v", result, err)
	}
}

func TestAdmissionActivationReviewReplayRequiresCurrentAuthority(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADMISSION_REVIEW_AUTH")
	_, checker, command := admissionReviewBaseline(t, h, tenant)
	var role uuid.UUID
	ctx := context.Background()
	if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'HF_ADMISSION_REVIEW','HF admission review') RETURNING id`, tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES ($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.publish')`, tenant, role)
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type) VALUES($1,$2,$3,'TENANT')`, tenant, checker.MembershipID, role)
	checker.SessionID = "admission-review-session-" + uuid.NewString()
	checker.ClientType = identity.ClientBrowser
	checker.App = identity.AppBackoffice
	hash := identitydomain.TokenHash(checker.SessionID)
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until) VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`, hash, checker.Principal.ActorID, tenant)
	service := application.NewService(NewPublicationRepository(h.App, identitypg.NewHealthFinancePolicyAuthority(30*time.Minute)))
	first, err := service.ActivateAdmission(ctx, checker, command)
	if err != nil || first.ActivationID == uuid.Nil {
		t.Fatalf("authorized activation: %+v %v", first, err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, hash)
	if _, err := service.ActivateAdmission(ctx, checker, command); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("stale step-up replay: %v", err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, hash)
	h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='health_finance_policy.read'`, tenant, role)
	if _, err := service.ActivateAdmission(ctx, checker, command); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("read-revoked replay: %v", err)
	}
}
