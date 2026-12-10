package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestAdmissionActivationPreviewStaleSourceZoneAndReplay(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADMISSION_ACTIVATION_A")
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1`, tenant)
	maker := policyCaller(h, tenant, "hf_admission_activation_maker")
	checker := policyCaller(h, tenant, "hf_admission_activation_checker")
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	proposal, e := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "admission-submit-key-001"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "admission-publish-key-001")); e != nil {
		t.Fatal(e)
	}
	in := application.AdmissionActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, e := s.PreviewAdmissionActivation(ctx, checker, in)
	if e != nil || !preview.Ready || !preview.NumericParityProven || preview.OutcomeParityProven || preview.LegacyBackdateDays == nil || *preview.LegacyBackdateDays != 3 || preview.LegacyFutureDays == nil || *preview.LegacyFutureDays != 30 {
		t.Fatalf("default preview %+v %v", preview, e)
	}
	command := application.ActivateAdmissionCommand{AdmissionActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, TenantZone: preview.TenantZone, DateBasis: application.AdmissionDateBasis, DateTransitionAck: application.AdmissionDateTransitionAck, Key: "admission-activation-key-001", ReasonCode: "OPERATING_REQUIREMENT"}
	if _, e = s.ActivateAdmission(ctx, maker, command); !errors.Is(e, application.ErrMakerCheckerSame) {
		t.Fatalf("maker %v", e)
	}
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Europe/Istanbul' WHERE id=$1`, tenant)
	if _, e = s.ActivateAdmission(ctx, checker, command); !errors.Is(e, application.ErrAdmissionReviewStale) {
		t.Fatalf("stale zone %v", e)
	}
	preview, e = s.PreviewAdmissionActivation(ctx, checker, in)
	if e != nil || !preview.Ready || preview.ReviewFingerprint == command.ReviewFingerprint {
		t.Fatalf("zone review %+v %v", preview, e)
	}
	command.ReviewFingerprint = preview.ReviewFingerprint
	command.TenantZone = preview.TenantZone
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json) VALUES($1,'health.inpatient.backdate_days','3'::jsonb)`, tenant)
	if _, e = s.ActivateAdmission(ctx, checker, command); !errors.Is(e, application.ErrAdmissionReviewStale) {
		t.Fatalf("stale source %v", e)
	}
	preview, e = s.PreviewAdmissionActivation(ctx, checker, in)
	if e != nil || !preview.Ready {
		t.Fatalf("source review %+v %v", preview, e)
	}
	command.ReviewFingerprint = preview.ReviewFingerprint
	out, e := s.ActivateAdmission(ctx, checker, command)
	if e != nil || out.ActivationID == uuid.Nil || out.Replayed {
		t.Fatalf("activation %+v %v", out, e)
	}
	item, e := s.GetAdmissionActivation(ctx, checker)
	if e != nil || item == nil || item.ActivationID != out.ActivationID || item.TenantZone != "Europe/Istanbul" {
		t.Fatalf("get %+v %v", item, e)
	}
	if _, e = s.ActivateAdmission(ctx, checker, application.ActivateAdmissionCommand{AdmissionActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, TenantZone: preview.TenantZone, DateBasis: application.AdmissionDateBasis, DateTransitionAck: application.AdmissionDateTransitionAck, Key: "admission-activation-key-002", ReasonCode: "OPERATING_REQUIREMENT"}); !errors.Is(e, application.ErrAdmissionAlreadyActive) {
		t.Fatalf("second activation %v", e)
	}
	replay, e := s.ActivateAdmission(ctx, checker, command)
	if e != nil || !replay.Replayed || replay.ActivationID != out.ActivationID {
		t.Fatalf("replay %+v %v", replay, e)
	}
}
