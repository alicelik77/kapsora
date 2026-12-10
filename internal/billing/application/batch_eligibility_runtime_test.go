package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/billing/application"
	billinggw "github.com/celikbros/kapsora/internal/billing/infrastructure/gateway"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	claimapp "github.com/celikbros/kapsora/internal/claim/application"
	claimpg "github.com/celikbros/kapsora/internal/claim/infrastructure/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

type variableBatchEligibilityResolver struct {
	decision policyapp.BatchEligibilityDecision
	calls    int
}

func (r *variableBatchEligibilityResolver) ResolveBatchEligibility(_ context.Context, _ policyapp.BatchEligibilityRequest) (policyapp.BatchEligibilityDecision, error) {
	r.calls++
	return r.decision, nil
}

type capturingBatchProof struct {
	proofs []policyapp.BatchEligibilityProof
	err    error
}

func (r *capturingBatchProof) RecordBatchEligibility(_ context.Context, _ pgx.Tx, p policyapp.BatchEligibilityProof) (policyapp.BatchEligibilityProofResult, error) {
	if r.err != nil {
		return policyapp.BatchEligibilityProofResult{}, r.err
	}
	r.proofs = append(r.proofs, p)
	return policyapp.BatchEligibilityProofResult{DecisionID: uuid.New(), ProofHash: "safe-financial-proof"}, nil
}
func activeEligibilityService(t *testing.T, f *fixture, resolver *variableBatchEligibilityResolver, recorder *capturingBatchProof) *application.Service {
	t.Helper()
	cursors, _ := httpx.NewCursorCodec([]byte("billing-fixture-cursor-signing-key-32b"))
	svc, err := application.New(application.Deps{Pool: f.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		Claims: billinggw.NewClaims(f.claims), BatchEligibilityResolver: resolver, BatchEligibilityRecorder: recorder,
		Cursors: cursors, Now: func() time.Time { return fixtureNow }})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}
func eligibilityDecision(active bool, period time.Time) policyapp.BatchEligibilityDecision {
	activation, publication, schedule := uuid.New(), uuid.New(), uuid.New()
	return policyapp.BatchEligibilityDecision{Active: active, ActivationID: activation, PublicationID: publication, ScheduleID: schedule,
		BusinessDate: period.Format(time.DateOnly), Grouping: "NONE", Origin: "STRICT_DEFAULT",
		Epoch: policyapp.BatchEligibilityEpoch{Active: active, ActivationID: &activation, PublicationID: &publication, ScheduleID: &schedule}}
}

func TestBatchEligibilityPeriodDenialAndProofFailureAreAtomic(t *testing.T) {
	f := newFixture(t)
	claim := f.approvedClaim(t, "ELIGIBILITY-CLAIM-01", "100")
	in := f.submittedInvoice(t, "ELIGIBILITY-INVOICE-01", map[uuid.UUID]string{claim: "100"})
	rc := f.providerBatchRC()
	april := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	batch, err := f.invoices.CreateBatch(context.Background(), rc, application.CreateBatchInput{ProviderOrganizationID: f.provider, PeriodFrom: april, PeriodTo: april})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &variableBatchEligibilityResolver{decision: eligibilityDecision(true, april)}
	proof := &capturingBatchProof{}
	svc := activeEligibilityService(t, f, resolver, proof)
	_, err = svc.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if !errors.Is(err, application.ErrBatchPeriodIneligible) {
		t.Fatalf("period denial: %v", err)
	}
	stored, err := f.invoices.GetBatch(context.Background(), rc, batch.Batch.ID)
	if err != nil || len(stored.Invoices) != 0 || stored.Batch.RowVersion != batch.Batch.RowVersion || len(proof.proofs) != 0 {
		t.Fatalf("denial changed batch: %+v err %v proofs %d", stored, err, len(proof.proofs))
	}
	resolver.decision.CarryOvers = []policyapp.BatchCarryOver{{ExceptionID: uuid.New(), SourceFrom: invoiceDay, SourceTo: invoiceDay, TargetFrom: "2026-04-01", TargetTo: "2026-04-01"}}
	proof.err = errors.New("proof write failed")
	_, err = svc.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err == nil || err.Error() != "proof write failed" {
		t.Fatalf("proof error: %v", err)
	}
	stored, err = f.invoices.GetBatch(context.Background(), rc, batch.Batch.ID)
	if err != nil || len(stored.Invoices) != 0 || stored.Batch.RowVersion != batch.Batch.RowVersion {
		t.Fatalf("proof failure changed batch: %+v err %v", stored, err)
	}
	proof.err = nil
	filled, err := svc.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil || len(filled.Invoices) != 1 || len(proof.proofs) != 1 || *proof.proofs[0].Members[0].ExceptionID != resolver.decision.CarryOvers[0].ExceptionID {
		t.Fatalf("carry-over/proof result %+v %v proofs %d", filled, err, len(proof.proofs))
	}
}

