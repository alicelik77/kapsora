package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestInvoicePayerContinuityWithBatchMembership(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rc := f.providerBatchRC()
	var programPayer uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT payer_tenant_organization_id FROM benefit.program WHERE tenant_id=$1 AND id=$2`, f.tenant, f.program).Scan(&programPayer); err != nil {
		t.Fatal(err)
	}
	claim := f.approvedClaim(t, "INVOICE-PAYER-CLAIM", "100")
	page, err := f.invoices.ListInvoicePayerOptions(ctx, rc, f.provider, "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != programPayer {
		t.Fatalf("claim-linked invoice payer options = %+v %v", page, err)
	}
	manual := f.h.CreateTenantOrganization(f.tenant, "Unlinked payer", "PARTNER")
	foreignTenant := f.h.CreateTenant("INVPAYER" + uuid.NewString()[:6])
	foreign := f.h.CreateTenantOrganization(foreignTenant, "Foreign payer", "PAYER")
	beforeInvalid := f.invoiceCount(t)
	for _, payer := range []uuid.UUID{uuid.New(), foreign} {
		invalidHeader := f.header("INVALIDPAYER", "10")
		invalidHeader.PayerOrganizationID = &payer
		_, err := f.invoices.CreateInvoice(ctx, rc, invalidHeader)
		var validation *domain.ValidationError
		if !errors.As(err, &validation) || len(validation.Fields) != 1 || validation.Fields[0].Field != "payerOrganizationId" {
			t.Fatalf("invalid invoice payer = %v", err)
		}
	}
	if f.invoiceCount(t) != beforeInvalid {
		t.Fatal("invalid payer invoice create wrote a row")
	}
	draftHeader := f.header("INVPAYERDRAFT", "100")
	draftHeader.PayerOrganizationID = &f.sponsor
	draft, err := f.invoices.CreateInvoice(ctx, rc, draftHeader)
	if err != nil || draft.Invoice.PayerName == nil || *draft.Invoice.PayerName != "Sponsor" {
		t.Fatalf("SPONSOR create = %+v %v", draft.Invoice, err)
	}
	newName, err := f.invoices.PatchInvoiceDraft(ctx, rc, draft.Invoice.ID,
		application.PatchInvoiceInput{PayerOrganizationID: &manual}, draft.Invoice.RowVersion)
	if err != nil || newName.Invoice.PayerOrganizationID == nil || *newName.Invoice.PayerOrganizationID != manual ||
		newName.Invoice.PayerName == nil || *newName.Invoice.PayerName != "Unlinked payer" {
		t.Fatalf("manual same-tenant draft patch = %+v %v", newName.Invoice, err)
	}
	for _, payer := range []uuid.UUID{uuid.New(), foreign} {
		_, err := f.invoices.PatchInvoiceDraft(ctx, rc, draft.Invoice.ID,
			application.PatchInvoiceInput{PayerOrganizationID: &payer}, newName.Invoice.RowVersion)
		var validation *domain.ValidationError
		if !errors.As(err, &validation) || len(validation.Fields) != 1 || validation.Fields[0].Field != "payerOrganizationId" {
			t.Fatalf("invalid draft payer patch = %v", err)
		}
	}
	if _, err := f.invoices.PatchInvoiceDraft(ctx, rc, draft.Invoice.ID,
		application.PatchInvoiceInput{ClearPayerOrganization: true}, draft.Invoice.RowVersion); !errors.Is(err, application.ErrVersionMismatch) {
		t.Fatalf("stale named-to-null patch = %v", err)
	}
	cleared, err := f.invoices.PatchInvoiceDraft(ctx, rc, draft.Invoice.ID,
		application.PatchInvoiceInput{ClearPayerOrganization: true}, newName.Invoice.RowVersion)
	if err != nil || cleared.Invoice.PayerOrganizationID != nil || cleared.Invoice.PayerName != nil {
		t.Fatalf("named-to-null draft patch = %+v %v", cleared.Invoice, err)
	}

	header := f.header("INVPAYERNAMED", "100")
	header.PayerOrganizationID = &programPayer
	named, err := f.invoices.CreateInvoice(ctx, rc, header)
	if err != nil || named.Invoice.PayerName == nil || *named.Invoice.PayerName != "Payer" {
		t.Fatalf("named invoice create = %+v %v", named.Invoice, err)
	}
	named = f.allocate(t, rc, named, claim, "100")
	submitted, err := f.invoices.SubmitInvoice(ctx, rc, named.Invoice.ID, named.Invoice.RowVersion)
	if err != nil {
		t.Fatalf("submit claim-backed named invoice: %v", err)
	}
	matching, err := f.invoices.CreateBatch(ctx, rc, application.CreateBatchInput{
		ProviderOrganizationID: f.provider, PayerOrganizationID: &programPayer,
		PeriodFrom: batchFrom, PeriodTo: batchTo,
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := f.invoices.PutBatchInvoices(ctx, rc, matching.Batch.ID,
		[]uuid.UUID{submitted.Invoice.ID}, matching.Batch.RowVersion)
	if err != nil || len(joined.Invoices) != 1 {
		t.Fatalf("matching named invoice/batch membership = %+v %v", joined.Invoices, err)
	}
	nullBatch := f.draftBatch(t)
	_, err = f.invoices.PutBatchInvoices(ctx, rc, nullBatch.Batch.ID,
		[]uuid.UUID{submitted.Invoice.ID}, nullBatch.Batch.RowVersion)
	var mixed *application.MixedBatchError
	if !errors.As(err, &mixed) || mixed.Field != "payerOrganizationId" {
		t.Fatalf("named invoice accepted in null-payer batch: %v", err)
	}

	// TENANT invoice.manage remains authoritative despite an unrelated B read
	// scope. The provider-scoped batch grant stays independent.
	wide := f.financialRC()
	wide.Scopes = []identity.Scope{{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: f.other, Valid: true}}}
	if _, err := f.invoices.ListInvoicePayerOptions(ctx, wide, f.provider, "", 10); err != nil {
		t.Fatalf("tenant manage plus B read options: %v", err)
	}
	if _, err := f.invoices.CreateInvoice(ctx, wide, f.header("TENANTMANAGE", "10")); err != nil {
		t.Fatalf("tenant manage plus B read create: %v", err)
	}
	if err := f.invoices.CheckCreateInvoiceStoredResultAccess(wide, f.provider); err != nil {
		t.Fatalf("tenant manage plus B read replay: %v", err)
	}
	noGrant := rc
	noGrant.PermissionScopes = nil
	if _, err := f.invoices.ListInvoicePayerOptions(ctx, noGrant, f.provider, "", 10); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("missing manage provenance options = %v", err)
	}
	if _, err := f.invoices.CreateInvoice(ctx, noGrant, f.header("NOGRANT", "10")); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("missing manage provenance create = %v", err)
	}
	if err := f.invoices.CheckPatchInvoiceStoredResultAccess(ctx, noGrant, draft.Invoice.ID); !errors.Is(err, application.ErrInvoiceNotFound) {
		t.Fatalf("missing manage provenance patch replay = %v", err)
	}
	if stored, err := f.invoices.GetInvoice(ctx, rc, cleared.Invoice.ID); err != nil || stored.Invoice.PayerName != nil {
		t.Fatalf("cleared detail payer name = %+v %v", stored.Invoice, err)
	}
	listed, err := f.invoices.ListInvoices(ctx, rc, application.InvoiceFilter{Limit: 20})
	if err != nil || len(listed.Items) < 2 {
		t.Fatalf("invoice list = %+v %v", listed, err)
	}
	found := false
	for _, item := range listed.Items {
		if item.ID == named.Invoice.ID {
			found = item.PayerName != nil && *item.PayerName == "Payer"
		}
	}
	if !found {
		t.Fatal("named invoice list lost stored payer name")
	}
	if submitted.Invoice.Status != domain.StatusSubmitted {
		t.Fatalf("named invoice status = %s", submitted.Invoice.Status)
	}
}
