package application_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/billing/application"
	billinggw "github.com/celikbros/kapsora/internal/billing/infrastructure/gateway"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	billinghttp "github.com/celikbros/kapsora/internal/billing/transport/http"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

type countingPolicyObserver struct{ calls atomic.Int32 }

type countingInvoiceResolver struct{ calls atomic.Int32 }

func (r *countingInvoiceResolver) ResolveInvoice(ctx context.Context, in policyapp.InvoiceDecisionRequest) (policyapp.InvoiceDecision, error) {
	r.calls.Add(1)
	return (policypg.InvoicePolicyResolver{}).ResolveInvoice(ctx, in)
}

func (o *countingPolicyObserver) ObserveInvoice(ctx context.Context, in policyapp.InvoiceObservation) (policyapp.InvoiceComparison, error) {
	o.calls.Add(1)
	return (policypg.InvoiceObserver{}).ObserveInvoice(ctx, in)
}

type failedShadowReadObserver struct{}

var errReviewAuditAfterWrite = errors.New("review: fail after submit audit write")

type failAfterSubmitAudit struct{ audit.Recorder }

func (r failAfterSubmitAudit) Record(ctx context.Context, tx pgx.Tx, event audit.Event) error {
	if err := r.Recorder.Record(ctx, tx, event); err != nil {
		return err
	}
	if event.ActionCode == "invoice.submit" {
		return errReviewAuditAfterWrite
	}
	return nil
}

func (failedShadowReadObserver) ObserveInvoice(ctx context.Context, in policyapp.InvoiceObservation) (policyapp.InvoiceComparison, error) {
	in.Tx = &failedShadowReadTx{Tx: in.Tx}
	return (policypg.InvoiceObserver{}).ObserveInvoice(ctx, in)
}

type failedShadowReadTx struct {
	pgx.Tx
	failHead bool
}

func (tx *failedShadowReadTx) Begin(ctx context.Context) (pgx.Tx, error) {
	sp, err := tx.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &failedShadowReadTx{Tx: sp, failHead: true}, nil
}

func (tx *failedShadowReadTx) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	if tx.failHead {
		tx.failHead = false
		return tx.Tx.QueryRow(ctx, `SELECT * FROM platform.shadow_missing_relation`)
	}
	return tx.Tx.QueryRow(ctx, query, args...)
}

