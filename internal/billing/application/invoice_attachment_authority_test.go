package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

func TestInvoiceAttachmentTargetAuthorityUsesManageProvenanceAndLifecycle(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rc := f.providerRC()
	draft := f.createInvoice(t, rc, "ATTACH-TARGET", "10")
	check := func(caller identity.RequestContext, invoiceID uuid.UUID, lock bool) error {
		t.Helper()
		return db.WithTenantTx(ctx, f.h.App,
			db.TenantContext{TenantID: caller.TenantID, ActorID: caller.Principal.ActorID},
			func(ctx context.Context, tx pgx.Tx) error {
				if lock {
					return f.invoices.LockInvoiceAttachment(ctx, tx, caller, invoiceID)
				}
				return f.invoices.AuthorizeInvoiceAttachmentManage(ctx, tx, caller, invoiceID)
			})
	}
	if err := check(rc, draft.Invoice.ID, true); err != nil {
		t.Fatalf("draft attachment lock: %v", err)
	}
	if err := check(rc, draft.Invoice.ID, false); err != nil {
		t.Fatalf("draft stored target: %v", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*identity.RequestContext)
	}{
		{"missing manage", func(r *identity.RequestContext) { delete(r.Permissions, application.PermissionManage) }},
		{"flat manage", func(r *identity.RequestContext) { delete(r.PermissionScopes, application.PermissionManage) }},
		{"wrong organization", func(r *identity.RequestContext) {
			r.PermissionScopes[application.PermissionManage] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}
		}},
		{"malformed tenant", func(r *identity.RequestContext) {
			r.PermissionScopes[application.PermissionManage] = []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}
		}},
		{"zero organization", func(r *identity.RequestContext) {
			r.PermissionScopes[application.PermissionManage] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{Valid: true}}}
		}},
		{"invalid organization", func(r *identity.RequestContext) {
			r.PermissionScopes[application.PermissionManage] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider}}}
		}},
		{"unrelated tenant read", func(r *identity.RequestContext) {
			r.PermissionScopes[application.PermissionRead] = []identity.Scope{{Type: "TENANT"}}
			r.PermissionScopes[application.PermissionManage] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}
		}},
		{"unsupported app", func(r *identity.RequestContext) { r.App = identity.AppAny }},
		{"missing app", func(r *identity.RequestContext) { r.App = "" }},
		{"member app", func(r *identity.RequestContext) { r.App = identity.AppMember }},
		{"no actor", func(r *identity.RequestContext) { r.Principal.ActorID = uuid.Nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caller := f.providerRC()
			tc.edit(&caller)
			for _, lock := range []bool{true, false} {
				if err := check(caller, draft.Invoice.ID, lock); !errors.Is(err, application.ErrInvoiceNotFound) {
					t.Fatalf("lock=%t err=%v, want hidden target", lock, err)
				}
			}
		})
	}
	finance := f.financialRC()
	if err := check(finance, draft.Invoice.ID, true); err != nil {
		t.Fatalf("tenant finance draft attachment: %v", err)
	}
	alternatives := f.providerRC()
	alternatives.PermissionScopes[application.PermissionManage] = []identity.Scope{
		{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}},
		{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}},
	}
	if err := check(alternatives, draft.Invoice.ID, true); err != nil {
		t.Fatalf("valid second organization alternative: %v", err)
	}
	returned := f.returnedInvoice(t, rc, "ATTACH-RETURNED", "ATTACH-CLAIM", "10")
	if err := check(rc, returned.Invoice.ID, true); !errors.Is(err, application.ErrInvoiceFrozen) {
		t.Fatalf("returned mutation = %v, want frozen", err)
	}
	if err := check(rc, returned.Invoice.ID, false); err != nil {
		t.Fatalf("returned historical target authority: %v", err)
	}
}

func TestInvoiceAttachmentCommandsFailClosedWithoutTargetPort(t *testing.T) {
	f := newFixture(t)
	rc := f.providerRC()
	view := f.createInvoice(t, rc, "ATTACH-NO-PORT", "10")
	documents, err := documentapp.New(documentapp.Deps{
		Pool: f.h.App, Repo: documentpg.New(), Store: objectstore.NewMemory(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = documents.LinkDocument(context.Background(), rc, f.document, documentapp.NewLinkInput{
		AggregateType: "INVOICE", AggregateID: view.Invoice.ID,
		DocumentTypeCode: "SUPPORTING_DOCUMENT",
	})
	if !errors.Is(err, documentapp.ErrInvoiceAuthorityUnavailable) {
		t.Fatalf("unwired invoice link = %v, want configuration failure", err)
	}
	var linkID uuid.UUID
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT id FROM document.link WHERE tenant_id=$1
		AND object_id=$2 AND aggregate_type='INVOICE' AND aggregate_id=$3 LIMIT 1`,
		f.tenant, f.document, view.Invoice.ID).Scan(&linkID); err != nil {
		t.Fatal(err)
	}
	if err := documents.UnlinkDocument(context.Background(), rc, f.document, linkID); !errors.Is(err, documentapp.ErrInvoiceAuthorityUnavailable) {
		t.Fatalf("unwired invoice unlink = %v, want configuration failure", err)
	}
	if err := documents.StoredInvoiceAttachment(context.Background(), rc, view.Invoice.ID); !errors.Is(err, documentapp.ErrInvoiceAuthorityUnavailable) {
		t.Fatalf("unwired stored target = %v, want configuration failure", err)
	}
}