func TestBatchEligibilitySubmitRevalidatesCurrentPublication(t *testing.T) {
	f := newFixture(t)
	rc := f.providerBatchRC()
	rc.StepUpValid = true
	claim := f.approvedClaim(t, "ELIG-REPUBLISH-CLAIM", "100")
	in := f.submittedInvoice(t, "ELIG-REPUBLISH-INVOICE", map[uuid.UUID]string{claim: "100"})
	april := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	batch, err := f.invoices.CreateBatch(context.Background(), rc, application.CreateBatchInput{ProviderOrganizationID: f.provider, PeriodFrom: april, PeriodTo: april})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &variableBatchEligibilityResolver{decision: eligibilityDecision(true, april)}
	resolver.decision.CarryOvers = []policyapp.BatchCarryOver{{ExceptionID: uuid.New(), SourceFrom: invoiceDay, SourceTo: invoiceDay, TargetFrom: "2026-04-01", TargetTo: "2026-04-01"}}
	proof := &capturingBatchProof{}
	svc := activeEligibilityService(t, f, resolver, proof)
	filled, err := svc.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	resolver.decision.PublicationID = uuid.New()
	resolver.decision.Epoch.PublicationID = &resolver.decision.PublicationID
	resolver.decision.CarryOvers = nil
	_, err = svc.SubmitBatch(context.Background(), rc, batch.Batch.ID, filled.Batch.RowVersion)
	if !errors.Is(err, application.ErrBatchPeriodIneligible) {
		t.Fatalf("submit accepted stale prior publication: %v", err)
	}
	stored, err := f.invoices.GetBatch(context.Background(), rc, batch.Batch.ID)
	if err != nil || stored.Batch.Status != "DRAFT" || len(stored.Invoices) != 1 || len(proof.proofs) != 1 || f.invoiceStatus(t, in.Invoice.ID) != "SUBMITTED" {
		t.Fatalf("submit denial changed effects %+v %v proofs %d", stored, err, len(proof.proofs))
	}
}

func TestBatchCandidateCursorRejectsActivationAndPublicationChanges(t *testing.T) {
	f := newFixture(t)
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	for i := 0; i < 3; i++ {
		claim := f.approvedClaim(t, "ELIG-CURSOR-CLAIM-"+string(rune('A'+i)), "10")
		f.submittedInvoice(t, "ELIG-CURSOR-INVOICE-"+string(rune('A'+i)), map[uuid.UUID]string{claim: "10"})
	}
	resolver := &variableBatchEligibilityResolver{decision: eligibilityDecision(false, batchFrom)}
	svc := activeEligibilityService(t, f, resolver, &capturingBatchProof{})
	first, err := svc.ListBatchInvoiceCandidates(context.Background(), rc, batch.Batch.ID, "", 1)
	if err != nil || len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatalf("first page %+v %v", first, err)
	}
	second, err := svc.ListBatchInvoiceCandidates(context.Background(), rc, batch.Batch.ID, first.NextCursor, 1)
	if err != nil || len(second.Items) != 1 || second.Items[0].InvoiceID == first.Items[0].InvoiceID {
		t.Fatalf("same epoch continuation %+v %v", second, err)
	}
	resolver.decision.Active = true
	resolver.decision.Epoch.Active = true
	_, err = svc.ListBatchInvoiceCandidates(context.Background(), rc, batch.Batch.ID, first.NextCursor, 1)
	if !errors.Is(err, application.ErrBatchCandidateCursorStale) {
		t.Fatalf("activation stale: %v", err)
	}
	newFirst, err := svc.ListBatchInvoiceCandidates(context.Background(), rc, batch.Batch.ID, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	publication := uuid.New()
	resolver.decision.Epoch.PublicationID = &publication
	_, err = svc.ListBatchInvoiceCandidates(context.Background(), rc, batch.Batch.ID, newFirst.NextCursor, 1)
	if !errors.Is(err, application.ErrBatchCandidateCursorStale) {
		t.Fatalf("publication stale: %v", err)
	}
}

