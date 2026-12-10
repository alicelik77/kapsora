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

type fixedBatchCountResolver struct {
	decision policyapp.BatchCountDecision
	err      error
	calls    int
}

func (r *fixedBatchCountResolver) ResolveBatchCounts(_ context.Context, in policyapp.BatchCountDecisionRequest) (policyapp.BatchCountDecision, error) {
	r.calls++
	if in.Tx == nil || in.TenantID == uuid.Nil || in.BatchID == uuid.Nil || !in.PeriodFrom.Equal(batchFrom) {
		return policyapp.BatchCountDecision{}, errors.New("invalid batch count request")
	}
	return r.decision, r.err
}

func activeBatchService(t *testing.T, f *fixture, r policyapp.BatchCountPolicyResolver) *application.Service {
	return activeBatchServiceWithAudit(t, f, r, auditpg.New())
}

func activeBatchServiceWithAudit(t *testing.T, f *fixture, r policyapp.BatchCountPolicyResolver, recorder audit.Recorder) *application.Service {
	t.Helper()
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		Claims: billinggw.NewClaims(f.claims), WorkItems: billingpg.NewWorkItems(nil),
		Audit: recorder, BatchPolicyObserver: policypg.BatchObserver{}, BatchCountPolicyResolver: r,
		Now: func() time.Time { return fixtureNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestActiveBatchCountSubmitIgnoresRetiredRowsAndAuditsAuthority(t *testing.T) {
	f := newFixture(t)
	in := f.submittedInvoice(t, "ACTIVE-COUNT-01", map[uuid.UUID]string{
		f.approvedClaim(t, "ACTIVE-COUNT-CLAIM-01", "100"): "100",
	})
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	// A JSON null in either retired row makes the seven-key legacy loader fail.
	f.setSetting(settings.KeyBatchMinInvoices, `null`)
	f.setSetting(settings.KeyBatchMaxInvoices, `"malformed"`)
	if _, err := f.invoices.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion); err == nil {
		t.Fatal("legacy submit accepted retired SQL-null setting")
	}
	r := &fixedBatchCountResolver{decision: policyapp.BatchCountDecision{
		Active: true, Minimum: 1, Maximum: 1, ActivationID: uuid.New(), RevisionID: uuid.New(),
		BusinessDate: "2026-03-17",
	}}
	svc := activeBatchService(t, f, r)
	submitted, err := svc.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion)
	if err != nil {
		t.Fatalf("active submit with retired bad rows: %v", err)
	}
	if r.calls != 1 || submitted.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("active result %+v calls %d", submitted.Batch, r.calls)
	}
	details := f.auditDetails(t, batch.Batch.ID, "batch.submit")
	if len(details) != 1 || details[0]["policy_decision_batch_count_minimum"] != float64(1) ||
		details[0]["policy_shadow_field_set"] != "batch_decision_threshold" {
		t.Fatalf("active audit %v", details)
	}
	for _, key := range []string{"policy_shadow_count_day", "policy_shadow_count_acceptance_equal", "policy_shadow_fields_equal"} {
		if _, ok := details[0][key]; ok {
			t.Fatalf("false shadow claim %s: %v", key, details[0])
		}
	}
}

func TestInstalledBatchCountResolverErrorFailsClosed(t *testing.T) {
	f := newFixture(t)
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	r := &fixedBatchCountResolver{err: policyapp.ErrBatchCountConfiguration}
	svc := activeBatchService(t, f, r)
	_, err := svc.SubmitBatch(context.Background(), rc, batch.Batch.ID, batch.Batch.RowVersion)
	if !errors.Is(err, policyapp.ErrBatchCountConfiguration) || r.calls != 1 {
		t.Fatalf("resolver failure %v calls %d", err, r.calls)
	}
	stored, err := f.invoices.GetBatch(context.Background(), rc, batch.Batch.ID)
	if err != nil || stored.Batch.Status != domain.BatchDraft || len(f.auditDetails(t, batch.Batch.ID, "batch.submit")) != 0 {
		t.Fatalf("failed submission mutated batch/audit: %+v %v", stored.Batch, err)
	}
}

