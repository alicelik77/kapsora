package application_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/report/application"
)

func TestReportReadsUseOnlyTheirOwnPermissionScopes(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := f.ctx()
	defer cancel()
	f.seedClaim(t, f.provider, "PENDING_FINANCIAL", "300", "Own", fixtureNow.Add(-time.Hour))
	f.seedClaim(t, f.rival, "PENDING_FINANCIAL", "900", "Other", fixtureNow.Add(-time.Hour))

	rc := f.providerRC(f.provider)
	rc.Scopes = []identity.Scope{organizationGrant(f.rival)}
	rc.PermissionScopes[application.PermissionExport] = []identity.Scope{organizationGrant(f.rival)}
	if _, err := f.reports.ProviderStatement(ctx, rc, f.rival, &statementFrom, &statementTo, "TRY"); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("unrelated export scope allowed rival statement: %v", err)
	}
	if _, err := f.reports.ProviderStatement(ctx, rc, f.provider, &statementFrom, &statementTo, "TRY"); err != nil {
		t.Fatalf("own report.read statement: %v", err)
	}
	board, err := f.reports.Dashboard(ctx, rc)
	if err != nil {
		t.Fatalf("provider dashboard: %v", err)
	}
	if got := statusCount(board.ClaimsByStatus, "PENDING_FINANCIAL"); got != 1 {
		t.Fatalf("provider pending claims = %d, want one report.read provider", got)
	}

	rc.PermissionScopes[application.PermissionRead] = nil
	if _, err := f.reports.ProviderStatement(ctx, rc, f.provider, &statementFrom, &statementTo, "TRY"); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("missing read provenance allowed statement: %v", err)
	}
	board, err = f.reports.Dashboard(ctx, rc)
	if err != nil {
		t.Fatalf("missing-provenance dashboard: %v", err)
	}
	if got := statusCount(board.ClaimsByStatus, "PENDING_FINANCIAL"); got != 0 {
		t.Fatalf("missing provenance counted %d claims", got)
	}

	rc.PermissionScopes[application.PermissionRead] = []identity.Scope{{Type: "TENANT"}}
	board, err = f.reports.Dashboard(ctx, rc)
	if err != nil {
		t.Fatalf("tenant report.read dashboard: %v", err)
	}
	if got := statusCount(board.ClaimsByStatus, "PENDING_FINANCIAL"); got != 2 {
		t.Fatalf("tenant report.read counted %d claims, want both providers", got)
	}
}

func TestDashboardBatchSLARequiresLinkedAuthorizedBatch(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := f.ctx()
	defer cancel()
	var queue uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO workflow.work_queue (tenant_id, code, name, domain_code, sla_minutes)
		VALUES ($1, 'BATCH_REVIEW', 'Batch Review', 'GENERIC', 1440) RETURNING id`, f.tenant).Scan(&queue); err != nil {
		t.Fatalf("seed batch review queue: %v", err)
	}
	seedBatch := func(provider uuid.UUID) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := f.h.Admin.QueryRow(ctx, `
			INSERT INTO billing.batch (tenant_id, reference, provider_organization_id,
			                           payer_organization_id, currency_code, period_from, period_to,
			                           status, submitted_at, submitted_by, invoice_count, submitted_total)
			VALUES ($1, $2, $3, $4, 'TRY', '2026-03-01', '2026-03-31', 'SUBMITTED',
			        $5, $6, 1, 100)
			RETURNING id`, f.tenant, batchReference(), provider, f.payer, fixtureNow.Add(-24*time.Hour), f.actor).Scan(&id); err != nil {
			t.Fatalf("seed submitted batch: %v", err)
		}
		return id
	}
	seedItem := func(batch uuid.UUID, due time.Time) {
		t.Helper()
		f.h.AdminExec(`
			INSERT INTO workflow.work_item (tenant_id, queue_id, aggregate_type, aggregate_id,
			                                title, due_at, sla_minutes_snapshot, status)
			VALUES ($1, $2, 'BATCH', $3, 'Batch review', $4, 1440, 'OPEN')`,
			f.tenant, queue, batch, due)
	}
	before := fixtureNow.Add(-6 * time.Hour)
	foreign := fixtureNow.Add(-4 * time.Hour)
	own := fixtureNow.Add(-2 * time.Hour)
	seedItem(uuid.New(), before) // An orphan in the right queue is not provider-owned.
	seedItem(seedBatch(f.rival), foreign)
	seedItem(seedBatch(f.provider), own)

	provider, err := f.reports.Dashboard(ctx, f.providerRC(f.provider))
	if err != nil {
		t.Fatalf("provider dashboard: %v", err)
	}
	if provider.Batches.BatchCount != 1 || provider.Batches.OldestSLADueAt == nil || !provider.Batches.OldestSLADueAt.Equal(own) {
		t.Fatalf("provider batch count/oldest = %d/%v, want 1/%v", provider.Batches.BatchCount, provider.Batches.OldestSLADueAt, own)
	}
	if provider.Reimbursements.ReimbursementCount != 0 || provider.Reimbursements.RequestedTotal != "0" || provider.Reimbursements.OldestSubmittedAt != nil {
		t.Fatalf("provider reimbursement projection = %+v", provider.Reimbursements)
	}
	if provider.WorkItemsPastSLA.ItemCount != 0 || provider.WorkItemsPastSLA.OldestDueAt != nil {
		t.Fatalf("provider overall SLA projection = %+v", provider.WorkItemsPastSLA)
	}

	tenant, err := f.reports.Dashboard(ctx, f.readerRC())
	if err != nil {
		t.Fatalf("tenant dashboard: %v", err)
	}
	if tenant.Batches.OldestSLADueAt == nil || !tenant.Batches.OldestSLADueAt.Equal(before) {
		t.Fatalf("tenant batch SLA oldest = %v, want existing queue earliest %v", tenant.Batches.OldestSLADueAt, before)
	}
	if tenant.WorkItemsPastSLA.ItemCount != 3 {
		t.Fatalf("tenant overall SLA count = %d, want three", tenant.WorkItemsPastSLA.ItemCount)
	}

	empty := f.providerRC(uuid.New())
	provider, err = f.reports.Dashboard(ctx, empty)
	if err != nil {
		t.Fatalf("empty provider dashboard: %v", err)
	}
	if provider.Batches.BatchCount != 0 || provider.Batches.OldestSLADueAt != nil {
		t.Fatalf("no authorized batch still has count/oldest = %d/%v", provider.Batches.BatchCount, provider.Batches.OldestSLADueAt)
	}
}

func organizationGrant(id uuid.UUID) identity.Scope {
	return identity.Scope{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: id, Valid: true}}
}