func TestRealBatchGroupingClassifiesAllFiveCaseTypesAndRejectsWrongVersion(t *testing.T) {
	f := newFixture(t)
	health, err := healthapp.New(healthapp.Deps{Pool: f.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports()})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := claimapp.New(claimapp.Deps{Pool: f.h.App, Repo: claimpg.New(), BatchGroupingHealth: health})
	if err != nil {
		t.Fatal(err)
	}
	var refs []claimapp.BatchGroupingClaimRef
	for i, typ := range []string{"OUTPATIENT", "INPATIENT", "CHRONIC", "MATERNITY", "OTHER"} {
		claimID := f.approvedClaim(t, "ELIG-GROUP-CLAIM-"+string(rune('A'+i)), "10")
		var caseID uuid.UUID
		ctx, cancel := f.h.Ctx()
		err := f.h.Admin.QueryRow(ctx, `INSERT INTO health.health_case
			(tenant_id,person_id,program_id,enrollment_id,case_type,provider_organization_id)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, f.tenant, f.person, f.program, f.enrollment, typ, f.provider).Scan(&caseID)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		f.h.AdminExec(`UPDATE claim.claim SET domain_code='HEALTH',case_id=$3,source_type='HEALTH_CASE',source_id=$3
			WHERE tenant_id=$1 AND id=$2`, f.tenant, claimID, caseID)
		refs = append(refs, claimapp.BatchGroupingClaimRef{ClaimID: claimID, VersionNo: 1})
	}
	ctx := context.Background()
	err = db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(ctx context.Context, tx pgx.Tx) error {
		got, err := claims.ResolveBatchGrouping(ctx, tx, f.tenant, f.provider, refs, true)
		if err != nil {
			return err
		}
		if len(got) != 5 {
			t.Fatalf("classifications %d", len(got))
		}
		seen := map[string]bool{}
		for _, row := range got {
			if row.Status != "KNOWN" || row.CaseRowVersion < 1 || row.ClaimRowVersion < 1 || row.SourceRowVersion < 1 {
				t.Fatalf("classification %+v", row)
			}
			seen[row.CaseType] = true
		}
		if len(seen) != 5 {
			t.Fatalf("lost case type: %v", seen)
		}
		wrong := []claimapp.BatchGroupingClaimRef{{ClaimID: refs[0].ClaimID, VersionNo: 2}}
		bad, err := claims.ResolveBatchGrouping(ctx, tx, f.tenant, f.provider, wrong, true)
		if err != nil {
			return err
		}
		if len(bad) != 1 || bad[0].Status != "UNSUPPORTED" {
			t.Fatalf("wrong version %+v", bad)
		}
		outside, err := claims.ResolveBatchGrouping(ctx, tx, f.tenant, f.other, refs[:1], true)
		if err != nil {
			return err
		}
		if len(outside) != 1 || outside[0].Status != "UNSUPPORTED" {
			t.Fatalf("wrong provider %+v", outside)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func healthGroupingService(t *testing.T, f *fixture, resolver *variableBatchEligibilityResolver, proof *capturingBatchProof) *application.Service {
	t.Helper()
	health, err := healthapp.New(healthapp.Deps{Pool: f.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports()})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := claimapp.New(claimapp.Deps{Pool: f.h.App, Repo: claimpg.New(), BatchGroupingHealth: health})
	if err != nil {
		t.Fatal(err)
	}
	cursors, _ := httpx.NewCursorCodec([]byte("billing-fixture-cursor-signing-key-32b"))
	svc, err := application.New(application.Deps{Pool: f.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		Claims: billinggw.NewClaims(claims), BatchGrouping: billinggw.BatchGrouping{Claims: claims},
		BatchEligibilityResolver: resolver, BatchEligibilityRecorder: proof, Cursors: cursors,
		Audit: auditpg.New(),
		Now:   func() time.Time { return fixtureNow }})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}
func fixtureHealthClaim(t *testing.T, f *fixture, reference, typ string) uuid.UUID {
	t.Helper()
	claimID := f.approvedClaim(t, reference, "10")
	var caseID uuid.UUID
	ctx, cancel := f.h.Ctx()
	err := f.h.Admin.QueryRow(ctx, `INSERT INTO health.health_case
		(tenant_id,person_id,program_id,enrollment_id,case_type,provider_organization_id)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, f.tenant, f.person, f.program, f.enrollment, typ, f.provider).Scan(&caseID)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`UPDATE claim.claim SET domain_code='HEALTH',case_id=$3,source_type='HEALTH_CASE',source_id=$3
		WHERE tenant_id=$1 AND id=$2`, f.tenant, claimID, caseID)
	return claimID
}

