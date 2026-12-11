package application_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	billinggw "github.com/celikbros/kapsora/internal/billing/infrastructure/gateway"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/billing/settings"
	billinghttp "github.com/celikbros/kapsora/internal/billing/transport/http"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

type recordingBatchObserver struct {
	calls []policyapp.BatchObservation
}

func (o *recordingBatchObserver) ObserveBatch(ctx context.Context, in policyapp.BatchObservation) (policyapp.BatchComparison, error) {
	o.calls = append(o.calls, in)
	return (policypg.BatchObserver{}).ObserveBatch(ctx, in)
}

func TestBatchShadowUsesEachSuccessfulCommandsOwnInputs(t *testing.T) {
	observer := &recordingBatchObserver{}
	f := newFixtureWithObservers(t, nil, observer)
	f.setSetting(settings.KeyBatchDecisionThreshold, `"100"`)
	rc := f.providerBatchRC()
	in := f.submittedInvoice(t, "SHADOW-BATCH-01", map[uuid.UUID]string{
		f.approvedClaim(t, "SHADOW-CLAIM-01", "500"): "500",
	})
	batch := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(context.Background(), rc, batch.Batch.ID,
		[]uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatalf("put invoices: %v", err)
	}
	if _, err := f.invoices.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("legacy step-up refusal = %v", err)
	}
	if len(observer.calls) != 0 {
		t.Fatalf("denied submit observed %d times", len(observer.calls))
	}
	rc.StepUpValid = true
	submitted, err := f.invoices.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(observer.calls) != 1 {
		t.Fatalf("successful submit observed %d times", len(observer.calls))
	}
	checkBatchObservation(t, observer.calls[0], f, submitted, "batch.submit", "500", 1)
	checkBatchShadowAudit(t, f, submitted.Batch.ID, "batch.submit")

	reviewer := f.reviewerRC(f.reviewer)
	reviewed := f.review(t, reviewer, submitted, in.Invoice.ID, application.ReviewBatchInvoiceInput{
		Decision: domain.DecisionReject, ReasonCode: "NOT_COVERED",
	})
	decided, err := f.invoices.DecideBatch(context.Background(), reviewer, reviewed.Batch.ID, reviewed.Batch.RowVersion)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if len(observer.calls) != 2 {
		t.Fatalf("submit and decide observed %d times", len(observer.calls))
	}
	checkBatchObservation(t, observer.calls[1], f, decided, "batch.decide", "0", 1)
	if observer.calls[1].ActualMinInvoices != 0 || observer.calls[1].ActualMaxInvoices != 0 {
		t.Fatalf("decide received count policy values: %+v", observer.calls[1])
	}
	checkBatchShadowAudit(t, f, decided.Batch.ID, "batch.decide")
}

func checkBatchObservation(t *testing.T, got policyapp.BatchObservation, f *fixture, view application.BatchView, consumer, amount string, count int) {
	t.Helper()
	if got.Tx == nil || got.TenantID != f.tenant || got.BatchID != view.Batch.ID || got.PayerID != uuid.Nil ||
		got.Consumer != consumer || !got.PeriodFrom.Equal(batchFrom) || !got.Now.Equal(fixtureNow) ||
		got.Currency != view.Batch.CurrencyCode || got.InvoiceCount != count || got.Amount != amount ||
		got.ActualDecisionThreshold != "100" {
		t.Fatalf("%s observation has wrong command inputs: %+v", consumer, got)
	}
	if consumer == "batch.submit" && (got.ActualMinInvoices != 1 || got.ActualMaxInvoices <= 0) {
		t.Fatalf("submit did not receive legacy count pair: %+v", got)
	}
}

func checkBatchShadowAudit(t *testing.T, f *fixture, id uuid.UUID, action string) {
	t.Helper()
	rows := f.auditDetails(t, id, action)
	if len(rows) != 1 {
		t.Fatalf("%s audit rows = %d", action, len(rows))
	}
	if rows[0]["policy_shadow_consumer"] != action || rows[0]["policy_shadow_actual_origin"] != "legacy_runtime" ||
		rows[0]["policy_shadow_status"] != "no_published_head" {
		t.Fatalf("%s shadow audit = %v", action, rows[0])
	}
}

var errBatchAuditAfterWrite = errors.New("batch test: audit failed after insert")

type failAfterBatchAudit struct {
	audit.Recorder
	action string
}

func (r failAfterBatchAudit) Record(ctx context.Context, tx pgx.Tx, event audit.Event) error {
	if err := r.Recorder.Record(ctx, tx, event); err != nil {
		return err
	}
	if event.ActionCode == r.action {
		return errBatchAuditAfterWrite
	}
	return nil
}

func batchServiceForTest(t *testing.T, f *fixture, recorder audit.Recorder, observer policyapp.BatchObserver) *application.Service {
	t.Helper()
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		Claims: billinggw.NewClaims(f.claims), WorkItems: billingpg.NewWorkItems(nil),
		Audit: recorder, BatchPolicyObserver: observer,
		Now: func() time.Time { return fixtureNow },
	})
	if err != nil {
		t.Fatalf("batch service: %v", err)
	}
	return svc
}

