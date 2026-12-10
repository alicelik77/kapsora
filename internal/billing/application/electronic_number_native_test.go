package application_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestElectronicNumberRequiresActivatedProviderCapabilityAndKeepsInvoiceReference(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	writer := f.providerRC()
	inv := f.createInvoice(t, writer, "KPS-INV-88", "100")
	manual, err := f.invoices.PutElectronicNumber(ctx, writer, inv.Invoice.ID, inv.Invoice.RowVersion, "E-2026-88")
	if err != nil {
		t.Fatalf("optional manual number refused: %v", err)
	}
	scope := identity.Scope{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}
	maker := identity.RequestContext{TenantID: f.tenant, Principal: identity.Principal{ActorID: f.actor}, StepUpValid: true,
		Permissions: map[string]struct{}{"provider.manage": {}}, PermissionScopes: map[string][]identity.Scope{"provider.manage": {scope}}}
	day, _ := time.Parse(time.DateOnly, "2026-01-01")
	cap, err := f.invoices.CreateElectronicCapability(ctx, maker, f.provider, day, false, "synthetic provider capability")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.invoices.PutElectronicNumber(ctx, writer, inv.Invoice.ID, manual.RowVersion, "E-2026-89"); err != nil {
		t.Fatalf("draft capability blocked manual number: %v", err)
	}
	if _, err := f.invoices.ActivateElectronicCapability(ctx, maker, f.provider, cap.ID, cap.RowVersion); !errors.Is(err, application.ErrElectronicCapabilityChecker) {
		t.Fatalf("maker activated own capability: %v", err)
	}
	checker := maker
	checker.Principal.ActorID = f.reviewer
	active, err := f.invoices.ActivateElectronicCapability(ctx, checker, f.provider, cap.ID, cap.RowVersion)
	if err != nil || active.Status != "ACTIVE" {
		t.Fatalf("checker activation: %v", err)
	}
	current, err := f.invoices.GetInvoice(ctx, writer, inv.Invoice.ID)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := f.invoices.PutElectronicNumber(ctx, writer, inv.Invoice.ID, current.Invoice.RowVersion, "E-2026-90")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Number != "E-2026-90" || rec.RowVersion <= inv.Invoice.RowVersion {
		t.Fatal("number/version missing")
	}
	if _, err := f.invoices.PutElectronicNumber(ctx, writer, inv.Invoice.ID, inv.Invoice.RowVersion, "E-2026-99"); !errors.Is(err, application.ErrVersionMismatch) {
		t.Fatalf("stale update: %v", err)
	}
	got, err := f.invoices.GetElectronicNumber(ctx, writer, inv.Invoice.ID)
	if err != nil || got.Number != rec.Number {
		t.Fatalf("electronic number read: %v", err)
	}
	unchanged, err := f.invoices.GetInvoice(ctx, writer, inv.Invoice.ID)
	if err != nil || unchanged.Invoice.InvoiceNumber != "KPS-INV-88" {
		t.Fatal("provider invoice reference was overwritten")
	}
	pdf, _, err := f.invoices.PrintInvoiceSummary(ctx, writer, inv.Invoice.ID)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("invoice summary is not PDF: %v", err)
	}
	batch := f.draftBatch(t)
	batchPDF, _, err := f.invoices.PrintBatchSummary(ctx, f.providerBatchRC(), batch.Batch.ID)
	if err != nil || !bytes.HasPrefix(batchPDF, []byte("%PDF-")) {
		t.Fatalf("batch summary is not PDF: %v", err)
	}
	foreign := writer
	foreign.PermissionScopes = map[string][]identity.Scope{application.PermissionRead: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}},
		application.PermissionManage: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}}
	if _, err := f.invoices.GetElectronicNumber(ctx, foreign, inv.Invoice.ID); !errors.Is(err, application.ErrInvoiceNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
}

func TestElectronicCapabilityProviderRouteResolvesProfileIdentity(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var profile uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO provider.provider_profile
		(tenant_id,tenant_organization_id,provider_type,status) VALUES($1,$2,'HOSPITAL','ACTIVE') RETURNING id`, f.tenant, f.provider).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	rc := identity.RequestContext{TenantID: f.tenant, Principal: identity.Principal{ActorID: f.actor}, StepUpValid: true,
		Permissions:      map[string]struct{}{"provider.manage": {}},
		PermissionScopes: map[string][]identity.Scope{"provider.manage": {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}}}
	got, err := f.invoices.ResolveProviderProfileOrganization(ctx, rc, profile)
	if err != nil || got != f.provider {
		t.Fatalf("profile to organization: %s %v", got, err)
	}
	if err := f.invoices.CheckElectronicCapabilityAuthority(ctx, rc, got); err != nil {
		t.Fatal(err)
	}
	if _, err := f.invoices.ResolveProviderProfileOrganization(ctx, rc, f.provider); !errors.Is(err, application.ErrElectronicProviderProfileNotFound) {
		t.Fatalf("organization UUID accepted as route profile: %v", err)
	}
	foreign := rc
	foreign.PermissionScopes = map[string][]identity.Scope{"provider.manage": {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}}}}
	if err := f.invoices.CheckElectronicCapabilityAuthority(ctx, foreign, got); !errors.Is(err, application.ErrProviderScope) {
		t.Fatalf("foreign provider authority: %v", err)
	}
}

func TestConfiguredCopyOnSubmitUsesInvoiceReferenceOnlyAfterActivation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rc := identity.RequestContext{TenantID: f.tenant, Principal: identity.Principal{ActorID: f.actor}, StepUpValid: true,
		Permissions:      map[string]struct{}{"provider.manage": {}},
		PermissionScopes: map[string][]identity.Scope{"provider.manage": {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}}}
	day, _ := time.Parse(time.DateOnly, "2026-01-01")
	cap, err := f.invoices.CreateElectronicCapability(ctx, rc, f.provider, day, true, "decision COPY-2026")
	if err != nil {
		t.Fatal(err)
	}
	claim := f.approvedClaim(t, "COPY-CLAIM", "100")
	before := f.submittedInvoice(t, "COPY-BEFORE", map[uuid.UUID]string{claim: "100"})
	if _, err := f.invoices.GetElectronicNumber(ctx, f.providerRC(), before.Invoice.ID); !errors.Is(err, application.ErrElectronicNumberMissing) {
		t.Fatalf("draft policy copied number: %v", err)
	}
	checker := rc
	checker.Principal.ActorID = f.reviewer
	if _, err := f.invoices.ActivateElectronicCapability(ctx, checker, f.provider, cap.ID, cap.RowVersion); err != nil {
		t.Fatal(err)
	}
	claim2 := f.approvedClaim(t, "COPY-CLAIM-2", "100")
	after := f.submittedInvoice(t, "COPY-AFTER", map[uuid.UUID]string{claim2: "100"})
	number, err := f.invoices.GetElectronicNumber(ctx, f.providerRC(), after.Invoice.ID)
	if err != nil || number.Number != "COPY-AFTER" {
		t.Fatalf("configured copy after submit: %+v %v", number, err)
	}
	if after.Invoice.InvoiceNumber != "COPY-AFTER" {
		t.Fatal("invoice reference changed")
	}
}
