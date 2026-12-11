package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestSettlementOperationsKeepTheirOwnProviderGrants(t *testing.T) {
	f := newFixture(t)
	f.contractWithTerm(t, 30, domain.MethodBankTransfer)
	_, opened := f.openSettlement(t, "STL-SCOPE-1", "CLM-STL-SCOPE-1", "100")
	ctx := context.Background()

	// The flat scopes contain both providers, but only approve is valid for this settlement.
	rc := f.approverRC(f.approver)
	rc.Scopes = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}},
		{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}
	rc.PermissionScopes = map[string][]identity.Scope{
		application.PermissionSettlementRead:          {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}},
		application.PermissionSettlementApprove:       {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}},
		application.PermissionSettlementRecordPayment: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}},
	}
	if _, err := f.invoices.GetSettlement(ctx, rc, opened.Settlement.ID); !errors.Is(err, application.ErrSettlementNotFound) {
		t.Fatalf("read grant for other provider saw settlement: %v", err)
	}
	page, err := f.invoices.ListSettlements(ctx, rc, application.SettlementFilter{Limit: 10})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("read list leaked settlement: %+v, %v", page.Items, err)
	}
	approved, err := f.invoices.ApproveSettlement(ctx, rc, opened.Settlement.ID, opened.Settlement.RowVersion)
	if err != nil {
		t.Fatalf("approve grant for provider failed with unrelated read grant: %v", err)
	}
	if approved.Settlement.Status != domain.SettlementApproved {
		t.Fatalf("approve status = %s", approved.Settlement.Status)
	}
	_, err = f.invoices.CreatePaymentRecord(ctx, rc, opened.Settlement.ID, application.CreatePaymentRecordInput{
		ExternalReference: "STL-SCOPE-PAY-1", Amount: "10", PaidAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("payment approve alternative failed behind wrong-provider record grant: %v", err)
	}
}

func TestSettlementMalformedGrantProvenanceFailsClosed(t *testing.T) {
	f := newFixture(t)
	f.contractWithTerm(t, 30, domain.MethodBankTransfer)
	_, opened := f.openSettlement(t, "STL-SCOPE-2", "CLM-STL-SCOPE-2", "100")
	approved, err := f.invoices.ApproveSettlement(context.Background(), f.approverRC(f.approver),
		opened.Settlement.ID, opened.Settlement.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name         string
		scope        []identity.Scope
		noPermission bool
	}{
		{name: "no permission", noPermission: true, scope: []identity.Scope{{Type: "TENANT"}}},
		{name: "missing"},
		{name: "person", scope: []identity.Scope{{Type: "PERSON", ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}}}},
		{name: "organization missing id", scope: []identity.Scope{{Type: "ORGANIZATION"}}},
		{name: "organization invalid id", scope: []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider}}}},
		{name: "tenant carrying id", scope: []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rc := f.financeRC(f.actor)
			rc.Scopes = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}
			rc.PermissionScopes = map[string][]identity.Scope{
				application.PermissionSettlementRead:          tc.scope,
				application.PermissionSettlementRecordPayment: tc.scope,
			}
			if tc.noPermission {
				delete(rc.Permissions, application.PermissionSettlementRead)
				delete(rc.Permissions, application.PermissionSettlementRecordPayment)
			}
			ctx := context.Background()
			if _, err := f.invoices.GetSettlement(ctx, rc, approved.Settlement.ID); !errors.Is(err, application.ErrSettlementNotFound) {
				t.Fatalf("detail escaped malformed scope: %v", err)
			}
			page, err := f.invoices.ListSettlements(ctx, rc, application.SettlementFilter{Limit: 10})
			if err != nil || len(page.Items) != 0 {
				t.Fatalf("list escaped malformed scope: %+v, %v", page.Items, err)
			}
			if _, err := f.invoices.ListPaymentRecords(ctx, rc, approved.Settlement.ID); !errors.Is(err, application.ErrSettlementNotFound) {
				t.Fatalf("payment list escaped malformed scope: %v", err)
			}
			_, err = f.invoices.CreatePaymentRecord(ctx, rc, approved.Settlement.ID, application.CreatePaymentRecordInput{
				ExternalReference: "STL-SCOPE-BAD", Amount: "1", PaidAt: time.Now().UTC(),
			})
			if !errors.Is(err, application.ErrSettlementNotFound) {
				t.Fatalf("payment escaped malformed scope: %v", err)
			}
		})
	}
	view, err := f.invoices.GetSettlement(context.Background(), f.financeRC(f.actor), approved.Settlement.ID)
	if err != nil || len(view.Payments) != 0 {
		t.Fatalf("denied payments changed settlement: %+v, %v", view.Payments, err)
	}
}