func TestBatchShadowSubmitAuditFailureRollsBackEffects(t *testing.T) {
	f := newFixture(t)
	f.createReviewQueue(t)
	in := f.submittedInvoice(t, "SHADOW-ROLL-SUB", map[uuid.UUID]string{
		f.approvedClaim(t, "SHADOW-ROLL-SUB-CLAIM", "100"): "100",
	})
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	observer := &recordingBatchObserver{}
	svc := batchServiceForTest(t, f, failAfterBatchAudit{Recorder: auditpg.New(), action: "batch.submit"}, observer)
	_, err = svc.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion)
	if !errors.Is(err, errBatchAuditAfterWrite) {
		t.Fatalf("submit audit error = %v", err)
	}
	if len(observer.calls) != 1 {
		t.Fatalf("observations = %d", len(observer.calls))
	}
	stored, err := f.invoices.GetBatch(context.Background(), rc, batch.Batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Batch.Status != domain.BatchDraft || f.invoiceStatus(t, in.Invoice.ID) != domain.StatusSubmitted {
		t.Fatalf("rolled back statuses = %s/%s", stored.Batch.Status, f.invoiceStatus(t, in.Invoice.ID))
	}
	if len(f.auditDetails(t, batch.Batch.ID, "batch.submit")) != 0 || len(f.outboxTypes(t, batch.Batch.ID)) != 0 {
		t.Fatal("submit audit or outbox survived rollback")
	}
	if _, found := f.batchWorkItem(t, batch.Batch.ID); found {
		t.Fatal("submit work item survived rollback")
	}
}

func TestBatchShadowDecideAuditFailureRollsBackEffects(t *testing.T) {
	f := newFixture(t)
	f.createReviewQueue(t)
	in := f.submittedInvoice(t, "SHADOW-ROLL-DEC", map[uuid.UUID]string{
		f.approvedClaim(t, "SHADOW-ROLL-DEC-CLAIM", "100"): "100",
	})
	batch := f.submittedBatch(t, in.Invoice.ID)
	reviewer := f.reviewerRC(f.reviewer)
	view := f.approveAll(t, reviewer, batch)
	observer := &recordingBatchObserver{}
	svc := batchServiceForTest(t, f, failAfterBatchAudit{Recorder: auditpg.New(), action: "batch.decide"}, observer)
	_, err := svc.DecideBatch(context.Background(), reviewer, view.Batch.ID, view.Batch.RowVersion)
	if !errors.Is(err, errBatchAuditAfterWrite) {
		t.Fatalf("decide audit error = %v", err)
	}
	if len(observer.calls) != 1 {
		t.Fatalf("observations = %d", len(observer.calls))
	}
	stored, err := f.invoices.GetBatch(context.Background(), reviewer, batch.Batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Batch.Status != domain.BatchUnderReview || f.invoiceStatus(t, in.Invoice.ID) != domain.StatusInBatch {
		t.Fatalf("rolled back statuses = %s/%s", stored.Batch.Status, f.invoiceStatus(t, in.Invoice.ID))
	}
	if len(f.auditDetails(t, batch.Batch.ID, "batch.decide")) != 0 || len(f.outboxTypes(t, batch.Batch.ID)) != 1 {
		t.Fatal("decide audit or outbox survived rollback")
	}
	if item, found := f.batchWorkItem(t, batch.Batch.ID); !found || item.Status != "CLAIMED" || item.Assignee.UUID != f.reviewer {
		t.Fatalf("work item after rollback = %+v, found=%v", item, found)
	}
}

func TestBatchShadowSubmitHTTPReplaySkipsObservation(t *testing.T) {
	f := newFixture(t)
	in := f.submittedInvoice(t, "SHADOW-REPLAY", map[uuid.UUID]string{
		f.approvedClaim(t, "SHADOW-REPLAY-CLAIM", "100"): "100",
	})
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	observer := &recordingBatchObserver{}
	svc := batchServiceForTest(t, f, auditpg.New(), observer)
	handler := billinghttp.NewHandler(svc, nil, nil)
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(identity.WithRequestContext(r.Context(), rc)))
		})
	})
	router.Route("/batches", func(r chi.Router) {
		handler.BatchRoutes(r, billinghttp.BatchMiddlewares{SubmitBatch: idempotency.Middleware(f.h.App, idempotency.Options{
			CommandCode: "batch.submit",
			Scope: func(r *http.Request) (idempotency.Scope, bool) {
				actual, ok := identity.FromContext(r.Context())
				return idempotency.Scope{TenantID: actual.TenantID, ActorID: actual.Principal.ActorID}, ok
			},
			HashHeaders: []string{"If-Match"},
		})})
	})
	request := func() *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/batches/"+batch.Batch.ID.String()+"/submit", nil)
		r.Header.Set("If-Match", fmt.Sprintf("\"%d\"", filled.Batch.RowVersion))
		r.Header.Set(idempotency.KeyHeader, "batch-shadow-replay-01")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	first := request()
	if first.Code != http.StatusOK {
		t.Fatalf("submit = %d %s", first.Code, first.Body.String())
	}
	f.setSetting(settings.KeyBatchDecisionThreshold, `"1"`)
	second := request()
	if second.Code != first.Code || second.Body.String() != first.Body.String() || second.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatalf("replay = %d %s, first = %d %s", second.Code, second.Body.String(), first.Code, first.Body.String())
	}
	if len(observer.calls) != 1 || len(f.auditDetails(t, batch.Batch.ID, "batch.submit")) != 1 || len(f.outboxTypes(t, batch.Batch.ID)) != 1 {
		t.Fatalf("replay effects: observations=%d audit=%d outbox=%d", len(observer.calls), len(f.auditDetails(t, batch.Batch.ID, "batch.submit")), len(f.outboxTypes(t, batch.Batch.ID)))
	}
}
