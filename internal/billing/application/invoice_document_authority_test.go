package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/billing/settings"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func (f *fixture) invoiceAuthorityDocument(t *testing.T, owner *uuid.UUID) uuid.UUID {
	t.Helper()
	key := "invoice-authority/" + uuid.NewString()
	var id uuid.UUID
	err := f.h.Admin.QueryRow(context.Background(), `
		INSERT INTO document.object (tenant_id, owner_tenant_organization_id, object_key,
			original_filename, content_type, byte_size, sha256, bucket, scan_status, uploaded_at)
		VALUES ($1,$2,$3,'invoice.pdf','application/pdf',1024,
			sha256($3::text::bytea),'secure','CLEAN',clock_timestamp()) RETURNING id`,
		f.tenant, owner, key).Scan(&id)
	if err != nil {
		t.Fatalf("create source document: %v", err)
	}
	return id
}

func invoiceDocumentScope(rc identity.RequestContext, ids ...uuid.UUID) identity.RequestContext {
	rc.App = identity.AppBackoffice
	rc.PermissionScopes[application.PermissionManage] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: ids[0], Valid: true}}}
	rc.PermissionScopes[documentapp.PermissionLink] = nil
	for _, id := range ids {
		rc.PermissionScopes[documentapp.PermissionLink] = append(rc.PermissionScopes[documentapp.PermissionLink],
			identity.Scope{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: id, Valid: true}})
	}
	return rc
}

func TestInvoiceDocumentSourceIngressScopesAndAtomicRefusal(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	foreign := f.invoiceAuthorityDocument(t, &f.other)
	rc := invoiceDocumentScope(f.financialRC(), f.provider)
	create := f.header("SRC-FOREIGN", "10")
	create.DocumentID = &foreign
	if _, err := f.invoices.CreateInvoice(ctx, rc, create); !errors.Is(err, application.ErrDocumentUnusable) {
		t.Fatalf("foreign create = %v, want unusable", err)
	}
	var count int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM billing.invoice WHERE tenant_id=$1 AND invoice_number=$2`,
		f.tenant, create.InvoiceNumber).Scan(&count); err != nil || count != 0 {
		t.Fatalf("refused create rows=%d err=%v", count, err)
	}

	view := f.createInvoice(t, rc, "SRC-RETAIN", "10")
	before := view.Invoice.RowVersion
	delete(rc.Permissions, documentapp.PermissionLink)
	name := "SRC-RETAIN-EDIT"
	if _, err := f.invoices.PatchInvoiceDraft(ctx, rc, view.Invoice.ID,
		application.PatchInvoiceInput{InvoiceNumber: &name}, before); !errors.Is(err, application.ErrDocumentUnusable) {
		t.Fatalf("retained-source patch without link grant = %v, want unusable", err)
	}
	current, err := f.invoices.GetInvoice(ctx, f.financialRC(), view.Invoice.ID)
	if err != nil || current.Invoice.RowVersion != before || current.Invoice.InvoiceNumber != view.Invoice.InvoiceNumber {
		t.Fatalf("refused patch changed header: %+v err=%v", current.Invoice, err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.link WHERE tenant_id=$1 AND aggregate_type='INVOICE' AND aggregate_id=$2`,
		f.tenant, view.Invoice.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("refused patch links=%d err=%v", count, err)
	}

	cleared, err := f.invoices.PatchInvoiceDraft(ctx, rc, view.Invoice.ID,
		application.PatchInvoiceInput{ClearDocument: true}, before)
	if err != nil || cleared.Invoice.DocumentID != nil {
		t.Fatalf("clear without source grant = %+v err=%v", cleared.Invoice.DocumentID, err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.link WHERE tenant_id=$1 AND aggregate_type='INVOICE' AND aggregate_id=$2`,
		f.tenant, view.Invoice.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("clear altered historical links=%d err=%v", count, err)
	}
}

func TestInvoiceDocumentSourceIngressPositiveAlternatives(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	foreign := f.invoiceAuthorityDocument(t, &f.other)
	tenanted := f.invoiceAuthorityDocument(t, nil)

	for _, tc := range []struct {
		name string
		doc  uuid.UUID
		rc   identity.RequestContext
	}{
		{"multiple organization grants", foreign, invoiceDocumentScope(f.financialRC(), f.provider, f.other)},
		{"tenant-wide document grant", foreign, f.financialRC()},
		{"tenant-owned null organization", tenanted, invoiceDocumentScope(f.financialRC(), f.provider)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := f.header("SRC-"+uuid.NewString()[:8], "10")
			in.DocumentID = &tc.doc
			view, err := f.invoices.CreateInvoice(ctx, tc.rc, in)
			if err != nil || view.Invoice.DocumentID == nil || *view.Invoice.DocumentID != tc.doc {
				t.Fatalf("source alternative = %+v err=%v", view.Invoice.DocumentID, err)
			}
		})
	}

	// The logical object belongs to A even though its deduplicated bytes are
	// stored by B. Source scope must never follow duplicate_of_object_id.
	var logical uuid.UUID
	err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO document.object (tenant_id, owner_tenant_organization_id, object_key,
			original_filename, content_type, byte_size, sha256, bucket, scan_status,
			duplicate_of_object_id, uploaded_at)
		SELECT tenant_id,$1,object_key,original_filename,content_type,byte_size,sha256,
			bucket,scan_status,id,clock_timestamp()
		FROM document.object WHERE tenant_id=$2 AND id=$3 RETURNING id`,
		f.provider, f.tenant, foreign).Scan(&logical)
	if err != nil {
		t.Fatalf("logical duplicate: %v", err)
	}
	in := f.header("SRC-DUPLICATE", "10")
	in.DocumentID = &logical
	if _, err := f.invoices.CreateInvoice(ctx, invoiceDocumentScope(f.financialRC(), f.provider), in); err != nil {
		t.Fatalf("logical owner A with canonical bytes B refused: %v", err)
	}
}

