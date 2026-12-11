package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type batchCountSnapshotBarrierTx struct {
	pgx.Tx
	captured chan struct{}
	resume   <-chan struct{}
}

func (tx batchCountSnapshotBarrierTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	row := tx.Tx.QueryRow(ctx, sql, args...)
	if strings.Contains(sql, "HealthFinancePolicyBatchCountRuntimeSnapshot") {
		return batchCountSnapshotBarrierRow{Row: row, captured: tx.captured, resume: tx.resume}
	}
	return row
}

type batchCountSnapshotBarrierRow struct {
	pgx.Row
	captured chan struct{}
	resume   <-chan struct{}
}

func (row batchCountSnapshotBarrierRow) Scan(dest ...any) error {
	err := row.Row.Scan(dest...)
	if err == nil {
		close(row.captured)
		<-row.resume
	}
	return err
}

func TestBatchCountRuntimeActivationHeadAndFailClosed(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_BATCH_COUNT_RUNTIME")
	foreign := h.CreateTenant("HF_BATCH_COUNT_RUNTIME_FOREIGN")
	foreignPayer := h.CreateTenantOrganization(foreign, "Foreign payer", "PAYER")
	maker := policyCaller(h, tenant, "hf_count_runtime_maker")
	checker := policyCaller(h, tenant, "hf_count_runtime_checker")
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	period := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	request := application.BatchCountDecisionRequest{TenantID: tenant, BatchID: uuid.New(), PeriodFrom: period}
	resolve := func() (application.BatchCountDecision, error) {
		var decision application.BatchCountDecision
		err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			request.Tx = tx
			var e error
			decision, e = (BatchCountPolicyResolver{}).ResolveBatchCounts(ctx, request)
			return e
		})
		return decision, err
	}
	if got, err := resolve(); err != nil || got.Active {
		t.Fatalf("inactive %+v %v", got, err)
	}
	proposal, err := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "count-runtime-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "count-runtime-publish-001")); err != nil {
		t.Fatal(err)
	}
	if got, err := resolve(); err != nil || got.Active {
		t.Fatalf("published inactive %+v %v", got, err)
	}
	in := application.BatchCountActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, err := s.PreviewBatchCountActivation(ctx, checker, in)
	if err != nil || !preview.Ready {
		t.Fatalf("preview %+v %v", preview, err)
	}
	activated, err := s.ActivateBatchCounts(ctx, checker, application.ActivateBatchCountsCommand{
		BatchCountActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint,
		Key: "count-runtime-activate-001", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json)
		VALUES($1,'billing.batch_min_invoices','null'::jsonb)`, tenant)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		observation := batchObservationInput(tenant, tx)
		observation.CountPolicyActive = true
		observation.ActualMinInvoices, observation.ActualMaxInvoices = 0, 0
		comparison, err := (BatchObserver{}).ObserveBatch(ctx, observation)
		if err != nil {
			return err
		}
		detail := comparison.AuditDetail()
		if comparison.Status != "compared" || detail["policy_shadow_field_set"] != "batch_decision_threshold" ||
			detail["policy_shadow_threshold_field_equal"] != true {
			t.Fatalf("active threshold observer %+v %v", comparison, detail)
		}
		for _, key := range []string{"policy_shadow_count_day", "policy_shadow_batch_min_invoices_value", "policy_shadow_fields_equal"} {
			if _, ok := detail[key]; ok {
				t.Fatalf("false count claim %s: %v", key, detail)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Local' WHERE id=$1`, tenant)
	got, err := resolve()
	if err != nil || !got.Active || got.Minimum != 1 || got.Maximum != 500 || got.BusinessDate != "0001-01-01" ||
		got.ActivationID != activated.ActivationID || got.RevisionID != proposal.ScheduleRevisionID {
		t.Fatalf("active count %+v %v", got, err)
	}
	next, err := s.SubmitSchedule(ctx, maker, policySubmit(proposal.ScheduleRevisionID, nil, "count-runtime-submit-002"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishSchedule(ctx, checker, policyPublish(next.ScheduleRevisionID, proposal.ScheduleRevisionID, "count-runtime-publish-002")); err != nil {
		t.Fatal(err)
	}
	got, err = resolve()
	if err != nil || got.RevisionID != next.ScheduleRevisionID || got.ActivationID != activated.ActivationID {
		t.Fatalf("active later head %+v %v", got, err)
	}
	third, err := s.SubmitSchedule(ctx, maker, policySubmit(next.ScheduleRevisionID, nil, "count-runtime-submit-003"))
	if err != nil {
		t.Fatal(err)
	}
	captured, resume := make(chan struct{}), make(chan struct{})
	type resolvedResult struct {
		decision application.BatchCountDecision
		err      error
	}
	result := make(chan resolvedResult, 1)
	go func() {
		var decision application.BatchCountDecision
		err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			request.Tx = batchCountSnapshotBarrierTx{Tx: tx, captured: captured, resume: resume}
			var e error
			decision, e = (BatchCountPolicyResolver{}).ResolveBatchCounts(ctx, request)
			return e
		})
		result <- resolvedResult{decision, err}
	}()
	<-captured
	if _, err = s.PublishSchedule(ctx, checker, policyPublish(third.ScheduleRevisionID, next.ScheduleRevisionID, "count-runtime-publish-003")); err != nil {
		close(resume)
		t.Fatal(err)
	}
	close(resume)
	old := <-result
	if old.err != nil || old.decision.RevisionID != next.ScheduleRevisionID {
		t.Fatalf("captured head changed %+v %v", old.decision, old.err)
	}
	request.PayerID = foreignPayer
	if _, err := resolve(); !errors.Is(err, application.ErrBatchCountConfiguration) {
		t.Fatalf("foreign payer %v", err)
	}
	request.PayerID = uuid.Nil
	h.AdminExec(`DELETE FROM platform.health_finance_policy_head WHERE tenant_id=$1`, tenant)
	if _, err := resolve(); !errors.Is(err, application.ErrBatchCountConfiguration) {
		t.Fatalf("missing active head %v", err)
	}
}