func TestActiveHealthBatchGroupingRejectsMixedAllocationsWithoutChangingMembership(t *testing.T) {
	f := newFixture(t)
	rc := f.providerBatchRC()
	a := fixtureHealthClaim(t, f, "ELIG-HEALTH-CLAIM-A", "OUTPATIENT")
	b := fixtureHealthClaim(t, f, "ELIG-HEALTH-CLAIM-B", "CHRONIC")
	header := f.header("ELIG-HEALTH-INVOICE-A", "10")
	header.DomainCode = "HEALTH"
	first := f.submitHeader(t, header, a, "10")
	header = f.header("ELIG-HEALTH-INVOICE-B", "10")
	header.DomainCode = "HEALTH"
	second := f.submitHeader(t, header, b, "10")
	batch, err := f.invoices.CreateBatch(context.Background(), rc, application.CreateBatchInput{
		ProviderOrganizationID: f.provider, DomainCode: "HEALTH", PeriodFrom: batchFrom, PeriodTo: batchTo})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &variableBatchEligibilityResolver{decision: eligibilityDecision(true, batchFrom)}
	resolver.decision.Grouping = "HEALTH_CASE_TYPE"
	proof := &capturingBatchProof{}
	svc := healthGroupingService(t, f, resolver, proof)
	filled, err := svc.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{first.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil || len(proof.proofs) != 1 || len(proof.proofs[0].Members) != 1 || len(proof.proofs[0].Members[0].Sources) != 1 {
		t.Fatalf("initial health membership %+v %v proof %+v", filled, err, proof.proofs)
	}
	_, err = svc.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{first.Invoice.ID, second.Invoice.ID}, filled.Batch.RowVersion)
	if !errors.Is(err, application.ErrBatchGroupingMixed) {
		t.Fatalf("mixed denial %v", err)
	}
	stored, err := f.invoices.GetBatch(context.Background(), rc, batch.Batch.ID)
	if err != nil || len(stored.Invoices) != 1 || stored.Invoices[0].InvoiceID != first.Invoice.ID || stored.Batch.RowVersion != filled.Batch.RowVersion || len(proof.proofs) != 1 {
		t.Fatalf("mixed changed membership %+v %v proofs %d", stored, err, len(proof.proofs))
	}
	page, err := svc.ListBatchInvoiceCandidates(context.Background(), rc, batch.Batch.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[uuid.UUID]application.BatchInvoiceCandidateItem{}
	for _, item := range page.Items {
		byID[item.InvoiceID] = item
	}
	if !byID[first.Invoice.ID].Eligible || byID[second.Invoice.ID].Code != "BATCH_GROUPING_MIXED" {
		t.Fatalf("candidate compatibility %+v", page.Items)
	}
	details := f.auditDetails(t, batch.Batch.ID, "batch.invoices.put")
	if len(details) != 1 {
		t.Fatalf("audit count %d", len(details))
	}
	for _, v := range details[0] {
		if v == "CHRONIC" || v == "OUTPATIENT" {
			t.Fatalf("clinical label in audit: %v", details[0])
		}
	}
}

func TestBatchGroupingLocksRetainClaimAndCaseUntilCommit(t *testing.T) {
	f := newFixture(t)
	claimID := fixtureHealthClaim(t, f, "ELIG-LOCK-CLAIM", "OUTPATIENT")
	var caseID uuid.UUID
	ctx, cancel := f.h.Ctx()
	if err := f.h.Admin.QueryRow(ctx, `SELECT case_id FROM claim.claim WHERE tenant_id=$1 AND id=$2`, f.tenant, claimID).Scan(&caseID); err != nil {
		t.Fatal(err)
	}
	cancel()
	health, err := healthapp.New(healthapp.Deps{Pool: f.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports()})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := claimapp.New(claimapp.Deps{Pool: f.h.App, Repo: claimpg.New(), BatchGroupingHealth: health})
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan error, 1)
	release := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		err := db.WithTenantTx(context.Background(), f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(ctx context.Context, tx pgx.Tx) error {
			rows, err := claims.ResolveBatchGrouping(ctx, tx, f.tenant, f.provider, []claimapp.BatchGroupingClaimRef{{ClaimID: claimID, VersionNo: 1}}, true)
			if err != nil {
				ready <- err
				return err
			}
			if len(rows) != 1 || rows[0].Status != "KNOWN" {
				err = errors.New("classifier did not lock known source")
				ready <- err
				return err
			}
			ready <- nil
			<-release
			return nil
		})
		finished <- err
	}()
	if err := <-ready; err != nil {
		close(release)
		t.Fatal(err)
	}
	blocked := func(sql string, args ...any) {
		t.Helper()
		ctx, cancel := f.h.Ctx()
		defer cancel()
		tx, err := f.h.Admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '200ms'`); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, sql, args...)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			t.Fatalf("expected retained lock, got %v", err)
		}
	}
	blocked(`UPDATE claim.claim SET domain_code='GENERIC' WHERE tenant_id=$1 AND id=$2`, f.tenant, claimID)
	blocked(`UPDATE health.health_case SET case_type='OTHER' WHERE tenant_id=$1 AND id=$2`, f.tenant, caseID)
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`UPDATE claim.claim SET domain_code='GENERIC' WHERE tenant_id=$1 AND id=$2`, f.tenant, claimID)
	err = db.WithTenantTx(context.Background(), f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := claims.ResolveBatchGrouping(ctx, tx, f.tenant, f.provider, []claimapp.BatchGroupingClaimRef{{ClaimID: claimID, VersionNo: 1}}, true)
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].Status != "UNSUPPORTED" {
			t.Fatalf("post-commit classification %+v", rows)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
