package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestInvoiceReadAndCancelUseTheirOwnGrantScopes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.h.AdminExec(`UPDATE directory.organization org
		SET tax_number_cipher=decode('00','hex'), tax_number_hash=sha256('other-provider'::bytea)
		FROM directory.tenant_organization rel
		WHERE rel.tenant_id=$1 AND rel.id=$2 AND rel.organization_id=org.id`, f.tenant, f.other)
	a := f.createInvoice(t, f.providerRC(), "SCOPE-A", "10")
	bHeader := f.header("SCOPE-B", "10")
	bHeader.ProviderOrganizationID = f.other
	b, err := f.invoices.CreateInvoice(ctx, f.financialRC(), bHeader)
	if err != nil {
		t.Fatal(err)
	}

	// The legacy flattened view includes both organizations. Each operation must
	// instead use the provider on its own grant, including the result projection.
	mixed := f.providerRC()
	mixed.Scopes = append(mixed.Scopes, identity.Scope{Type: application.ScopeOrganization,
		ID: uuid.NullUUID{UUID: f.other, Valid: true}})
	if _, err := f.invoices.GetInvoice(ctx, mixed, b.Invoice.ID); !errors.Is(err, application.ErrInvoiceNotFound) {
		t.Fatalf("A read plus unrelated B scope saw B invoice: %v", err)
	}
	if _, err := f.invoices.CancelInvoice(ctx, mixed, b.Invoice.ID, b.Invoice.RowVersion); !errors.Is(err, application.ErrInvoiceNotFound) {
		t.Fatalf("A manage plus unrelated B scope cancelled B invoice: %v", err)
	}
	if got := f.invoiceStatus(t, b.Invoice.ID); got != "DRAFT" {
		t.Fatalf("denied B cancel changed status to %s", got)
	}

	// B manage grants a B command without granting an independent B read.
	mixed.PermissionScopes = map[string][]identity.Scope{
		application.PermissionRead: {{Type: application.ScopeOrganization,
			ID: uuid.NullUUID{UUID: f.provider, Valid: true}}},
		application.PermissionManage: {{Type: application.ScopeOrganization,
			ID: uuid.NullUUID{UUID: f.other, Valid: true}}},
	}
	page, err := f.invoices.ListInvoices(ctx, mixed, application.InvoiceFilter{Limit: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != a.Invoice.ID {
		t.Fatalf("A read plus B manage widened invoice list: %+v %v", page, err)
	}
	if _, err := f.invoices.GetInvoice(ctx, mixed, b.Invoice.ID); !errors.Is(err, application.ErrInvoiceNotFound) {
		t.Fatalf("B manage widened B invoice read: %v", err)
	}
	if _, err := f.invoices.CancelInvoice(ctx, mixed, b.Invoice.ID, b.Invoice.RowVersion); err != nil {
		t.Fatalf("B manage with unrelated A read could not cancel B invoice: %v", err)
	}
}
