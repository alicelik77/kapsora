package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

func TestInvoiceDisclosureScanHistoryNeedsEveryPersistedInvoiceRead(t *testing.T) {
	f := newFixture(t)
	rc := f.providerRC()
	f.createInvoice(t, rc, "DISCLOSE-SCAN", "10")
	rc.Permissions[documentapp.PermissionRead] = struct{}{}
	rc.PermissionScopes[documentapp.PermissionRead] = []identity.Scope{{
		Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true},
	}}
	documents, err := documentapp.New(documentapp.Deps{
		Pool: f.h.App, Repo: documentpg.New(), Store: objectstore.NewMemory(),
		InvoiceAuthority: f.invoices,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := documents.ScanHistory(context.Background(), rc, f.document); err != nil {
		t.Fatalf("authorized scan history: %v", err)
	}
	delete(rc.Permissions, application.PermissionRead)
	if _, err := documents.ScanHistory(context.Background(), rc, f.document); !errors.Is(err, documentapp.ErrObjectNotFound) {
		t.Fatalf("invoice.read revoked scan history = %v, want hidden", err)
	}
	withoutPort, err := documentapp.New(documentapp.Deps{
		Pool: f.h.App, Repo: documentpg.New(), Store: objectstore.NewMemory(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rc.Permissions[application.PermissionRead] = struct{}{}
	if _, err := withoutPort.ScanHistory(context.Background(), rc, f.document); !errors.Is(err, documentapp.ErrInvoiceAuthorityUnavailable) {
		t.Fatalf("unwired invoice scan = %v, want configuration failure", err)
	}
}

func TestInvoiceDisclosureRetainsGenericLinkAndHeaderAfterRemoval(t *testing.T) {
	f := newFixture(t)
	rc := f.providerRC()
	view := f.createInvoice(t, rc, "DISCLOSE-RETAIN", "10")
	// Simulate a preexisting link with a missing retained row. The billing
	// link's ON CONFLICT path must still capture the exact pair.
	f.h.AdminExec(`DELETE FROM document.invoice_protection WHERE tenant_id=$1
		AND object_id=$2 AND invoice_id=$3`, f.tenant, f.document, view.Invoice.ID)
	if err := f.h.AppTx(f.tenant, func(ctx context.Context, tx pgx.Tx) error {
		return billingpg.New().LinkDocument(ctx, tx, f.tenant, view.Invoice.ID, f.document, &f.actor)
	}); err != nil {
		t.Fatalf("billing link conflict retention: %v", err)
	}
	documents, err := documentapp.New(documentapp.Deps{
		Pool: f.h.App, Repo: documentpg.New(), Store: objectstore.NewMemory(),
		InvoiceAuthority: f.invoices,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	link, err := documents.LinkDocument(ctx, rc, f.document, documentapp.NewLinkInput{
		AggregateType: "INVOICE", AggregateID: view.Invoice.ID,
		DocumentTypeCode: "SUPPORTING_DOCUMENT",
	})
	if err != nil {
		t.Fatalf("generic invoice link: %v", err)
	}
	if err := documents.UnlinkDocument(ctx, rc, f.document, link.ID); err != nil {
		t.Fatalf("generic invoice unlink: %v", err)
	}
	var original uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT id FROM document.link WHERE tenant_id=$1
		AND object_id=$2 AND aggregate_type='INVOICE' AND aggregate_id=$3
		AND document_type_code='INVOICE'`, f.tenant, f.document, view.Invoice.ID).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if err := documents.UnlinkDocument(ctx, rc, f.document, original); err != nil {
		t.Fatalf("billing image link unlink: %v", err)
	}
	delete(rc.Permissions, documentapp.PermissionLink)
	if _, err := f.invoices.PatchInvoiceDraft(ctx, rc, view.Invoice.ID,
		application.PatchInvoiceInput{ClearDocument: true}, view.Invoice.RowVersion); err != nil {
		t.Fatalf("clear without old document source authority: %v", err)
	}
	var retained, active, headers int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.invoice_protection
		WHERE tenant_id=$1 AND object_id=$2 AND invoice_id=$3`,
		f.tenant, f.document, view.Invoice.ID).Scan(&retained); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.link WHERE tenant_id=$1
		AND object_id=$2 AND aggregate_type='INVOICE' AND aggregate_id=$3`,
		f.tenant, f.document, view.Invoice.ID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM billing.invoice WHERE tenant_id=$1
		AND id=$2 AND document_id=$3`, f.tenant, view.Invoice.ID, f.document).Scan(&headers); err != nil {
		t.Fatal(err)
	}
	if retained != 1 || active != 0 || headers != 0 {
		t.Fatalf("retained=%d active supporting links=%d current headers=%d", retained, active, headers)
	}
	// A refused target mutation never records a guessed relationship.
	rc.Permissions[documentapp.PermissionLink] = struct{}{}
	_, err = documents.LinkDocument(ctx, rc, f.document, documentapp.NewLinkInput{
		AggregateType: "INVOICE", AggregateID: uuid.New(), DocumentTypeCode: "OTHER_DOCUMENT",
	})
	if !errors.Is(err, documentapp.ErrObjectNotFound) {
		t.Fatalf("unknown invoice target = %v, want hidden", err)
	}
	var count int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.invoice_protection
		WHERE tenant_id=$1 AND object_id=$2`, f.tenant, f.document).Scan(&count); err != nil || count != 1 {
		t.Fatalf("refused mutation changed protection count=%d err=%v", count, err)
	}
}
