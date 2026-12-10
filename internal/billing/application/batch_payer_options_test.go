package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

func TestBatchPayerOptionsAndCreateCompatibility(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rc := f.providerBatchRC()
	manual := f.h.CreateTenantOrganization(f.tenant, "Manual payer", "PARTNER")
	invoiceOnly := f.h.CreateTenantOrganization(f.tenant, "Invoice payer", "PAYER")
	otherProviderPayer := f.h.CreateTenantOrganization(f.tenant, "Other provider payer", "PAYER")
	foreignTenant := f.h.CreateTenant("FOREIGN" + uuid.NewString()[:6])
	foreignPayer := f.h.CreateTenantOrganization(foreignTenant, "Foreign payer", "PAYER")

	// A claim exposes its program payer, including a historical relationship.
	f.claimFor(t, f.provider, "PAYER-OPTIONS-OWN", "APPROVED", "100", nil)
	f.claimFor(t, f.other, "PAYER-OPTIONS-OTHER", "APPROVED", "100", nil)
	var programPayer uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT payer_tenant_organization_id FROM benefit.program WHERE tenant_id=$1 AND id=$2`, f.tenant, f.program).Scan(&programPayer); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`UPDATE directory.tenant_organization SET status='TERMINATED' WHERE tenant_id=$1 AND id=$2`, f.tenant, programPayer)

	// A historical SPONSOR is a legitimate contract payer. Duplicate it through an
	// invoice to establish that the union returns each relationship only once.
	var profile uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO provider.provider_profile (tenant_id, tenant_organization_id, provider_type, status)
		VALUES ($1,$2,'HOSPITAL','ACTIVE') RETURNING id`, f.tenant, f.provider).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`INSERT INTO contract.contract (tenant_id, code, name, payer_organization_id, provider_profile_id, domain_code)
		VALUES ($1,'SPONSOR_PAYER','Sponsor payer',$2,$3,'GENERIC')`, f.tenant, f.sponsor, profile)
	invoice := f.header("PAYER-OPTION-INVOICE", "100")
	invoice.PayerOrganizationID = &f.sponsor
	if _, err := f.invoices.CreateInvoice(ctx, rc, invoice); err != nil {
		t.Fatal(err)
	}
	invoice = f.header("PAYER-OPTION-INVOICE-2", "100")
	invoice.PayerOrganizationID = &invoiceOnly
	if _, err := f.invoices.CreateInvoice(ctx, rc, invoice); err != nil {
		t.Fatal(err)
	}
	// Another provider's contract must not make its payer visible here.
	var otherProfile uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO provider.provider_profile (tenant_id, tenant_organization_id, provider_type)
		VALUES ($1,$2,'HOSPITAL') RETURNING id`, f.tenant, f.other).Scan(&otherProfile); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`INSERT INTO contract.contract (tenant_id, code, name, payer_organization_id, provider_profile_id, domain_code)
		VALUES ($1,'OTHER_PROVIDER_PAYER','Other provider payer',$2,$3,'GENERIC')`, f.tenant, otherProviderPayer, otherProfile)

	var ids []uuid.UUID
	cursor := ""
	for {
		page, err := f.invoices.ListBatchPayerOptions(ctx, rc, f.provider, cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, option := range page.Items {
			ids = append(ids, option.ID)
			if option.DisplayName == "" {
				t.Fatal("empty display name")
			}
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if len(ids) != 3 || !containsID(ids, f.sponsor) || !containsID(ids, programPayer) || !containsID(ids, invoiceOnly) || containsID(ids, otherProviderPayer) || containsID(ids, manual) {
		t.Fatalf("provider options = %v", ids)
	}
	if _, err := f.invoices.ListBatchPayerOptions(ctx, rc, f.other, "", 1); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("other provider lookup = %v", err)
	}
	noProvenance := rc
	noProvenance.PermissionScopes = nil
	if _, err := f.invoices.ListBatchPayerOptions(ctx, noProvenance, f.provider, "", 1); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("missing grant provenance lookup = %v", err)
	}
	if _, err := f.invoices.CreateBatch(ctx, noProvenance, application.CreateBatchInput{
		ProviderOrganizationID: f.provider, PeriodFrom: batchFrom, PeriodTo: batchTo,
	}); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("missing grant provenance create = %v", err)
	}
	if err := f.invoices.CheckCreateBatchStoredResultAccess(noProvenance, f.provider); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("missing grant provenance replay = %v", err)
	}
	if _, err := f.invoices.ListBatchPayerOptions(ctx, rc, f.provider, cursor+"x", 1); !errors.Is(err, httpx.ErrInvalidCursor) {
		t.Fatalf("forged cursor = %v", err)
	}
	wideRC := rc
	wideRC.PermissionScopes = map[string][]identity.Scope{
		application.PermissionBatchCreate: {
			{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: f.provider, Valid: true}},
			{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: f.other, Valid: true}},
		},
	}
	if _, err := f.invoices.ListBatchPayerOptions(ctx, wideRC, f.other, cursor, 1); !errors.Is(err, httpx.ErrInvalidCursor) {
		t.Fatalf("cursor reused for another provider = %v", err)
	}
	if _, err := f.invoices.ListBatchPayerOptions(ctx, rc, f.provider, cursor, 2); !errors.Is(err, httpx.ErrInvalidCursor) {
		t.Fatalf("cursor reused with another page size = %v", err)
	}

	create := func(payer *uuid.UUID) (application.BatchView, error) {
		return f.invoices.CreateBatch(ctx, rc, application.CreateBatchInput{
			ProviderOrganizationID: f.provider, PayerOrganizationID: payer,
			PeriodFrom: batchFrom, PeriodTo: batchTo,
		})
	}
	for _, payer := range []*uuid.UUID{nil, &manual, &f.sponsor, &programPayer} {
		view, err := create(payer)
		if err != nil {
			t.Fatalf("valid payer %v: %v", payer, err)
		}
		if payer != nil && (view.Batch.PayerName == nil || *view.Batch.PayerName == "") {
			t.Fatalf("named payer missing display name: %+v", view.Batch)
		}
		if payer == nil && view.Batch.PayerName != nil {
			t.Fatalf("unnamed batch has payer name: %+v", view.Batch)
		}
		stored, err := f.invoices.GetBatch(ctx, rc, view.Batch.ID)
		if err != nil || (payer != nil && (stored.Batch.PayerName == nil || *stored.Batch.PayerName != *view.Batch.PayerName)) {
			t.Fatalf("detail payer name differs from create: %+v %v", stored.Batch, err)
		}
	}
	listed, err := f.invoices.ListBatches(ctx, rc, application.BatchFilter{Limit: 20})
	if err != nil || len(listed.Items) != 4 {
		t.Fatalf("batch list = %+v %v", listed, err)
	}
	for _, item := range listed.Items {
		if item.PayerOrganizationID != nil && (item.PayerName == nil || *item.PayerName == "") {
			t.Fatalf("list lost named payer: %+v", item)
		}
	}
	if _, err := f.invoices.CreateBatch(ctx, rc, application.CreateBatchInput{
		ProviderOrganizationID: f.other, PeriodFrom: batchFrom, PeriodTo: batchTo,
	}); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("other provider create = %v", err)
	}
	var before, after int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM billing.batch WHERE tenant_id=$1`, f.tenant).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for _, payer := range []uuid.UUID{uuid.New(), foreignPayer} {
		_, err := create(&payer)
		var invalid *domain.ValidationError
		if !errors.As(err, &invalid) || len(invalid.Fields) != 1 || invalid.Fields[0].Field != "payerOrganizationId" {
			t.Fatalf("invalid payer response = %v", err)
		}
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM billing.batch WHERE tenant_id=$1`, f.tenant).Scan(&after); err != nil || after != before {
		t.Fatalf("invalid create changed rows %d -> %d: %v", before, after, err)
	}
}

func containsID(ids []uuid.UUID, want uuid.UUID) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}
