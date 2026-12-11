package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
)

func TestInvoiceGraphWaitRechecksRevokedMembership(t *testing.T) {
	refresh := func(ctx context.Context, tx pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		var active bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam.tenant_membership
			WHERE tenant_id=$1 AND actor_id=$2 AND membership_status='ACTIVE')`,
			rc.TenantID, rc.Principal.ActorID).Scan(&active)
		if err != nil {
			return identity.RequestContext{}, err
		}
		if !active {
			return identity.RequestContext{}, identity.ErrPermissionDenied
		}
		return rc, nil
	}
	f := newFixtureWithFinanceAndCountsAndRefresh(t, nil, nil, nil, nil, nil, refresh)
	ctx := context.Background()
	rc := f.providerRC()
	guard, err := f.h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = guard.Rollback(ctx) }()
	if err := documentgraph.Lock(ctx, guard, f.tenant); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := f.invoices.CreateInvoice(ctx, rc, f.header("REVOKED-WAIT-INVOICE", "10"))
		result <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var blocked bool
		err := f.h.Admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid()
			  AND wait_event_type='Lock'
			  AND position('document-retention:' in query)>0)`).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		time.Sleep(20 * time.Millisecond)
		if time.Now().After(deadline) {
			t.Fatal("invoice writer did not wait on document graph")
		}
	}
	if _, err := f.h.Admin.Exec(ctx, `UPDATE iam.tenant_membership
		SET membership_status='REVOKED' WHERE tenant_id=$1 AND actor_id=$2`,
		f.tenant, f.actor); err != nil {
		t.Fatal(err)
	}
	if err := guard.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, identity.ErrPermissionDenied) {
			t.Fatalf("writer after revocation = %v, want permission refusal", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("invoice writer did not finish after graph release")
	}
	var invoices, links, audits int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM billing.invoice
		WHERE tenant_id=$1 AND invoice_number='REVOKED-WAIT-INVOICE'`, f.tenant).Scan(&invoices); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND aggregate_type='INVOICE'`, f.tenant).Scan(&links); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND action_code='invoice.create'`, f.tenant).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if invoices != 0 || links != 0 || audits != 0 {
		t.Fatalf("revoked writer changed invoice/link/audit: %d/%d/%d", invoices, links, audits)
	}
}