// The observer triggers a real PostgreSQL statement failure inside its savepoint. The
// invoice, claim, outbox and audit must still commit using the legacy decision.
func TestPolicyShadowSQLFailureDoesNotAbortInvoiceSubmit(t *testing.T) {
	f := newFixture(t)
	rc := f.financialRC()
	claim := f.approvedClaim(t, "CLM-20260301-REVSQL01", "100")
	view := f.createInvoice(t, rc, "REVSQL01", "100")
	view = f.allocate(t, rc, view, claim, "100")
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Claims: billinggw.NewClaims(f.claims),
		Audit: auditpg.New(), PolicyShadow: failedShadowReadObserver{},
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	if _, err := svc.SubmitInvoice(context.Background(), rc, view.Invoice.ID, view.Invoice.RowVersion); err != nil {
		t.Fatalf("legacy submit after shadow SQL error: %v", err)
	}
	if got := f.claimStatus(t, claim); got != "INVOICED" {
		t.Errorf("claim status = %s, want INVOICED", got)
	}
	rows := f.auditFor(t, "INVOICE", view.Invoice.ID, "invoice.submit")
	if len(rows) != 1 || rows[0]["policy_shadow_status"] != "unavailable" || rows[0]["policy_shadow_code"] != "shadow_read_unavailable" {
		t.Fatalf("safe persisted audit after SQL failure = %#v", rows)
	}
	if strings.Contains(fmt.Sprint(rows[0]), "shadow_missing_relation") {
		t.Fatal("raw SQL error leaked into audit")
	}
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var events int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1 AND event_type=$2 AND aggregate_id=$3`, f.tenant, application.SubmittedEvent, view.Invoice.ID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Errorf("submitted outbox events = %d, want 1", events)
	}
}

// A shadow observation made before the image gate does not create durable evidence when
// that legacy gate rejects the command.
func TestPolicyShadowRejectedLegacySubmitLeavesNoAudit(t *testing.T) {
	f := newFixture(t)
	rc := f.financialRC()
	claim := f.approvedClaim(t, "CLM-20260301-REVREJ01", "100")
	header := f.header("REVREJ01", "100")
	header.DocumentID = nil
	view, err := f.invoices.CreateInvoice(context.Background(), rc, header)
	if err != nil {
		t.Fatal(err)
	}
	view = f.allocate(t, rc, view, claim, "100")
	observer := &countingPolicyObserver{}
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Claims: billinggw.NewClaims(f.claims),
		Audit: auditpg.New(), PolicyShadow: observer,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.SubmitInvoice(context.Background(), rc, view.Invoice.ID, view.Invoice.RowVersion)
	if !errors.Is(err, application.ErrImageRequired) {
		t.Fatalf("legacy image gate returned %v", err)
	}
	if observer.calls.Load() != 1 {
		t.Fatalf("shadow observation calls = %d, want 1", observer.calls.Load())
	}
	if got := len(f.auditFor(t, "INVOICE", view.Invoice.ID, "invoice.submit")); got != 0 {
		t.Errorf("rejected submit wrote %d audit rows", got)
	}
	if got := f.claimStatus(t, claim); got != "APPROVED" {
		t.Errorf("rejected claim status = %s, want APPROVED", got)
	}
}

// Even after the shadow observation, status change, claim transition, event and audit
// insert have run, a later error must roll back all of them together.
func TestPolicyShadowSubmitAuditFailureRollsBackEveryWrite(t *testing.T) {
	f := newFixture(t)
	rc := f.financialRC()
	claim := f.approvedClaim(t, "CLM-20260301-REVROLL1", "100")
	view := f.createInvoice(t, rc, "REVROLL1", "100")
	view = f.allocate(t, rc, view, claim, "100")
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Claims: billinggw.NewClaims(f.claims),
		Audit: failAfterSubmitAudit{auditpg.New()}, PolicyShadow: policypg.InvoiceObserver{},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.SubmitInvoice(context.Background(), rc, view.Invoice.ID, view.Invoice.RowVersion)
	if !errors.Is(err, errReviewAuditAfterWrite) {
		t.Fatalf("submit error = %v, want injected post-audit failure", err)
	}
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var status string
	if err := f.h.Admin.QueryRow(ctx, `SELECT status FROM billing.invoice WHERE tenant_id=$1 AND id=$2`, f.tenant, view.Invoice.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "DRAFT" || f.claimStatus(t, claim) != "APPROVED" {
		t.Errorf("rolled-back invoice/claim status = %s/%s, want DRAFT/APPROVED", status, f.claimStatus(t, claim))
	}
	if got := len(f.auditFor(t, "INVOICE", view.Invoice.ID, "invoice.submit")); got != 0 {
		t.Errorf("rolled-back submit left %d audit rows", got)
	}
	var events int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1 AND event_type=$2 AND aggregate_id=$3`, f.tenant, application.SubmittedEvent, view.Invoice.ID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Errorf("rolled-back submit left %d outbox events", events)
	}
}

