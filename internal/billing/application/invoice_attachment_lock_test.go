package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/billing/application"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

// Both services use the same billing.invoice FOR UPDATE row. These cases queue
// the competing commands behind a held row and observe PostgreSQL lock waits,
// then release them in opposite orders.
func TestInvoiceAttachmentCommandsSerializeWithSubmit(t *testing.T) {
	for _, tc := range []struct {
		name, operation string
		submitFirst     bool
	}{
		{"submit wins link", "link", true},
		{"submit wins unlink", "unlink", true},
		{"link wins submit", "link", false},
		{"unlink wins submit", "unlink", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			rc := f.providerRC()
			claim := f.approvedClaim(t, "ATTACH-RACE-CLAIM", "10")
			view := f.createInvoice(t, rc, "ATTACH-RACE", "10")
			view = f.allocate(t, rc, view, claim, "10")
			documents, err := documentapp.New(documentapp.Deps{
				Pool: f.h.App, Repo: documentpg.New(), Store: objectstore.NewMemory(),
				InvoiceAuthority: f.invoices, Audit: auditpg.New(),
			})
			if err != nil {
				t.Fatal(err)
			}
			var existing uuid.UUID
			if tc.operation == "unlink" {
				link, err := documents.LinkDocument(ctx, rc, f.document, documentapp.NewLinkInput{
					AggregateType: "INVOICE", AggregateID: view.Invoice.ID,
					DocumentTypeCode: "SUPPORTING_DOCUMENT",
				})
				if err != nil {
					t.Fatalf("seed link: %v", err)
				}
				existing = link.ID
			}
			var beforeAudits int
			if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM audit.event WHERE tenant_id=$1
				AND resource_type='DOCUMENT' AND resource_id=$2
				AND action_code IN ('document.link.create','document.link.delete')`,
				f.tenant, f.document).Scan(&beforeAudits); err != nil {
				t.Fatal(err)
			}
			lock, err := f.h.Admin.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lock.Rollback(ctx) }()
			if _, err := lock.Exec(ctx, `SELECT id FROM billing.invoice WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
				f.tenant, view.Invoice.ID); err != nil {
				t.Fatal(err)
			}
			mutation := make(chan error, 1)
			submission := make(chan error, 1)
			mutate := func() {
				if tc.operation == "unlink" {
					mutation <- documents.UnlinkDocument(ctx, rc, f.document, existing)
					return
				}
				_, err := documents.LinkDocument(ctx, rc, f.document, documentapp.NewLinkInput{
					AggregateType: "INVOICE", AggregateID: view.Invoice.ID,
					DocumentTypeCode: "SUPPORTING_DOCUMENT",
				})
				mutation <- err
			}
			submit := func() {
				_, err := f.invoices.SubmitInvoice(ctx, rc, view.Invoice.ID, view.Invoice.RowVersion)
				submission <- err
			}
			if tc.submitFirst {
				go submit()
				waitInvoiceAttachmentLock(t, f, 1)
				go mutate()
			} else {
				go mutate()
				waitInvoiceAttachmentLock(t, f, 1)
				go submit()
			}
			waitInvoiceAttachmentLock(t, f, 2)
			if err := lock.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-submission:
				if err != nil {
					t.Fatalf("submit after lock release: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("submit did not complete after lock release")
			}
			select {
			case err := <-mutation:
				if tc.submitFirst && !errors.Is(err, application.ErrInvoiceFrozen) {
					t.Fatalf("mutation after submit = %v, want frozen", err)
				}
				if !tc.submitFirst && err != nil {
					t.Fatalf("mutation before submit: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("attachment mutation did not complete after lock release")
			}
			var count int
			if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.link WHERE tenant_id=$1
				AND object_id=$2 AND aggregate_type='INVOICE' AND aggregate_id=$3
				AND document_type_code='SUPPORTING_DOCUMENT'`, f.tenant, f.document, view.Invoice.ID).Scan(&count); err != nil {
				t.Fatal(err)
			}
			want := 0
			if (tc.operation == "link" && !tc.submitFirst) || (tc.operation == "unlink" && tc.submitFirst) {
				want = 1
			}
			if count != want {
				t.Fatalf("committed links=%d, want %d", count, want)
			}
			var status string
			if err := f.h.Admin.QueryRow(ctx, `SELECT status FROM billing.invoice WHERE tenant_id=$1 AND id=$2`,
				f.tenant, view.Invoice.ID).Scan(&status); err != nil || status != "SUBMITTED" {
				t.Fatalf("invoice status=%q err=%v", status, err)
			}
			var afterAudits int
			if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM audit.event WHERE tenant_id=$1
				AND resource_type='DOCUMENT' AND resource_id=$2
				AND action_code IN ('document.link.create','document.link.delete')`,
				f.tenant, f.document).Scan(&afterAudits); err != nil {
				t.Fatal(err)
			}
			wantAudits := beforeAudits
			if !tc.submitFirst {
				wantAudits++
			}
			if afterAudits != wantAudits {
				t.Fatalf("document audits after race=%d, want %d", afterAudits, wantAudits)
			}
		})
	}
}

func waitInvoiceAttachmentLock(t *testing.T, f *fixture, want int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var blocked int
		err := f.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock'
			AND query ILIKE '%billing.invoice%' AND query ILIKE '%FOR UPDATE%'`).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked >= want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("invoice commands did not show %d PostgreSQL row-lock waiters", want)
}
