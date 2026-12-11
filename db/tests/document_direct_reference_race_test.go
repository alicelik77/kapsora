package dbtests

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
)

func TestDirectInvoiceReferenceSerializesWithPurgeGraph(t *testing.T) {
	seed := func(t *testing.T) (*dbtest.Harness, uuid.UUID, uuid.UUID, uuid.UUID) {
		t.Helper()
		h := dbtest.New(t)
		tenant := h.CreateTenant("DIRECT_REFERENCE_RACE_" + uuid.NewString()[:6])
		provider := h.CreateTenantOrganization(tenant, "Reference race provider", "PROVIDER")
		object := uuid.New()
		if _, err := h.Admin.Exec(context.Background(), `INSERT INTO document.object
			(id,tenant_id,object_key,original_filename,content_type)
			VALUES($1,$2,$3,'invoice.pdf','application/pdf')`, object, tenant, uuid.NewString()); err != nil {
			t.Fatal(err)
		}
		return h, tenant, provider, object
	}
	insert := func(ctx context.Context, tx pgx.Tx, tenant, provider, object, invoiceID uuid.UUID) error {
		_, err := tx.Exec(ctx, `/* DIRECT_INVOICE_REFERENCE */ INSERT INTO billing.invoice
			(id,tenant_id,provider_organization_id,invoice_number,invoice_date,fiscal_year,
			provider_tax_id_hash,line_extension_amount,tax_amount,payable_amount,document_id)
			VALUES($4,$1,$2,'RACE-INVOICE','2026-03-17',2026,sha256('RACE-INVOICE'::bytea),1,0,1,$3)`,
			tenant, provider, object, invoiceID)
		return err
	}
	t.Run("purge intent wins", func(t *testing.T) {
		h, tenant, provider, object := seed(t)
		ctx := context.Background()
		purge, err := h.Admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = purge.Rollback(ctx) }()
		if err := documentgraph.Lock(ctx, purge, tenant); err != nil {
			t.Fatal(err)
		}
		if _, err := purge.Exec(ctx, `UPDATE document.object SET purge_pending_at=clock_timestamp()
			WHERE tenant_id=$1 AND id=$2`, tenant, object); err != nil {
			t.Fatal(err)
		}
		writerDone := make(chan error, 1)
		go func() {
			writer, err := h.Admin.Begin(ctx)
			if err != nil {
				writerDone <- err
				return
			}
			defer func() { _ = writer.Rollback(ctx) }()
			writerDone <- insert(ctx, writer, tenant, provider, object, uuid.New())
		}()
		waitDocumentGraphWait(t, h, "DIRECT_INVOICE_REFERENCE")
		if err := purge.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-writerDone:
			dbtest.ExpectSQLState(t, err, dbtest.SQLStateCheckViolation, "purge intent before direct writer")
		case <-time.After(5 * time.Second):
			t.Fatal("direct writer did not finish after purge intent")
		}
	})
	t.Run("direct writer wins", func(t *testing.T) {
		h, tenant, provider, object := seed(t)
		ctx := context.Background()
		invoiceID := uuid.New()
		if _, err := h.Admin.Exec(ctx, `INSERT INTO document.legal_hold
			(tenant_id,aggregate_type,aggregate_id,reason)
			VALUES($1,'INVOICE',$2,'direct invoice retention race')`, tenant, invoiceID); err != nil {
			t.Fatal(err)
		}
		writer, err := h.Admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = writer.Rollback(ctx) }()
		if err := documentgraph.Lock(ctx, writer, tenant); err != nil {
			t.Fatal(err)
		}
		if err := insert(ctx, writer, tenant, provider, object, invoiceID); err != nil {
			t.Fatal(err)
		}
		purgeDone := make(chan error, 1)
		go func() {
			purge, err := h.Admin.Begin(ctx)
			if err != nil {
				purgeDone <- err
				return
			}
			defer func() { _ = purge.Rollback(ctx) }()
			_, err = purge.Exec(ctx, `/* PURGE_GRAPH_WAITER */ SELECT pg_advisory_xact_lock(
				hashtextextended('document-retention:' || $1::text, 0))`, tenant)
			if err == nil {
				var held bool
				held, err = documentpg.New().HeldByLegalHold(ctx, purge, tenant, object)
				if err == nil && !held {
					err = context.Canceled
				}
			}
			purgeDone <- err
		}()
		waitDocumentGraphWait(t, h, "PURGE_GRAPH_WAITER")
		if err := writer.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-purgeDone:
			if err != nil {
				t.Fatalf("purge graph did not see committed direct reference: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("purge graph did not finish after direct writer")
		}
	})
}

func waitDocumentGraphWait(t *testing.T, h *dbtest.Harness, marker string) {
	t.Helper()
	ctx := context.Background()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var waiting bool
		err := h.Admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid()
			  AND wait_event_type='Lock' AND position($1 in query)>0)`, marker).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s did not wait for the tenant document graph", marker)
}