// The actual submit route is wrapped with its production idempotency middleware. A replay
// must return the stored response without entering the policy observer after settings change.
func TestPolicyShadowSubmitHTTPReplayDoesNotObserveAgain(t *testing.T) {
	f := newFixture(t)
	rc := f.financialRC()
	claim := f.approvedClaim(t, "CLM-20260301-REVSHD01", "100")
	view := f.createInvoice(t, rc, "REVSHD01", "100")
	view = f.allocate(t, rc, view, claim, "100")

	observer := &countingPolicyObserver{}
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Claims: billinggw.NewClaims(f.claims),
		Audit: auditpg.New(), PolicyShadow: observer,
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	handler := billinghttp.NewHandler(svc, nil, nil)
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(identity.WithRequestContext(r.Context(), rc)))
		})
	})
	router.Route("/invoices", func(r chi.Router) {
		handler.Routes(r, billinghttp.Middlewares{SubmitInvoice: idempotency.Middleware(f.h.App, idempotency.Options{
			CommandCode: "invoice.submit",
			Scope: func(r *http.Request) (idempotency.Scope, bool) {
				actual, ok := identity.FromContext(r.Context())
				return idempotency.Scope{TenantID: actual.TenantID, ActorID: actual.Principal.ActorID}, ok
			},
			HashHeaders: []string{"If-Match"},
		})})
	})
	request := func() *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/invoices/"+view.Invoice.ID.String()+"/submit", nil)
		r.Header.Set("If-Match", fmt.Sprintf("\"%d\"", view.Invoice.RowVersion))
		r.Header.Set(idempotency.KeyHeader, "review-shadow-replay-key-01")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	first := request()
	if first.Code != http.StatusOK {
		t.Fatalf("first submit: %d %s", first.Code, first.Body.String())
	}
	if got := observer.calls.Load(); got != 1 {
		t.Fatalf("first observation calls = %d, want 1", got)
	}
	rows := f.auditFor(t, "INVOICE", view.Invoice.ID, "invoice.submit")
	if len(rows) != 1 || rows[0]["policy_shadow_status"] != "no_published_head" || rows[0]["policy_shadow_actual_tolerance"] != "0.01" {
		t.Fatalf("persisted audit after submit = %#v", rows)
	}
	if _, hasRevision := rows[0]["policy_shadow_revision_id"]; hasRevision {
		t.Fatalf("no-head observation invented a revision: %#v", rows[0])
	}

	f.setSetting("billing.allocation_tolerance", `"0"`)
	second := request()
	if second.Code != first.Code || second.Body.String() != first.Body.String() || second.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatalf("replay = %d %q %q; first = %d %q", second.Code, second.Body.String(), second.Header().Get(idempotency.ReplayedHeader), first.Code, first.Body.String())
	}
	if got := observer.calls.Load(); got != 1 {
		t.Errorf("replay observed policy %d times, want 1", got)
	}
	if got := len(f.auditFor(t, "INVOICE", view.Invoice.ID, "invoice.submit")); got != 1 {
		t.Errorf("submit audit rows = %d, want 1", got)
	}
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var events int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1 AND event_type=$2 AND aggregate_id=$3`, f.tenant, application.SubmittedEvent, view.Invoice.ID).Scan(&events); err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	if events != 1 {
		t.Errorf("submitted outbox events = %d, want 1", events)
	}
}

func TestInvoicePolicySubmitHTTPReplayDoesNotResolveAgain(t *testing.T) {
	f := newFixture(t)
	rc := f.financialRC()
	claim := f.approvedClaim(t, "CLM-20260301-REVRUN01", "100")
	view := f.createInvoice(t, rc, "REVRUN01", "100")
	view = f.allocate(t, rc, view, claim, "100")
	resolver := &countingInvoiceResolver{}
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Claims: billinggw.NewClaims(f.claims),
		Audit: auditpg.New(), PolicyResolver: resolver,
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := billinghttp.NewHandler(svc, nil, nil)
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(identity.WithRequestContext(r.Context(), rc)))
		})
	})
	router.Route("/invoices", func(r chi.Router) {
		handler.Routes(r, billinghttp.Middlewares{SubmitInvoice: idempotency.Middleware(f.h.App, idempotency.Options{
			CommandCode: "invoice.submit",
			Scope: func(r *http.Request) (idempotency.Scope, bool) {
				actual, ok := identity.FromContext(r.Context())
				return idempotency.Scope{TenantID: actual.TenantID, ActorID: actual.Principal.ActorID}, ok
			},
			HashHeaders: []string{"If-Match"},
		})})
	})
	request := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/invoices/"+view.Invoice.ID.String()+"/submit", nil)
		r.Header.Set("If-Match", fmt.Sprintf("\"%d\"", view.Invoice.RowVersion))
		r.Header.Set(idempotency.KeyHeader, "review-runtime-replay-key-01")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	first := request()
	if first.Code != http.StatusOK || resolver.calls.Load() != 1 {
		t.Fatalf("initial runtime resolution: status=%d calls=%d body=%s", first.Code, resolver.calls.Load(), first.Body.String())
	}
	f.setSetting("billing.allocation_tolerance", `"0"`)
	second := request()
	if second.Code != first.Code || second.Body.String() != first.Body.String() ||
		second.Header().Get(idempotency.ReplayedHeader) != "true" || resolver.calls.Load() != 1 {
		t.Fatalf("runtime replay: status=%d calls=%d body=%s", second.Code, resolver.calls.Load(), second.Body.String())
	}
	if got := len(f.auditFor(t, "INVOICE", view.Invoice.ID, "invoice.submit")); got != 1 {
		t.Fatalf("replay wrote %d submit audits", got)
	}
}

var _ policyapp.InvoiceObserver = (*countingPolicyObserver)(nil)
