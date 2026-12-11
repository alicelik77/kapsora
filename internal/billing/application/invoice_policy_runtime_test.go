package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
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
	"github.com/celikbros/kapsora/internal/platform/db"
)

// A published revision has no gate authority until each tuple is explicitly activated.
// Once activated, the current published revision drives real invoice transitions.
func TestInvoiceRuntimeActivationAndLaterPublicationDriveGates(t *testing.T) {
	for _, tc := range []struct {
		name, baselineTolerance, changedTolerance string
		baselineImage                             bool
	}{
		{"tenant_a", "0.01", "1", true},
		{"tenant_b", "0.02", "2", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runInvoiceRuntimeActivationAndLaterPublication(t, tc.baselineTolerance, tc.changedTolerance, tc.baselineImage)
		})
	}
}

func runInvoiceRuntimeActivationAndLaterPublication(t *testing.T, baselineTolerance, changedTolerance string, baselineImage bool) {
	f := newFixture(t)
	if baselineTolerance != "0.01" {
		f.setSetting(settings.KeyAllocationTolerance, strconv.Quote(baselineTolerance))
	}
	if !baselineImage {
		f.setSetting(settings.KeyInvoiceRequiresImage, `false`)
	}
	ctx := context.Background()
	makerID := f.h.CreateActor("runtime-maker-"+uuid.NewString()[:8], "Runtime maker")
	checkerID := f.h.CreateActor("runtime-checker-"+uuid.NewString()[:8], "Runtime checker")
	maker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, makerID), Principal: identity.Principal{ActorID: makerID}}
	checker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, checkerID), Principal: identity.Principal{ActorID: checkerID}}
	policy := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{}))
	publish := func(expected uuid.UUID, tolerance string, image bool, suffix string) uuid.UUID {
		t.Helper()
		money, err := policy.CreateContent(ctx, maker, policyapp.CreateContentCommand{
			Content: policyapp.ContentInput{Key: policydomain.AllocationTolerance, Scope: policydomain.Tenant, Currency: "TRY", Value: tolerance},
			Key:     "runtime-money-" + suffix, ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatalf("money content: %v", err)
		}
		imageValue := "false"
		if image {
			imageValue = "true"
		}
		flag, err := policy.CreateContent(ctx, maker, policyapp.CreateContentCommand{
			Content: policyapp.ContentInput{Key: policydomain.InvoiceRequiresImage, Scope: policydomain.Tenant, Value: imageValue},
			Key:     "runtime-image-" + suffix, ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatalf("image content: %v", err)
		}
		schedule, err := policy.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{
			ExpectedHeadID: expected,
			Entries: []policyapp.IntervalInput{
				{ContentVersionID: money.ContentVersionID, From: "0001-01-01"},
				{ContentVersionID: flag.ContentVersionID, From: "0001-01-01"},
			}, Key: "runtime-schedule-" + suffix, ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatalf("schedule submit: %v", err)
		}
		if _, err := policy.PublishSchedule(ctx, checker, policyapp.PublishScheduleCommand{
			ScheduleID: schedule.ScheduleRevisionID, ExpectedHeadID: expected,
			Key: "runtime-publish-" + suffix, ReasonCode: "CORRECT_CONFIGURATION",
		}); err != nil {
			t.Fatalf("schedule publish: %v", err)
		}
		return schedule.ScheduleRevisionID
	}
	baseline := publish(uuid.Nil, baselineTolerance, baselineImage, "base")
	rc := f.financialRC()
	makeDraft := func(number, claimRef string) application.InvoiceView {
		t.Helper()
		claim := f.approvedClaim(t, claimRef, "1000")
		header := f.header(number, "1000")
		header.DocumentID = nil
		invoice, err := f.invoices.CreateInvoice(ctx, rc, header)
		if err != nil {
			t.Fatal(err)
		}
		return f.allocate(t, rc, invoice, claim, "999.5")
	}
	before := makeDraft("RUNTIME1", "CLM-20260301-RUN00001")
	if _, err := f.invoices.SubmitInvoice(ctx, rc, before.Invoice.ID, before.Invoice.RowVersion); err == nil {
		t.Fatal("publication alone changed legacy invoice gate")
	}
	activate := func(field policydomain.Key, currency string, head uuid.UUID) {
		t.Helper()
		in := policyapp.ActivationPreviewInput{ActivationTuple: policyapp.ActivationTuple{
			FieldKey: field, CurrencySelector: currency, CheckingCurrency: "TRY",
		}, ExpectedHeadID: head}
		preview, err := policy.PreviewInvoiceActivation(ctx, checker, in)
		if err != nil || !preview.Ready {
			t.Fatalf("preview %s: %+v %v", field, preview, err)
		}
		activated, err := policy.ActivateInvoiceField(ctx, checker, policyapp.ActivateInvoiceFieldCommand{
			ActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint,
			Key: "runtime-activate-" + string(field), ReasonCode: "CORRECT_CONFIGURATION",
		})
		if err != nil || activated.ActivationID == uuid.Nil {
			t.Fatalf("activate %s: %+v %v", field, activated, err)
		}
	}
	activate(policydomain.AllocationTolerance, "TRY", baseline)
	f.setSetting(settings.KeyInvoiceRequiresImage, `false`)
	newHead := publish(baseline, changedTolerance, false, "changed")
	mixed := makeDraft("RUNTIMEMIX", "CLM-20260301-RUN00005")
	if _, err := f.invoices.SubmitInvoice(ctx, rc, mixed.Invoice.ID, mixed.Invoice.RowVersion); err != nil {
		t.Fatalf("mixed active tolerance and legacy image: %v", err)
	}
	var mixedRaw []byte
	if err := f.h.Admin.QueryRow(ctx, `SELECT detail_json FROM audit.event
	 WHERE tenant_id=$1 AND action_code='invoice.submit' AND resource_id=$2`, f.tenant, mixed.Invoice.ID).Scan(&mixedRaw); err != nil {
		t.Fatal(err)
	}
	var mixedDetail map[string]any
	if err := json.Unmarshal(mixedRaw, &mixedDetail); err != nil {
		t.Fatal(err)
	}
	if mixedDetail["policy_decision_tolerance_authority"] != "policy" || mixedDetail["policy_decision_requires_image_authority"] != "legacy" {
		t.Fatalf("mixed authority audit: %v", mixedDetail)
	}
	activate(policydomain.InvoiceRequiresImage, "", newHead)
	// Obsolete grouped JSON null cannot interrupt a command whose two actual
	// gate values now come from immutable policy content.
	f.setSetting(settings.KeyBatchMaxInvoices, `null`)
	after := makeDraft("RUNTIME2", "CLM-20260301-RUN00002")
	submitted, err := f.invoices.SubmitInvoice(ctx, rc, after.Invoice.ID, after.Invoice.RowVersion)
	if err != nil || submitted.Invoice.Status != domain.StatusSubmitted {
		t.Fatalf("active policy gates did not submit: %v", err)
	}
	var raw []byte
	if err := f.h.Admin.QueryRow(ctx, `SELECT detail_json FROM audit.event
	 WHERE tenant_id=$1 AND action_code='invoice.submit' AND resource_id=$2`, f.tenant, after.Invoice.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var detail map[string]any
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail["policy_decision_tolerance"] != changedTolerance || detail["policy_decision_requires_image"] != false ||
		detail["policy_decision_tolerance_authority"] != "policy" ||
		detail["policy_decision_requires_image_authority"] != "policy" ||
		detail["policy_decision_tolerance_schedule_id"] != newHead.String() {
		t.Fatalf("applied audit: %v", detail)
	}
	if _, ok := detail["policy_shadow_actual_origin"]; ok {
		t.Fatal("active values mislabeled as legacy shadow")
	}
	// TRY activation leaves EUR tolerance on the grouped legacy source. Its
	// null row still fails exactly as the old loader did.
	err = db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(ctx context.Context, tx pgx.Tx) error {
		_, err := (policypg.InvoicePolicyResolver{}).ResolveInvoice(ctx, policyapp.InvoiceDecisionRequest{
			Tx: tx, TenantID: f.tenant, InvoiceID: after.Invoice.ID,
			BusinessDate: invoiceDay, Currency: "EUR",
		})
		return err
	})
	if err == nil || errors.Is(err, policyapp.ErrInvoiceConfiguration) {
		t.Fatalf("unactivated currency lost grouped legacy semantics: %v", err)
	}
	// A payer that ceases to be current after draft creation is a configuration
	// refusal for active policy, with no successful invoice decision audit.
	payer := f.h.CreateTenantOrganization(f.tenant, "Revoked invoice payer", "PAYER")
	claim := f.approvedClaim(t, "CLM-20260301-RUN00006", "1000")
	header := f.header("RUNTIMEBAD", "1000")
	header.PayerOrganizationID = &payer
	header.DocumentID = nil
	bad, err := f.invoices.CreateInvoice(ctx, rc, header)
	if err != nil {
		t.Fatal(err)
	}
	bad = f.allocate(t, rc, bad, claim, "1000")
	f.h.AdminExec(`UPDATE directory.tenant_organization SET status='SUSPENDED' WHERE tenant_id=$1 AND id=$2`, f.tenant, payer)
	_, err = f.invoices.SubmitInvoice(ctx, rc, bad.Invoice.ID, bad.Invoice.RowVersion)
	if !errors.Is(err, policyapp.ErrInvoiceConfiguration) {
		t.Fatalf("revoked payer did not fail closed: %v", err)
	}
	var auditCount int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='invoice.submit' AND resource_id=$2`, f.tenant, bad.Invoice.ID).Scan(&auditCount); err != nil || auditCount != 0 {
		t.Fatalf("refused invoice audit count %d: %v", auditCount, err)
	}
}

func TestInvoiceRuntimeLegacyFallbackAuditUsesCapturedRow(t *testing.T) {
	f := newFixture(t)
	f.setSetting(settings.KeyAllocationTolerance, `"bad-money"`)
	f.setSetting(settings.KeyInvoiceRequiresImage, `false`)
	rc := f.financialRC()
	claim := f.approvedClaim(t, "CLM-20260301-RUN00004", "1000")
	header := f.header("RUNTIME4", "1000")
	header.DocumentID = nil
	view, err := f.invoices.CreateInvoice(context.Background(), rc, header)
	if err != nil {
		t.Fatal(err)
	}
	view = f.allocate(t, rc, view, claim, "999.99")
	if _, err := f.invoices.SubmitInvoice(context.Background(), rc, view.Invoice.ID, view.Invoice.RowVersion); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT detail_json FROM audit.event
	 WHERE tenant_id=$1 AND action_code='invoice.submit' AND resource_id=$2`, f.tenant, view.Invoice.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var detail map[string]any
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail["policy_decision_tolerance"] != "0.01" ||
		detail["policy_decision_tolerance_origin"] != "legacy_fallback" ||
		detail["policy_decision_tolerance_legacy_status"] != "invalid_value" ||
		detail["policy_decision_tolerance_legacy_row_version"] == nil {
		t.Fatalf("fallback audit: %v", detail)
	}
}
