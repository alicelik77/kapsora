package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestBatchCountActivationPreviewSourceRaceMakerCheckerAndReplay(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_BATCH_COUNT_ACTIVATION_A")
	maker := policyCaller(h, tenant, "hf_count_maker")
	checker := policyCaller(h, tenant, "hf_count_checker")
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	proposal, e := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "count-submit-key-001"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "count-publish-key-001")); e != nil {
		t.Fatal(e)
	}
	in := application.BatchCountActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, e := s.PreviewBatchCountActivation(ctx, checker, in)
	if e != nil || !preview.Ready || !preview.CountPredicateParityProven || *preview.LegacyMinimum != 1 || *preview.LegacyMaximum != 500 {
		t.Fatalf("default preview %+v %v", preview, e)
	}
	command := application.ActivateBatchCountsCommand{BatchCountActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, Key: "count-activate-key-001", ReasonCode: "OPERATING_REQUIREMENT"}
	if _, e = s.ActivateBatchCounts(ctx, maker, command); !errors.Is(e, application.ErrMakerCheckerSame) {
		t.Fatalf("maker %v", e)
	}
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json) VALUES($1,'billing.batch_min_invoices','1'::jsonb)`, tenant)
	if _, e = s.ActivateBatchCounts(ctx, checker, command); !errors.Is(e, application.ErrBatchCountReviewStale) {
		t.Fatalf("stale source %v", e)
	}
	preview, e = s.PreviewBatchCountActivation(ctx, checker, in)
	if e != nil || !preview.Ready || preview.ReviewFingerprint == command.ReviewFingerprint {
		t.Fatalf("source review %+v %v", preview, e)
	}
	command.ReviewFingerprint = preview.ReviewFingerprint
	out, e := s.ActivateBatchCounts(ctx, checker, command)
	if e != nil || out.ActivationID == uuid.Nil || out.Replayed {
		t.Fatalf("activation %+v %v", out, e)
	}
	item, e := s.GetBatchCountActivation(ctx, checker)
	if e != nil || item == nil || item.ActivationID != out.ActivationID || item.CheckedScheduleRevisionID != proposal.ScheduleRevisionID {
		t.Fatalf("get %+v %v", item, e)
	}
	command.Key = "count-activate-key-002"
	if _, e = s.ActivateBatchCounts(ctx, checker, command); !errors.Is(e, application.ErrBatchCountsAlreadyActive) {
		t.Fatalf("repeat %v", e)
	}
	command.Key = "count-activate-key-001"
	replay, e := s.ActivateBatchCounts(ctx, checker, command)
	if e != nil || !replay.Replayed || replay.ActivationID != out.ActivationID {
		t.Fatalf("replay %+v %v", replay, e)
	}
	command.ReasonCode = "CORRECT_CONFIGURATION"
	if _, e = s.ActivateBatchCounts(ctx, checker, command); !errors.Is(e, application.ErrKeyReused) {
		t.Fatalf("changed payload %v", e)
	}
}

func TestBatchCountActivationAuditFailureRollsBack(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_BATCH_COUNT_AUDIT_A")
	maker := policyCaller(h, tenant, "hf_count_audit_maker")
	checker := policyCaller(h, tenant, "hf_count_audit_checker")
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	proposal, e := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "count-audit-submit-001"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "count-audit-publish-001")); e != nil {
		t.Fatal(e)
	}
	in := application.BatchCountActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, e := s.PreviewBatchCountActivation(ctx, checker, in)
	if e != nil || !preview.Ready {
		t.Fatalf("preview %+v %v", preview, e)
	}
	command := application.ActivateBatchCountsCommand{BatchCountActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, Key: "count-audit-activate-001", ReasonCode: "OPERATING_REQUIREMENT"}
	bad := application.NewService(NewPublicationRepository(h.App, allowPolicy{}, failAudit{}))
	if _, e = bad.ActivateBatchCounts(ctx, checker, command); e == nil {
		t.Fatal("activation committed despite audit failure")
	}
	var count, receipts int
	if e = h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_batch_count_activation WHERE tenant_id=$1`, tenant).Scan(&count); e != nil {
		t.Fatal(e)
	}
	if e = h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_command_receipt WHERE tenant_id=$1 AND operation_code='batch_count.activate'`, tenant).Scan(&receipts); e != nil {
		t.Fatal(e)
	}
	if count != 0 || receipts != 0 {
		t.Fatalf("rollback activation=%d receipts=%d", count, receipts)
	}
	if _, e = s.ActivateBatchCounts(ctx, checker, command); e != nil {
		t.Fatalf("retry %v", e)
	}
}
