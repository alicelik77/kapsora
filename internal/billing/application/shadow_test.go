package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/billing/settings"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policydomain "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
)

type allowShadowPolicy struct{}

func (allowShadowPolicy) CheckTx(context.Context, pgx.Tx, identity.RequestContext, string) error {
	return nil
}

func TestPublishedInvoiceShadowDoesNotChangeLegacyGatesAndPersistsDifference(t *testing.T) {
	f := newFixtureWithPolicy(t, policypg.InvoiceObserver{})
	f.setSetting(settings.KeyInvoiceRequiresImage, `false`)
	makerActor := f.h.CreateActor("shadow-maker-"+uuid.NewString()[:8], "Shadow maker")
	checkerActor := f.h.CreateActor("shadow-checker-"+uuid.NewString()[:8], "Shadow checker")
	maker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, makerActor), Principal: identity.Principal{ActorID: makerActor}}
	checker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, checkerActor), Principal: identity.Principal{ActorID: checkerActor}}
	policy := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{}))
	content, err := policy.CreateContent(context.Background(), maker, policyapp.CreateContentCommand{
		Content: policyapp.ContentInput{Key: policydomain.AllocationTolerance, Scope: policydomain.Tenant, Currency: "TRY", Value: "0"},
		Key:     "invoice-shadow-content-001", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := policy.SubmitSchedule(context.Background(), maker, policyapp.SubmitScheduleCommand{
		Entries: []policyapp.IntervalInput{{ContentVersionID: content.ContentVersionID, From: invoiceDay}},
		Key:     "invoice-shadow-schedule-001", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.PublishSchedule(context.Background(), checker, policyapp.PublishScheduleCommand{
		ScheduleID: schedule.ScheduleRevisionID, Key: "invoice-shadow-publish-001", ReasonCode: "CORRECT_CONFIGURATION",
	}); err != nil {
		t.Fatal(err)
	}

	rc := f.financialRC() // No policy administration grants are present.
	claim := f.approvedClaim(t, "CLM-20260301-SHD00001", "1000")
	header := f.header("SHADOW1", "1000")
	header.DocumentID = nil
	view, err := f.invoices.CreateInvoice(context.Background(), rc, header)
	if err != nil {
		t.Fatal(err)
	}
	view = f.allocate(t, rc, view, claim, "999.99")
	submitted, err := f.invoices.SubmitInvoice(context.Background(), rc, view.Invoice.ID, view.Invoice.RowVersion)
	if err != nil {
		t.Fatalf("published stricter values altered legacy gates: %v", err)
	}
	if submitted.Invoice.Status != domain.StatusSubmitted {
		t.Fatalf("status = %s", submitted.Invoice.Status)
	}
	var raw []byte
	ctx, cancel := f.h.Ctx()
	defer cancel()
	if err := f.h.Admin.QueryRow(ctx, `SELECT detail_json FROM audit.event WHERE tenant_id=$1 AND action_code='invoice.submit' AND resource_id=$2`, f.tenant, view.Invoice.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var detail map[string]any
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{
		"policy_shadow_status": "compared", "policy_shadow_mode": "shadow",
		"policy_shadow_actual_tolerance": "0.01", "policy_shadow_actual_requires_image": false,
		"policy_shadow_tolerance_value": "0", "policy_shadow_requires_image_value": "true",
		"policy_shadow_equal": false, "policy_shadow_tolerance_equal": false,
		"policy_shadow_requires_image_equal": false, "policy_shadow_business_date": invoiceDay,
		"policy_shadow_currency": "TRY", "policy_shadow_revision_id": schedule.ScheduleRevisionID.String(),
		"policy_shadow_tolerance_content_id": content.ContentVersionID.String(),
	} {
		if detail[key] != want {
			t.Errorf("persisted %s = %v, want %v", key, detail[key], want)
		}
	}
	if _, ok := detail["policy_shadow_tolerance_legacy_observed_row_version"]; ok {
		t.Fatal("fabricated absent legacy row version")
	}
	if detail["policy_shadow_inventory_mode"] != "observed_snapshot" {
		t.Fatal("inventory metadata was given false provenance")
	}

	// A looser published tolerance cannot rescue a rejection by the actual legacy gate.
	looser, err := policy.CreateContent(context.Background(), maker, policyapp.CreateContentCommand{
		Content: policyapp.ContentInput{Key: policydomain.AllocationTolerance, Scope: policydomain.Tenant, Currency: "TRY", Value: "1"},
		Key:     "invoice-shadow-content-002", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	newSchedule, err := policy.SubmitSchedule(context.Background(), maker, policyapp.SubmitScheduleCommand{
		ExpectedHeadID: schedule.ScheduleRevisionID,
		Entries:        []policyapp.IntervalInput{{ContentVersionID: looser.ContentVersionID, From: invoiceDay}},
		Key:            "invoice-shadow-schedule-002", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.PublishSchedule(context.Background(), checker, policyapp.PublishScheduleCommand{
		ScheduleID: newSchedule.ScheduleRevisionID, ExpectedHeadID: schedule.ScheduleRevisionID,
		Key: "invoice-shadow-publish-002", ReasonCode: "CORRECT_CONFIGURATION",
	}); err != nil {
		t.Fatal(err)
	}
	f.setSetting(settings.KeyAllocationTolerance, `"0"`)
	var historical []byte
	if err := f.h.Admin.QueryRow(ctx, `SELECT detail_json FROM audit.event WHERE tenant_id=$1 AND action_code='invoice.submit' AND resource_id=$2`, f.tenant, view.Invoice.ID).Scan(&historical); err != nil {
		t.Fatal(err)
	}
	if string(historical) != string(raw) {
		t.Fatal("later head/settings update rewrote historical invoice audit")
	}
	otherClaim := f.approvedClaim(t, "CLM-20260301-SHD00002", "1000")
	strict := f.createInvoice(t, rc, "SHADOW2", "1000")
	strict = f.allocate(t, rc, strict, otherClaim, "999.99")
	_, err = f.invoices.SubmitInvoice(context.Background(), rc, strict.Invoice.ID, strict.Invoice.RowVersion)
	var mismatch *application.MismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("legacy zero tolerance was rescued: %v", err)
	}
}
