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

type admissionSnapshotBarrierTx struct {
	pgx.Tx
	captured chan struct{}
	resume   <-chan struct{}
}

func (tx admissionSnapshotBarrierTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	row := tx.Tx.QueryRow(ctx, sql, args...)
	if strings.Contains(sql, "HealthFinancePolicyAdmissionRuntimeSnapshot") {
		return admissionSnapshotBarrierRow{Row: row, captured: tx.captured, resume: tx.resume}
	}
	return row
}

type admissionSnapshotBarrierRow struct {
	pgx.Row
	captured chan struct{}
	resume   <-chan struct{}
}

func (row admissionSnapshotBarrierRow) Scan(dest ...any) error {
	err := row.Row.Scan(dest...)
	if err == nil {
		close(row.captured)
		<-row.resume
	}
	return err
}

func resolveAdmissionReview(h *dbtest.Harness, tenant uuid.UUID, instant time.Time, barrier *admissionSnapshotBarrierTx) (application.AdmissionDecision, error) {
	var decision application.AdmissionDecision
	err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		resolverTx := tx
		if barrier != nil {
			copy := *barrier
			copy.Tx = tx
			resolverTx = copy
		}
		decision, err = (AdmissionPolicyResolver{}).ResolveAdmission(ctx, application.AdmissionDecisionRequest{
			Tx: resolverTx, TenantID: tenant, AdmissionAt: instant, Now: instant,
		})
		return err
	})
	return decision, err
}

type admissionReviewResolution struct {
	decision application.AdmissionDecision
	err      error
}

// A valid instant in year one becomes the Go zero time after civil-day
// normalization. The active resolver must not reject that resulting date.
func TestAdmissionRuntimeReviewYearOneCivilDay(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADMISSION_REVIEW_YEAR_ONE")
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1`, tenant)
	maker := policyCaller(h, tenant, "admission_review_year_one_maker")
	checker := policyCaller(h, tenant, "admission_review_year_one_checker")
	service := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	proposal, err := service.SubmitSchedule(ctx, maker, policySubmit(
		uuid.Nil, nil, "admission-review-year-one-submit"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishSchedule(ctx, checker, policyPublish(
		proposal.ScheduleRevisionID, uuid.Nil, "admission-review-year-one-publish")); err != nil {
		t.Fatal(err)
	}
	in := application.AdmissionActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, err := service.PreviewAdmissionActivation(ctx, checker, in)
	if err != nil || !preview.Ready {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	activated, err := service.ActivateAdmission(ctx, checker, application.ActivateAdmissionCommand{
		AdmissionActivationPreviewInput: in,
		ReviewFingerprint:               preview.ReviewFingerprint,
		TenantZone:                      preview.TenantZone,
		DateBasis:                       application.AdmissionDateBasis,
		DateTransitionAck:               application.AdmissionDateTransitionAck,
		Key:                             "admission-review-year-one-activate", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(1, time.January, 1, 12, 0, 0, 0, time.UTC)
	if instant.IsZero() {
		t.Fatal("fixture must be a nonzero instant")
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		decision, err := (AdmissionPolicyResolver{}).ResolveAdmission(ctx, application.AdmissionDecisionRequest{
			Tx: tx, TenantID: tenant, AdmissionAt: instant, Now: instant,
		})
		if err != nil {
			return err
		}
		if !decision.Active || !decision.Accepted || decision.AdmissionDay != "0001-01-01" ||
			decision.CommandDay != "0001-01-01" || decision.ActivationID != activated.ActivationID {
			t.Fatalf("year-one decision: %+v", decision)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionRuntimeReviewHydratesCapturedHead(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADMISSION_REVIEW_HEAD")
	service, checker, command := admissionReviewBaseline(t, h, tenant)
	activated, err := service.ActivateAdmission(context.Background(), checker, command)
	if err != nil {
		t.Fatal(err)
	}
	maker := policyCaller(h, tenant, "admission_review_head_maker")
	changed, err := service.CreateContent(context.Background(), maker, application.CreateContentCommand{
		Content: application.ContentInput{Key: domain.BackdateDays, Scope: domain.Tenant, Value: "0"},
		Key:     "admission-review-head-content", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	later, err := service.SubmitSchedule(context.Background(), maker, policySubmit(command.ExpectedHeadID,
		[]application.IntervalInput{{ContentVersionID: changed.ContentVersionID, From: "0001-01-01"}},
		"admission-review-head-submit"))
	if err != nil {
		t.Fatal(err)
	}
	captured, resume := make(chan struct{}), make(chan struct{})
	instant := time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)
	result := make(chan admissionReviewResolution, 1)
	go func() {
		decision, err := resolveAdmissionReview(h, tenant, instant, &admissionSnapshotBarrierTx{captured: captured, resume: resume})
		result <- admissionReviewResolution{decision, err}
	}()
	select {
	case <-captured:
	case <-time.After(10 * time.Second):
		close(resume)
		t.Fatal("admission snapshot was not captured")
	}
	if _, err := service.PublishSchedule(context.Background(), checker,
		policyPublish(later.ScheduleRevisionID, command.ExpectedHeadID, "admission-review-head-publish")); err != nil {
		close(resume)
		t.Fatal(err)
	}
	close(resume)
	select {
	case got := <-result:
		if got.err != nil || !got.decision.Active || got.decision.ActivationID != activated.ActivationID ||
			got.decision.RevisionID != command.ExpectedHeadID || got.decision.BackdateDays != 3 {
			t.Fatalf("captured head decision: %+v %v", got.decision, got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("captured admission resolution did not finish")
	}
	next, err := resolveAdmissionReview(h, tenant, instant, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Active || next.RevisionID != later.ScheduleRevisionID || next.BackdateDays != 0 {
		t.Fatalf("new head decision: %+v", next)
	}
}

func TestAdmissionRuntimeReviewKeepsCapturedInactiveAuthority(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADMISSION_REVIEW_INACTIVE_RACE")
	service, checker, command := admissionReviewBaseline(t, h, tenant)
	captured, resume := make(chan struct{}), make(chan struct{})
	instant := time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)
	result := make(chan admissionReviewResolution, 1)
	go func() {
		decision, err := resolveAdmissionReview(h, tenant, instant, &admissionSnapshotBarrierTx{captured: captured, resume: resume})
		result <- admissionReviewResolution{decision, err}
	}()
	select {
	case <-captured:
	case <-time.After(10 * time.Second):
		close(resume)
		t.Fatal("inactive admission snapshot was not captured")
	}
	activated, err := service.ActivateAdmission(context.Background(), checker, command)
	if err != nil {
		close(resume)
		t.Fatal(err)
	}
	close(resume)
	select {
	case got := <-result:
		if got.err != nil || got.decision.Active {
			t.Fatalf("captured inactive decision changed: %+v %v", got.decision, got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("captured inactive resolution did not finish")
	}
	next, err := resolveAdmissionReview(h, tenant, instant, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Active || next.ActivationID != activated.ActivationID {
		t.Fatalf("new active decision: %+v", next)
	}
}
