package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
)

// A returned invoice remains bound to its original provider even when a caller can
// manage invoices for more than one provider in the tenant.
func TestCorrectionCannotCrossProviderBoundary(t *testing.T) {
	f := newFixture(t)
	f.h.AdminExec(`
		UPDATE directory.organization o
		   SET tax_number_cipher = decode('00', 'hex'),
		       tax_number_hash = sha256('9876543210'::bytea)
		  FROM directory.tenant_organization p
		 WHERE p.tenant_id = $1 AND p.id = $2 AND o.id = p.organization_id`,
		f.tenant, f.other)

	parent := f.returnedInvoice(t, f.financialRC(), "CORRISO1", "CLM-CORR-ISO1", "100")
	before := f.invoiceCount(t)
	in := f.header("CORRISO2", "100")
	in.ProviderOrganizationID = f.other
	in.SupersedesInvoiceID = &parent.Invoice.ID

	// The scoped provider cannot even resolve another provider's parent.
	scoped := f.providerRC()
	scoped.Scopes[0].ID.UUID = f.other
	scoped.PermissionScopes[application.PermissionManage][0].ID.UUID = f.other
	_, err := f.invoices.CreateInvoice(context.Background(), scoped, in)
	if !errors.Is(err, application.ErrInvoiceNotFound) {
		t.Fatalf("scoped correction of another provider = %v, want invoice not found", err)
	}

	// Tenant-wide finance may read both providers but still cannot link their invoices.
	_, err = f.invoices.CreateInvoice(context.Background(), f.financialRC(), in)
	var validation *domain.ValidationError
	if !errors.As(err, &validation) || len(validation.Fields) != 1 ||
		validation.Fields[0].Field != "supersedes_invoice_id" {
		t.Fatalf("cross-provider correction = %v, want supersedes_invoice_id reference error", err)
	}
	if got := f.invoiceCount(t); got != before {
		t.Fatalf("refused corrections changed invoice count from %d to %d", before, got)
	}
	if got := f.invoiceStatus(t, parent.Invoice.ID); got != domain.StatusReturned {
		t.Fatalf("refused correction changed parent to %s, want RETURNED", got)
	}
}