func TestInvoiceDocumentSourceIngressDeniedProvenanceAndCleanliness(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owned := f.document
	foreign := f.invoiceAuthorityDocument(t, &f.other)
	base := invoiceDocumentScope(f.financialRC(), f.provider)
	withoutGrant := invoiceDocumentScope(f.financialRC(), f.provider)
	delete(withoutGrant.Permissions, documentapp.PermissionLink)
	malformed := invoiceDocumentScope(f.financialRC(), f.provider)
	malformed.PermissionScopes[documentapp.PermissionLink] = []identity.Scope{{Type: "ORGANIZATION"}}
	unrelatedWide := invoiceDocumentScope(f.financialRC(), f.provider)
	unrelatedWide.Permissions[documentapp.PermissionRead] = struct{}{}
	unrelatedWide.PermissionScopes[documentapp.PermissionRead] = []identity.Scope{{Type: "TENANT"}}

	for _, tc := range []struct {
		name string
		rc   identity.RequestContext
		doc  uuid.UUID
	}{
		{"absent document.link", withoutGrant, owned},
		{"malformed document.link provenance", malformed, owned},
		{"unrelated wide read grant", unrelatedWide, foreign},
		{"missing logical object", base, uuid.New()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := f.header("DENY-"+uuid.NewString()[:8], "10")
			in.DocumentID = &tc.doc
			if _, err := f.invoices.CreateInvoice(ctx, tc.rc, in); !errors.Is(err, application.ErrDocumentUnusable) {
				t.Fatalf("denied source = %v", err)
			}
		})
	}

	for _, state := range []string{"PENDING", "INFECTED", "PURGED"} {
		t.Run(state, func(t *testing.T) {
			id := f.invoiceAuthorityDocument(t, &f.provider)
			var err error
			switch state {
			case "PENDING":
				_, err = f.h.Admin.Exec(ctx, `UPDATE document.object SET scan_status='PENDING',
					bucket='quarantine', byte_size=NULL, sha256=NULL WHERE tenant_id=$1 AND id=$2`, f.tenant, id)
			case "INFECTED":
				_, err = f.h.Admin.Exec(ctx, `UPDATE document.object SET scan_status='INFECTED',
					bucket='quarantine' WHERE tenant_id=$1 AND id=$2`, f.tenant, id)
			case "PURGED":
				_, err = f.h.Admin.Exec(ctx, `UPDATE document.object SET purged_at=clock_timestamp()
					WHERE tenant_id=$1 AND id=$2`, f.tenant, id)
			}
			if err != nil {
				t.Fatalf("prepare scan state: %v", err)
			}
			in := f.header("SCAN-"+state, "10")
			in.DocumentID = &id
			if _, err := f.invoices.CreateInvoice(ctx, base, in); !errors.Is(err, application.ErrDocumentUnusable) {
				t.Fatalf("%s source = %v, want unusable", state, err)
			}
		})
	}
}

func TestInvoiceDocumentSourceIngressMissingPortAndSubmitPolicy(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	unwired, err := application.New(application.Deps{Pool: f.h.App, Repo: billingpg.New()})
	if err != nil {
		t.Fatalf("new unwired service: %v", err)
	}
	rc := f.financialRC()
	in := f.header("SRC-NOPORT", "10")
	if _, err := unwired.CreateInvoice(ctx, rc, in); !errors.Is(err, application.ErrDocumentAuthorityUnavailable) {
		t.Fatalf("document create with nil port = %v", err)
	}
	in.DocumentID = nil
	if _, err := unwired.CreateInvoice(ctx, rc, in); err != nil {
		t.Fatalf("no-document create needs no source port: %v", err)
	}

	delete(rc.Permissions, documentapp.PermissionLink)
	delete(rc.PermissionScopes, documentapp.PermissionLink)
	claim := f.approvedClaim(t, "CLM-SOURCE-NOIMAGE-001", "10")
	in = f.header("SRC-NOIMAGE", "10")
	in.DocumentID = nil
	view, err := f.invoices.CreateInvoice(ctx, rc, in)
	if err != nil {
		t.Fatalf("no-document create without document.link: %v", err)
	}
	view = f.allocate(t, rc, view, claim, "10")
	if _, err := f.invoices.SubmitInvoice(ctx, rc, view.Invoice.ID, view.Invoice.RowVersion); !errors.Is(err, application.ErrImageRequired) {
		t.Fatalf("requires-image submit = %v", err)
	}
	f.setSetting(settings.KeyInvoiceRequiresImage, `false`)
	if _, err := f.invoices.SubmitInvoice(ctx, rc, view.Invoice.ID, view.Invoice.RowVersion); err != nil {
		t.Fatalf("policy-off submit without document.link: %v", err)
	}
}
