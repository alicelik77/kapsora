package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestInvoiceAndBatchCreatedDayCreatorFiltersAreScoped(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rc := f.providerBatchRC()
	first := f.createInvoice(t, rc, "SEARCH-1", "100")
	second := f.createInvoice(t, rc, "SEARCH-2", "100")
	otherActor := f.reviewer
	f.h.AdminExec(`UPDATE billing.invoice SET created_at='2026-06-14T22:30:00Z' WHERE id=$1`, first.Invoice.ID)
	f.h.AdminExec(`UPDATE billing.invoice SET created_at='2026-06-15T21:30:00Z',created_by=$2 WHERE id=$1`, second.Invoice.ID, otherActor)
	day, _ := time.Parse(time.DateOnly, "2026-06-15")
	invoices, err := f.invoices.ListInvoices(ctx, rc, application.InvoiceFilter{CreatedDateFrom: &day, CreatedDateTo: &day})
	if err != nil || len(invoices.Items) != 1 || invoices.Items[0].ID != first.Invoice.ID {
		t.Fatalf("invoice tenant day: %+v %v", invoices, err)
	}
	invoices, err = f.invoices.ListInvoices(ctx, rc, application.InvoiceFilter{CreatorID: &otherActor})
	if err != nil || len(invoices.Items) != 1 || invoices.Items[0].ID != second.Invoice.ID {
		t.Fatalf("invoice creator filter: %+v %v", invoices, err)
	}
	choices, err := f.invoices.ListInvoiceCreators(ctx, rc, "", "", 50)
	if err != nil || len(choices.Items) != 2 {
		t.Fatalf("invoice creator choices: %+v %v", choices, err)
	}
	selected, err := f.invoices.ListInvoiceCreators(ctx, rc, otherActor.String(), "", 50)
	if err != nil || len(selected.Items) != 1 || selected.Items[0].ActorID != otherActor {
		t.Fatalf("selected invoice creator by ID: %+v %v", selected, err)
	}
	batch := f.draftBatch(t)
	f.h.AdminExec(`UPDATE billing.batch SET created_at='2026-06-14T22:30:00Z',created_by=$2 WHERE id=$1`, batch.Batch.ID, otherActor)
	batches, err := f.invoices.ListBatches(ctx, rc, application.BatchFilter{CreatedDateFrom: &day, CreatedDateTo: &day, CreatorID: &otherActor})
	if err != nil || len(batches.Items) != 1 || batches.Items[0].ID != batch.Batch.ID {
		t.Fatalf("batch tenant day and creator: %+v %v", batches, err)
	}
	batchChoices, err := f.invoices.ListBatchCreators(ctx, rc, "", "", 50)
	if err != nil || len(batchChoices.Items) != 1 || batchChoices.Items[0].ActorID != otherActor {
		t.Fatalf("batch creator choices: %+v %v", batchChoices, err)
	}
	foreign := f.providerBatchRC()
	foreign.PermissionScopes = map[string][]identity.Scope{application.PermissionRead: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}}
	hidden, err := f.invoices.ListInvoiceCreators(ctx, foreign, "", "", 50)
	if err != nil || len(hidden.Items) != 0 {
		t.Fatalf("foreign invoice creator leaked: %+v %v", hidden, err)
	}
	hidden, err = f.invoices.ListInvoiceCreators(ctx, foreign, otherActor.String(), "", 50)
	if err != nil || len(hidden.Items) != 0 {
		t.Fatalf("foreign invoice creator lookup by ID leaked: %+v %v", hidden, err)
	}
}