func TestActiveBatchCountAuditFailureRollsBackEffects(t *testing.T) {
	f := newFixture(t)
	f.createReviewQueue(t)
	in := f.submittedInvoice(t, "ACTIVE-COUNT-ROLLBACK", map[uuid.UUID]string{
		f.approvedClaim(t, "ACTIVE-COUNT-ROLLBACK-CLAIM", "100"): "100",
	})
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	r := &fixedBatchCountResolver{decision: policyapp.BatchCountDecision{
		Active: true, Minimum: 1, Maximum: 1, ActivationID: uuid.New(), RevisionID: uuid.New(), BusinessDate: "2026-03-17",
	}}
	svc := activeBatchServiceWithAudit(t, f, r, failAfterBatchAudit{Recorder: auditpg.New(), action: "batch.submit"})
	_, err = svc.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion)
	if !errors.Is(err, errBatchAuditAfterWrite) {
		t.Fatalf("audit error %v", err)
	}
	stored, err := f.invoices.GetBatch(context.Background(), rc, batch.Batch.ID)
	if err != nil || stored.Batch.Status != domain.BatchDraft || f.invoiceStatus(t, in.Invoice.ID) != domain.StatusSubmitted ||
		len(f.auditDetails(t, batch.Batch.ID, "batch.submit")) != 0 || len(f.outboxTypes(t, batch.Batch.ID)) != 0 {
		t.Fatalf("active rollback %+v %v", stored.Batch, err)
	}
	if _, found := f.batchWorkItem(t, batch.Batch.ID); found {
		t.Fatal("active work item survived rollback")
	}
}

func TestActiveBatchCountHTTPReplaySkipsResolution(t *testing.T) {
	f := newFixture(t)
	in := f.submittedInvoice(t, "ACTIVE-COUNT-REPLAY", map[uuid.UUID]string{
		f.approvedClaim(t, "ACTIVE-COUNT-REPLAY-CLAIM", "100"): "100",
	})
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	r := &fixedBatchCountResolver{decision: policyapp.BatchCountDecision{
		Active: true, Minimum: 1, Maximum: 1, ActivationID: uuid.New(), RevisionID: uuid.New(), BusinessDate: "2026-03-17",
	}}
	svc := activeBatchService(t, f, r)
	handler := billinghttp.NewHandler(svc, nil, nil)
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(identity.WithRequestContext(req.Context(), rc)))
		})
	})
	router.Route("/batches", func(route chi.Router) {
		handler.BatchRoutes(route, billinghttp.BatchMiddlewares{SubmitBatch: idempotency.Middleware(f.h.App, idempotency.Options{
			CommandCode: "batch.submit",
			Scope: func(req *http.Request) (idempotency.Scope, bool) {
				actual, ok := identity.FromContext(req.Context())
				return idempotency.Scope{TenantID: actual.TenantID, ActorID: actual.Principal.ActorID}, ok
			},
			HashHeaders: []string{"If-Match"},
		})})
	})
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/batches/"+batch.Batch.ID.String()+"/submit", nil)
		req.Header.Set("If-Match", fmt.Sprintf("\"%d\"", filled.Batch.RowVersion))
		req.Header.Set(idempotency.KeyHeader, "active-count-replay-001")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	first := request()
	if first.Code != http.StatusOK {
		t.Fatalf("first %d %s", first.Code, first.Body.String())
	}
	r.err = policyapp.ErrBatchCountConfiguration
	second := request()
	if second.Code != first.Code || second.Body.String() != first.Body.String() ||
		second.Header().Get(idempotency.ReplayedHeader) != "true" || r.calls != 1 {
		t.Fatalf("replay %d %s; resolver calls %d", second.Code, second.Body.String(), r.calls)
	}
}
