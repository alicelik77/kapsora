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

func TestReimbursementOperationGrantsKeepTheirOwnResources(t *testing.T) {
	f := newFixture(t)
	record := f.submittedReimbursement(t, "100")
	ctx := context.Background()

	finance := f.financeRC(f.actor)
	finance.Scopes = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}},
		{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}
	finance.PermissionScopes[application.PermissionClaimFinancialReview] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}
	finance.PermissionScopes[application.PermissionSettlementRecordPayment] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}
	if _, err := f.invoices.GetReimbursement(ctx, finance, nil, record.ID); !errors.Is(err, application.ErrReimbursementNotFound) {
		t.Fatalf("wrong-provider finance read saw reimbursement: %v", err)
	}
	page, err := f.invoices.ListReimbursements(ctx, finance, application.ReimbursementFilter{Limit: 1})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("wrong-provider finance list escaped before pagination: %+v, %v", page.Items, err)
	}
	if _, err := f.invoices.DecideReimbursement(ctx, finance, record.ID,
		application.DecideReimbursementInput{Decision: domain.DecisionRejectReimbursement, ReasonCode: "WRONG_PROVIDER"},
		record.RowVersion); !errors.Is(err, application.ErrReimbursementNotFound) {
		t.Fatalf("wrong-provider finance decision reached reimbursement: %v", err)
	}
	if _, err := f.invoices.RecordReimbursementPayment(ctx, finance, record.ID, "PAY-1", time.Now(), record.RowVersion); !errors.Is(err, application.ErrReimbursementTransitionInvalid) {
		// The payment grant is independently valid for this provider; the row is not yet payable.
		t.Fatalf("valid payment alternative was not reached: %v", err)
	}

	member := f.memberRC()
	member.Permissions[application.PermissionClaimFinancialReview] = struct{}{}
	member.PermissionScopes[application.PermissionClaimFinancialReview] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}
	if _, err := f.invoices.GetReimbursement(ctx, member, nil, record.ID); err != nil {
		t.Fatalf("own read lost behind wrong-provider finance grant: %v", err)
	}
	person := uuid.New()
	page, err = f.invoices.ListReimbursements(ctx, member, application.ReimbursementFilter{PersonID: &person, OwnOnly: true, Limit: 10})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("spoofed person filter widened own list: %+v, %v", page.Items, err)
	}
	page, err = f.invoices.ListReimbursements(ctx, member, application.ReimbursementFilter{Limit: 10})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("finance list inherited own row beyond review scope: %+v, %v", page.Items, err)
	}
	page, err = f.invoices.ListReimbursements(ctx, member, application.ReimbursementFilter{OwnOnly: true, Limit: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != record.ID {
		t.Fatalf("own-only list omitted own row: %+v, %v", page.Items, err)
	}
}

func TestReimbursementMissingOrMalformedProvenanceFailsClosed(t *testing.T) {
	f := newFixture(t)
	record := f.submittedReimbursement(t, "100")
	ctx := context.Background()
	cases := []struct {
		name         string
		scope        []identity.Scope
		noPermission bool
	}{
		{name: "no permission", scope: []identity.Scope{{Type: "TENANT"}}, noPermission: true},
		{name: "missing"},
		{name: "person not provider", scope: []identity.Scope{{Type: "PERSON", ID: uuid.NullUUID{UUID: f.person, Valid: true}}}},
		{name: "organization missing id", scope: []identity.Scope{{Type: "ORGANIZATION"}}},
		{name: "organization invalid id", scope: []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider}}}},
		{name: "tenant carrying id", scope: []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			finance := f.financeRC(f.actor)
			finance.Scopes = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}
			finance.PermissionScopes[application.PermissionClaimFinancialReview] = tc.scope
			finance.PermissionScopes[application.PermissionSettlementRecordPayment] = tc.scope
			if tc.noPermission {
				delete(finance.Permissions, application.PermissionClaimFinancialReview)
				delete(finance.Permissions, application.PermissionSettlementRecordPayment)
			}
			if _, err := f.invoices.GetReimbursement(ctx, finance, nil, record.ID); !errors.Is(err, application.ErrReimbursementNotFound) {
				t.Fatalf("detail escaped invalid provenance: %v", err)
			}
			page, err := f.invoices.ListReimbursements(ctx, finance, application.ReimbursementFilter{Limit: 10})
			if err != nil || len(page.Items) != 0 {
				t.Fatalf("list escaped invalid provenance: %+v, %v", page.Items, err)
			}
			if _, err := f.invoices.RecordReimbursementPayment(ctx, finance, record.ID,
				"DENIED-PAY", time.Now(), record.RowVersion); !errors.Is(err, application.ErrReimbursementNotFound) {
				t.Fatalf("payment escaped invalid provenance: %v", err)
			}
			if _, err := f.invoices.DecideReimbursement(ctx, finance, record.ID,
				application.DecideReimbursementInput{Decision: domain.DecisionRejectReimbursement, ReasonCode: "DENIED"},
				record.RowVersion); !errors.Is(err, application.ErrReimbursementNotFound) {
				t.Fatalf("decision escaped invalid provenance: %v", err)
			}
		})
	}

	memberCases := []struct {
		name                string
		scope               []identity.Scope
		noPermission        bool
		wrongResolvedPerson bool
	}{
		{name: "missing"},
		{name: "tenant instead of person", scope: []identity.Scope{{Type: "TENANT"}}},
		{name: "wrong person", scope: []identity.Scope{{Type: "PERSON", ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}}}},
		{name: "resolved person rebound", scope: []identity.Scope{{Type: "PERSON", ID: uuid.NullUUID{UUID: f.person, Valid: true}}}, wrongResolvedPerson: true},
		{name: "permission absent", scope: []identity.Scope{{Type: "PERSON", ID: uuid.NullUUID{UUID: f.person, Valid: true}}}, noPermission: true},
	}
	for _, tc := range memberCases {
		t.Run("member "+tc.name, func(t *testing.T) {
			member := f.memberRC()
			member.PermissionScopes[application.PermissionServiceRequestRead] = tc.scope
			member.PermissionScopes[application.PermissionServiceRequestCreate] = tc.scope
			if tc.wrongResolvedPerson {
				member.PersonID = uuid.NullUUID{UUID: uuid.New(), Valid: true}
			}
			if tc.noPermission {
				delete(member.Permissions, application.PermissionServiceRequestRead)
				delete(member.Permissions, application.PermissionServiceRequestCreate)
			}
			if _, err := f.invoices.GetReimbursement(ctx, member, &f.person, record.ID); !errors.Is(err, application.ErrReimbursementNotFound) {
				t.Fatalf("member detail escaped invalid provenance: %v", err)
			}
			if _, err := f.invoices.ListReimbursements(ctx, member, application.ReimbursementFilter{OwnOnly: true, Limit: 10}); !errors.Is(err, identity.ErrPersonScope) {
				t.Fatalf("own list escaped invalid provenance: %v", err)
			}
			if _, err := f.invoices.SubmitReimbursement(ctx, member, f.person, record.ID, record.RowVersion); !errors.Is(err, application.ErrReimbursementNotFound) {
				t.Fatalf("submit escaped invalid provenance: %v", err)
			}
		})
	}
	request := f.reimbursementRequest(t, "2026-03-05")
	document := f.receipt(t)
	badMember := f.memberRC()
	badMember.PermissionScopes[application.PermissionServiceRequestCreate] = nil
	if _, err := f.invoices.CreateReimbursement(ctx, badMember, application.CreateReimbursementInput{
		PersonID: f.person, ServiceRequestID: request, ReceiptDocumentID: document,
		RequestedAmount: "10", BankAccount: testIBAN,
	}); !errors.Is(err, application.ErrRequestUnusable) {
		t.Fatalf("create escaped missing permission provenance: %v", err)
	}
	var created int
	queryCtx, cancel := f.h.Ctx()
	defer cancel()
	if err := f.h.Admin.QueryRow(queryCtx,
		`SELECT count(*) FROM billing.reimbursement WHERE tenant_id=$1 AND service_request_id=$2`,
		f.tenant, request).Scan(&created); err != nil || created != 0 {
		t.Fatalf("denied create wrote reimbursement count=%d: %v", created, err)
	}
	stored, err := f.invoices.GetReimbursement(ctx, f.memberRC(), &f.person, record.ID)
	if err != nil || stored.Status != domain.ReimbursementSubmitted {
		t.Fatalf("denied commands changed reimbursement: %+v, %v", stored, err)
	}
}
