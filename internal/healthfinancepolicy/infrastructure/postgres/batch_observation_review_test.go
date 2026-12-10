package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type batchSnapshotBarrierTx struct {
	pgx.Tx
	captured chan struct{}
	resume   <-chan struct{}
}

func (tx batchSnapshotBarrierTx) Begin(ctx context.Context) (pgx.Tx, error) {
	sp, err := tx.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	tx.Tx = sp
	return tx, nil
}

func (tx batchSnapshotBarrierTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	row := tx.Tx.QueryRow(ctx, sql, args...)
	if strings.Contains(sql, "HealthFinancePolicyBatchSnapshot") {
		return batchSnapshotBarrierRow{Row: row, captured: tx.captured, resume: tx.resume}
	}
	return row
}

type batchSnapshotBarrierRow struct {
	pgx.Row
	captured chan struct{}
	resume   <-chan struct{}
}

func (row batchSnapshotBarrierRow) Scan(dest ...any) error {
	err := row.Row.Scan(dest...)
	if err == nil {
		close(row.captured)
		<-row.resume
	}
	return err
}

type batchReviewResult struct {
	comparison application.BatchComparison
	err        error
}

func TestBatchObservationReviewKeepsCapturedPublishedRevision(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_BATCH_REVIEW_HEAD")
	maker := policyCaller(h, tenant, "hf_batch_review_head_maker")
	checker := policyCaller(h, tenant, "hf_batch_review_head_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	first, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "hf-batch-review-first-submit"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(first.ScheduleRevisionID, uuid.Nil, "hf-batch-review-first-publish")); err != nil {
		t.Fatal(err)
	}
	content, err := svc.CreateContent(context.Background(), maker, application.CreateContentCommand{
		Content: application.ContentInput{Key: domain.BatchDecisionThreshold, Scope: domain.Tenant, Currency: "TRY", Value: "10"},
		Key:     "hf-batch-review-head-content", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(first.ScheduleRevisionID,
		[]application.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-03-01"}}, "hf-batch-review-second-submit"))
	if err != nil {
		t.Fatal(err)
	}

	captured, resume := make(chan struct{}), make(chan struct{})
	result := make(chan batchReviewResult, 1)
	go func() {
		var comparison application.BatchComparison
		err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			in := batchObservationInput(tenant, batchSnapshotBarrierTx{Tx: tx, captured: captured, resume: resume})
			var observeErr error
			comparison, observeErr = (BatchObserver{}).ObserveBatch(ctx, in)
			return observeErr
		})
		result <- batchReviewResult{comparison, err}
	}()
	select {
	case <-captured:
	case <-time.After(10 * time.Second):
		close(resume)
		t.Fatal("batch snapshot was not captured")
	}
	if _, err := svc.PublishSchedule(context.Background(), checker,
		policyPublish(second.ScheduleRevisionID, first.ScheduleRevisionID, "hf-batch-review-second-publish")); err != nil {
		close(resume)
		t.Fatal(err)
	}
	close(resume)
	select {
	case got := <-result:
		if got.err != nil || got.comparison.Status != "compared" ||
			got.comparison.RevisionID != first.ScheduleRevisionID || got.comparison.Threshold.Decision.Value.String() != "100000" {
			t.Fatalf("captured revision changed: %+v %v", got.comparison, got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("captured batch observation did not finish")
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (BatchObserver{}).ObserveBatch(ctx, batchObservationInput(tenant, tx))
		if err != nil {
			return err
		}
		if got.RevisionID != second.ScheduleRevisionID || got.Threshold.Decision.Value.String() != "10" {
			t.Fatalf("new head not selected: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
