package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identitydomain "github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func admissionPayerCoreBaseline(t *testing.T) (*dbtest.Harness, *application.Service, application.ActivateAdmissionPayerCommand, uuid.UUID) {
	t.Helper()
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADM_PAYER_CORE")
	service, checker, baseCommand := admissionReviewBaseline(t, h, tenant)
	if _, err := service.ActivateAdmission(context.Background(), checker, baseCommand); err != nil {
		t.Fatalf("base activation: %v", err)
	}
	in := application.AdmissionPayerActivationPreviewInput{ExpectedHeadID: baseCommand.ExpectedHeadID}
	preview, err := service.PreviewAdmissionPayerActivation(context.Background(), checker, in)
	if err != nil || !preview.Ready || preview.BaseActivationID == uuid.Nil || preview.ReviewFingerprint == "" || preview.OutcomeParityProven {
		t.Fatalf("capability preview: %+v %v", preview, err)
	}
	command := application.ActivateAdmissionPayerCommand{AdmissionPayerActivationPreviewInput: in,
		ReviewFingerprint: preview.ReviewFingerprint, TenantZone: preview.TenantZone,
		ContextVersion: application.AdmissionPayerContextVersion,
		Key:            "admission-payer-capability-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"}
	return h, service, command, tenant
}

func TestAdmissionPayerCoreActivationRollbackReplayAndStale(t *testing.T) {
	h, service, command, tenant := admissionPayerCoreBaseline(t)
	checker := policyCaller(h, tenant, "payer_cap_checker_"+uuid.NewString()[:8])
	view, err := service.ReadHead(context.Background(), checker)
	if err != nil {
		t.Fatal(err)
	}
	var makerMembership uuid.UUID
	if err := h.Admin.QueryRow(context.Background(), `SELECT id FROM iam.tenant_membership WHERE tenant_id=$1 AND actor_id=$2`, tenant, view.AuthorID).Scan(&makerMembership); err != nil {
		t.Fatal(err)
	}
	maker := identity.RequestContext{TenantID: tenant, Principal: identity.Principal{ActorID: view.AuthorID, ActorType: identity.ActorHuman}, MembershipID: makerMembership}
	if _, err := service.ActivateAdmissionPayer(context.Background(), maker, command); !errors.Is(err, application.ErrMakerCheckerSame) {
		t.Fatalf("schedule author activated capability: %v", err)
	}
	if _, err := service.PreviewAdmissionPayerActivation(context.Background(), checker,
		application.AdmissionPayerActivationPreviewInput{ExpectedHeadID: uuid.New()}); !errors.Is(err, application.ErrStale) {
		t.Fatalf("stale head preview: %v", err)
	}
	bad := application.NewService(NewPublicationRepository(h.App, allowPolicy{}, failAudit{}))
	if _, err := bad.ActivateAdmissionPayer(context.Background(), checker, command); err == nil {
		t.Fatal("audit failure committed capability")
	}
	var activations, receipts int
	ctx := context.Background()
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_admission_payer_activation WHERE tenant_id=$1`, tenant).Scan(&activations); err != nil {
		t.Fatal(err)
	}
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_command_receipt WHERE tenant_id=$1 AND operation_code='admission_payer.activate'`, tenant).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if activations != 0 || receipts != 0 {
		t.Fatalf("audit rollback activation=%d receipts=%d", activations, receipts)
	}
	first, err := service.ActivateAdmissionPayer(ctx, checker, command)
	if err != nil || first.ActivationID == uuid.Nil || first.Replayed {
		t.Fatalf("capability activation: %+v %v", first, err)
	}
	again, err := service.ActivateAdmissionPayer(ctx, checker, command)
	if err != nil || !again.Replayed || again.ActivationID != first.ActivationID {
		t.Fatalf("exact replay: %+v %v", again, err)
	}
	changed := command
	changed.TenantZone = "Europe/Istanbul"
	if _, err := service.ActivateAdmissionPayer(ctx, checker, changed); !errors.Is(err, application.ErrKeyReused) {
		t.Fatalf("key reuse: %v", err)
	}
	changed = command
	changed.Key = "another-admission-payer-" + uuid.NewString()
	if _, err := service.ActivateAdmissionPayer(ctx, checker, changed); !errors.Is(err, application.ErrAdmissionPayerAlreadyActive) {
		t.Fatalf("second activation: %v", err)
	}
}

