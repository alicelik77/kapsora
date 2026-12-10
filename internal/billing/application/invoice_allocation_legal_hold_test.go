package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestHeldInvoiceAllocationCannotBeRewritten(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rc := f.providerRC()
	claim := f.approvedClaim(t, "HOLD-ALLOC-CLAIM", "10")
	view := f.createInvoice(t, rc, "HOLD-ALLOC-INVOICE", "10")
	view = f.allocate(t, rc, view, claim, "10")
	otherPerson := uuid.New()
	if _, err := f.h.Admin.Exec(ctx, `INSERT INTO party.person
		(id,tenant_id,first_name,last_name,normalized_name)
		VALUES($1,$2,'Other','Person','other person')`, otherPerson, f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.Admin.Exec(ctx, `INSERT INTO document.legal_hold
		(tenant_id,person_id,reason) VALUES($1,$2,'unrelated hold')`, f.tenant, otherPerson); err != nil {
		t.Fatal(err)
	}
	// A hold for another person does not freeze this invoice.
	view = f.allocate(t, rc, view, claim, "10")
	var hold uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO document.legal_hold
		(tenant_id,person_id,reason) VALUES($1,$2,'invoice evidence review') RETURNING id`,
		f.tenant, f.person).Scan(&hold); err != nil {
		t.Fatal(err)
	}
	_, err := f.invoices.PutAllocations(ctx, rc, view.Invoice.ID,
		[]application.AllocationInput{{ClaimID: claim, AllocatedAmount: "10"}}, view.Invoice.RowVersion)
	if !errors.Is(err, application.ErrAllocationLegalHold) {
		t.Fatalf("held allocation rewrite = %v, want legal-hold conflict", err)
	}
	_, err = f.h.Admin.Exec(ctx, `UPDATE claim.claim SET person_id=$3
		WHERE tenant_id=$1 AND id=$2`, f.tenant, claim, otherPerson)
	dbtest.ExpectSQLState(t, err, dbtest.SQLStateCheckViolation, "held claim person reassignment")
	unrelatedClaim := f.approvedClaim(t, "HOLD-UNRELATED-CLAIM", "10")
	if _, err := f.h.Admin.Exec(ctx, `UPDATE claim.claim SET person_id=$3
		WHERE tenant_id=$1 AND id=$2`, f.tenant, unrelatedClaim, otherPerson); err != nil {
		t.Fatalf("unattached claim person reassignment: %v", err)
	}
	_, err = f.h.Admin.Exec(ctx, `UPDATE document.legal_hold SET released_at=clock_timestamp(),released_by=$3
		WHERE tenant_id=$1 AND id=$2`, f.tenant, hold, f.actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.invoices.PutAllocations(ctx, rc, view.Invoice.ID,
		[]application.AllocationInput{{ClaimID: claim, AllocatedAmount: "10"}}, view.Invoice.RowVersion); err != nil {
		t.Fatalf("released allocation rewrite: %v", err)
	}
	if _, err := f.h.Admin.Exec(ctx, `UPDATE document.object SET purge_pending_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, f.tenant, f.document); err != nil {
		t.Fatal(err)
	}
	_, err = f.h.Admin.Exec(ctx, `UPDATE claim.claim SET person_id=$3
		WHERE tenant_id=$1 AND id=$2`, f.tenant, claim, otherPerson)
	dbtest.ExpectSQLState(t, err, dbtest.SQLStateCheckViolation, "incoming held person on pending invoice image")
}

func TestHeldPersonCannotGainPendingInvoiceReference(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rc := f.providerRC()
	claim := f.approvedClaim(t, "PENDING-ALLOC-CLAIM", "10")
	view := f.createInvoice(t, rc, "PENDING-ALLOC-INVOICE", "10")
	if _, err := f.h.Admin.Exec(ctx, `INSERT INTO document.legal_hold
		(tenant_id,person_id,reason) VALUES($1,$2,'pending reference review')`, f.tenant, f.person); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.Admin.Exec(ctx, `UPDATE document.object SET purge_pending_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, f.tenant, f.document); err != nil {
		t.Fatal(err)
	}
	_, err := f.invoices.PutAllocations(ctx, rc, view.Invoice.ID,
		[]application.AllocationInput{{ClaimID: claim, AllocatedAmount: "10"}}, view.Invoice.RowVersion)
	if !errors.Is(err, application.ErrDocumentUnusable) {
		t.Fatalf("incoming held allocation to pending document = %v, want unusable document", err)
	}
}
