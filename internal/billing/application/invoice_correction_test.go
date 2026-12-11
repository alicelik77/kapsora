package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	claimdomain "github.com/celikbros/kapsora/internal/claim/domain"
)

// A batch rejection closes the claim unpaid, but it does not reopen the rejected invoice
// as a provider correction. The reviewer can still reverse an undecided batch decision.
func TestRejectedInvoiceCannotOpenCorrection(t *testing.T) {
	f := newFixture(t)
	rc := f.providerBatchRC()
	claim := f.approvedClaim(t, "CLM-CORR-REJ-01", "750")
	invoice := f.submittedInvoice(t, "CORRREJ01", map[uuid.UUID]string{claim: "750"})
	batch := f.submittedBatch(t, invoice.Invoice.ID)
	f.review(t, f.reviewerRC(f.reviewer), batch, invoice.Invoice.ID,
		application.ReviewBatchInvoiceInput{Decision: domain.DecisionReject, ReasonCode: "NOT_COVERED"})
	if got := f.invoiceStatus(t, invoice.Invoice.ID); got != domain.StatusRejected {
		t.Fatalf("reviewed invoice status = %s, want REJECTED", got)
	}
	if got := f.claimStatus(t, claim); got != claimdomain.StatusClosedUnpaid {
		t.Fatalf("reviewed claim status = %s, want CLOSED_UNPAID", got)
	}

	ctx := context.Background()
	beforeInvoices := f.invoiceCount(t)
	beforeAllocations := correctionRowCount(t, f, `SELECT count(*) FROM billing.invoice_claim WHERE tenant_id=$1`, f.tenant)
	beforeAudit := correctionRowCount(t, f,
		`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='invoice.create'`, f.tenant)
	_, err := f.invoices.CreateInvoice(ctx, rc,
		f.correctionHeader("CORRREJ02", "750", invoice.Invoice.ID))
	if !errors.Is(err, application.ErrNotSupersedable) {
		t.Fatalf("correction of REJECTED invoice = %v, want ErrNotSupersedable", err)
	}
	if got := f.invoiceCount(t); got != beforeInvoices {
		t.Errorf("refused correction changed invoice count from %d to %d", beforeInvoices, got)
	}
	if got := correctionRowCount(t, f, `SELECT count(*) FROM billing.invoice_claim WHERE tenant_id=$1`, f.tenant); got != beforeAllocations {
		t.Errorf("refused correction changed allocation count from %d to %d", beforeAllocations, got)
	}
	if got := correctionRowCount(t, f,
		`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='invoice.create'`, f.tenant); got != beforeAudit {
		t.Errorf("refused correction changed create audit count from %d to %d", beforeAudit, got)
	}
}

// A draft can outlive its returned parent. Submission's guarded parent update must then
// refuse it and roll back the child status and claim transition together.
func TestCorrectionSubmitRollsBackWhenParentLeavesReturned(t *testing.T) {
	f := newFixture(t)
	rc := f.financialRC()
	claim := f.approvedClaim(t, "CLM-CORR-STALE-01", "600")
	original := f.createInvoice(t, rc, "CORRSTALE01", "600")
	original = f.allocate(t, rc, original, claim, "600")
	submitted, err := f.invoices.SubmitInvoice(context.Background(), rc,
		original.Invoice.ID, original.Invoice.RowVersion)
	if err != nil {
		t.Fatalf("submit original: %v", err)
	}
	f.returnInvoice(submitted.Invoice.ID)
	returned, err := f.invoices.GetInvoice(context.Background(), rc, submitted.Invoice.ID)
	if err != nil {
		t.Fatalf("read returned parent: %v", err)
	}
	child, err := f.invoices.CreateInvoice(context.Background(), rc,
		f.correctionHeader("CORRSTALE02", "600", returned.Invoice.ID))
	if err != nil {
		t.Fatalf("create correction draft: %v", err)
	}
	if len(child.Allocations) != 1 || child.Allocations[0].ClaimID != claim || !child.Allocations[0].Active {
		t.Fatalf("correction did not copy an active allocation: %+v", child.Allocations)
	}
	// Simulate a legacy/racing parent state without adding a production transition. The
	// previous supersession SQL accepted REJECTED here; claims remain eligible, so the
	// submit reaches that SQL guard instead of failing an earlier claim check.
	seedStaleCorrectionParent(t, f, returned.Invoice.ID)
	if got := f.claimStatus(t, claim); got != claimdomain.StatusApproved {
		t.Fatalf("claim before failed submit = %s, want APPROVED", got)
	}

	_, err = f.invoices.SubmitInvoice(context.Background(), rc, child.Invoice.ID, child.Invoice.RowVersion)
	if !errors.Is(err, application.ErrNotSupersedable) {
		t.Fatalf("submit with rejected parent = %v, want ErrNotSupersedable", err)
	}
	gotChild, err := f.invoices.GetInvoice(context.Background(), rc, child.Invoice.ID)
	if err != nil {
		t.Fatalf("read child after refused submit: %v", err)
	}
	if gotChild.Invoice.Status != domain.StatusDraft || gotChild.Invoice.RowVersion != child.Invoice.RowVersion {
		t.Errorf("child changed on refused submit: status=%s version=%d", gotChild.Invoice.Status, gotChild.Invoice.RowVersion)
	}
	if len(gotChild.Allocations) != 1 || !gotChild.Allocations[0].Active {
		t.Errorf("child allocation changed on refused submit: %+v", gotChild.Allocations)
	}
	if got := f.claimStatus(t, claim); got != claimdomain.StatusApproved {
		t.Errorf("claim after refused submit = %s, want APPROVED", got)
	}
	parent, err := f.invoices.GetInvoice(context.Background(), rc, returned.Invoice.ID)
	if err != nil {
		t.Fatalf("read parent after refused submit: %v", err)
	}
	if parent.Invoice.Status != domain.StatusRejected || parent.Invoice.SupersededByInvoiceID != nil {
		t.Errorf("parent mutated by refused submit: status=%s successor=%v", parent.Invoice.Status, parent.Invoice.SupersededByInvoiceID)
	}
	if got := correctionRowCount(t, f, `SELECT count(*) FROM audit.event WHERE tenant_id=$1
		AND action_code='invoice.submit' AND resource_id=$2`, f.tenant, child.Invoice.ID); got != 0 {
		t.Errorf("refused submit wrote %d success audit rows", got)
	}
	if got := correctionRowCount(t, f, `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1
		AND event_type=$2 AND aggregate_id=$3`, f.tenant, application.SubmittedEvent, child.Invoice.ID); got != 0 {
		t.Errorf("refused submit wrote %d submitted outbox rows", got)
	}
}

func correctionRowCount(t *testing.T, f *fixture, query string, args ...any) int {
	t.Helper()
	var count int
	if err := f.h.Admin.QueryRow(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count correction rows: %v", err)
	}
	return count
}

func seedStaleCorrectionParent(t *testing.T, f *fixture, id uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tx, err := f.h.Admin.Begin(ctx)
	if err != nil {
		t.Fatalf("begin stale-parent fixture: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// A normal status trigger would reactivate the parent's historic allocations and
	// collide with the draft's live copy. This fixture needs the legacy row state only.
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatalf("set fixture replication role: %v", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE billing.invoice SET status='REJECTED'
		WHERE tenant_id=$1 AND id=$2`, f.tenant, id); err != nil {
		t.Fatalf("seed rejected stale parent: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit stale-parent fixture: %v", err)
	}
}