func TestAdmissionPayerCoreDraftBeforeCapabilityAndPublicationGuard(t *testing.T) {
	h, service, command, tenant := admissionPayerCoreBaseline(t)
	ctx := context.Background()
	checker := policyCaller(h, tenant, "payer_pub_checker_"+uuid.NewString()[:8])
	maker := policyCaller(h, tenant, "payer_pub_maker_"+uuid.NewString()[:8])
	legacy := policyContent("3", "payer-legacy-hash-"+uuid.NewString())
	legacyResult, err := service.CreateContent(ctx, maker, legacy)
	if err != nil {
		t.Fatal(err)
	}
	// A writer that omits the new version retains the exact pre-extension
	// request hash, so its old receipt remains replayable after deployment.
	oldIntent := struct {
		Content                        application.ContentInput
		ReasonCode                     string
		SupportedSourceEvidenceVersion *int `json:"SupportedSourceEvidenceVersion,omitempty"`
	}{legacy.Content, legacy.ReasonCode, nil}
	body, err := json.Marshal(oldIntent)
	if err != nil {
		t.Fatal(err)
	}
	wantHash := sha256.Sum256(append([]byte("kapsora-health-finance-policy-v1\x00content.create\x00"), body...))
	var gotHash []byte
	if err := h.Admin.QueryRow(ctx, `SELECT request_hash FROM platform.health_finance_policy_command_receipt WHERE tenant_id=$1 AND actor_id=$2 AND operation_code='content.create' AND key_hash=sha256(convert_to($3,'UTF8'))`, tenant, maker.Principal.ActorID, legacy.Key).Scan(&gotHash); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotHash, wantHash[:]) {
		t.Fatal("omitted version changed historical receipt hash")
	}
	payer := h.CreateTenantOrganization(tenant, "payer admission scope", "PAYER")
	one := 1
	create := application.CreateContentCommand{Content: application.ContentInput{Key: domain.BackdateDays, Scope: domain.Payer, PayerID: payer, Value: "0"}, Key: "payer-admission-content-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"}
	if _, err := service.CreateContent(ctx, maker, create); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("missing content acknowledgement: %v", err)
	}
	create.SupportedAdmissionContextVersion = &one
	content, err := service.CreateContent(ctx, maker, create)
	if err != nil {
		t.Fatal(err)
	}
	submit := policySubmit(command.ExpectedHeadID, []application.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-01-01"}}, "payer-admission-submit-"+uuid.NewString())
	if _, err := service.SubmitSchedule(ctx, maker, submit); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("missing schedule acknowledgement: %v", err)
	}
	submit.SupportedAdmissionContextVersion = &one
	schedule, err := service.SubmitSchedule(ctx, maker, submit)
	if err != nil {
		t.Fatal(err)
	}
	publish := policyPublish(schedule.ScheduleRevisionID, command.ExpectedHeadID, "payer-admission-publish-"+uuid.NewString())
	publish.SupportedAdmissionContextVersion = &one
	if _, err := service.PublishSchedule(ctx, checker, publish); !errors.Is(err, application.ErrAdmissionPayerActivationBlocked) {
		t.Fatalf("published before capability: %v", err)
	}
	if _, err := service.ActivateAdmissionPayer(ctx, checker, command); err != nil {
		t.Fatalf("activate capability: %v", err)
	}
	withoutAck := publish
	withoutAck.Key = "payer-admission-noack-" + uuid.NewString()
	withoutAck.SupportedAdmissionContextVersion = nil
	if _, err := service.PublishSchedule(ctx, checker, withoutAck); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("old publisher accepted: %v", err)
	}
	result, err := service.PublishSchedule(ctx, checker, publish)
	if err != nil || result.HeadRevisionID != schedule.ScheduleRevisionID {
		t.Fatalf("payer publish: %+v %v", result, err)
	}
	legacyReplay, err := service.CreateContent(ctx, maker, legacy)
	if err != nil || !legacyReplay.Replayed || legacyReplay.ContentVersionID != legacyResult.ContentVersionID {
		t.Fatalf("historical omitted-version replay after payer head: %+v %v", legacyReplay, err)
	}
	oldSubmit := policySubmit(schedule.ScheduleRevisionID, nil, "payer-admission-replace-old-"+uuid.NewString())
	if _, err := service.SubmitSchedule(ctx, maker, oldSubmit); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("old submitter replaced payer head: %v", err)
	}
}

func TestAdmissionPayerCoreReplayRequiresFreshAuthority(t *testing.T) {
	h, _, command, tenant := admissionPayerCoreBaseline(t)
	checker := policyCaller(h, tenant, "payer_auth_checker_"+uuid.NewString()[:8])
	ctx := context.Background()
	var role uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'HF_PAYER_AUTH','Payer activation authority') RETURNING id`, tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.publish')`, tenant, role)
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type) VALUES($1,$2,$3,'TENANT')`, tenant, checker.MembershipID, role)
	checker.SessionID = "admission-payer-auth-" + uuid.NewString()
	checker.ClientType = identity.ClientBrowser
	checker.App = identity.AppBackoffice
	hash := identitydomain.TokenHash(checker.SessionID)
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until) VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`, hash, checker.Principal.ActorID, tenant)
	service := application.NewService(NewPublicationRepository(h.App, identitypg.NewHealthFinancePolicyAuthority(30*time.Minute)))
	first, err := service.ActivateAdmissionPayer(ctx, checker, command)
	if err != nil || first.ActivationID == uuid.Nil {
		t.Fatalf("authorized activation: %+v %v", first, err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, hash)
	if _, err := service.ActivateAdmissionPayer(ctx, checker, command); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("stale step-up replay: %v", err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, hash)
	h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='health_finance_policy.read'`, tenant, role)
	if _, err := service.ActivateAdmissionPayer(ctx, checker, command); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("read-revoked replay: %v", err)
	}
}
