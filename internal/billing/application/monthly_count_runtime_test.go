package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	billinggw "github.com/celikbros/kapsora/internal/billing/infrastructure/gateway"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	policya "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
)

func TestMonthlyPopulationUsesActualRowsAndConfiguredStatuses(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.h.AdminExec(`UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1`, f.tenant)
	var payer uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT id FROM directory.tenant_organization WHERE tenant_id=$1 AND relationship_role='PAYER'`, f.tenant).Scan(&payer); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	target := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	source := target.AddDate(0, -1, 0)
	create := func(number, claimRef string) uuid.UUID {
		claim := f.approvedClaim(t, strings.ToUpper(claimRef), "10")
		header := f.header(number, "10")
		header.PayerOrganizationID = &payer
		header.InvoiceDate = source
		rc := f.providerBatchRC()
		invoice, err := f.invoices.CreateInvoice(ctx, rc, header)
		if err != nil {
			t.Fatal(err)
		}
		allocated, err := f.invoices.PutAllocations(ctx, rc, invoice.Invoice.ID, []application.AllocationInput{{ClaimID: claim, AllocatedAmount: "10"}}, invoice.Invoice.RowVersion)
		if err != nil {
			t.Fatal(err)
		}
		submitted, err := f.invoices.SubmitInvoice(ctx, rc, allocated.Invoice.ID, allocated.Invoice.RowVersion)
		if err != nil {
			t.Fatal(err)
		}
		return submitted.Invoice.ID
	}
	one := create("MONTHLY-A-"+uuid.NewString()[:8], "MONTHLY-CLAIM-A-"+uuid.NewString()[:8])
	two := create("MONTHLY-B-"+uuid.NewString()[:8], "MONTHLY-CLAIM-B-"+uuid.NewString()[:8])
	v := policya.MonthlyCountException{DefinitionVersion: policya.MonthlyCountDefinitionVersion, DateBasis: "INVOICE_DATE",
		Cohort: "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY", PopulationGrouping: "NONE",
		Statuses:  []string{"SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED", "REJECTED", "SETTLED"},
		CountMode: "INVOICE_ROWS", PopulationTiming: "COMMAND_SNAPSHOT", SourceRelation: "PREVIOUS_CALENDAR_MONTH",
		MemberMode: "ALL_MEMBERS_SOURCE_MONTH", ThresholdExclusive: 2, Waive: "MINIMUM"}
	err := db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(ctx context.Context, tx pgx.Tx) error {
		_, e := (policypg.MonthlyCountResolver{}).ResolveMonthlyCount(ctx, policya.MonthlyCountDecisionRequest{
			Tx: tx, TenantID: f.tenant, BatchID: uuid.New(), ProviderID: f.provider, PayerID: payer,
			DomainCode: "GENERIC", CurrencyCode: "TRY", PeriodFrom: target, PeriodTo: target.AddDate(0, 1, -1), MemberIDs: []uuid.UUID{one}, Minimum: 50, Maximum: 100,
			Coupled: policya.CoupledBatchPolicyDecision{Count: policya.BatchCountDecision{Active: true}, Eligibility: policya.BatchEligibilityDecision{Active: true, RuleID: uuid.New(), MonthlyCountException: &v}, CapturedAt: now, CapturedZone: "UTC"}, Preview: true})
		return e
	})
	if !errors.Is(err, policya.ErrMonthlyCountConfiguration) {
		t.Fatalf("read committed resolver must fail closed: %v", err)
	}
	resolve := func() (policya.MonthlyCountDecision, error) {
		var out policya.MonthlyCountDecision
		err := db.WithTenantTxOptions(ctx, f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(ctx context.Context, tx pgx.Tx) error {
			var e error
			out, e = (policypg.MonthlyCountResolver{}).ResolveMonthlyCount(ctx, policya.MonthlyCountDecisionRequest{Tx: tx, TenantID: f.tenant, BatchID: uuid.New(), ProviderID: f.provider, PayerID: payer,
				DomainCode: "GENERIC", CurrencyCode: "TRY", PeriodFrom: target, PeriodTo: target.AddDate(0, 1, -1), MemberIDs: []uuid.UUID{one}, Minimum: 50, Maximum: 100,
				Coupled: policya.CoupledBatchPolicyDecision{Count: policya.BatchCountDecision{Active: true}, Eligibility: policya.BatchEligibilityDecision{Active: true, RuleID: uuid.New(), MonthlyCountException: &v}, CapturedAt: now, CapturedZone: "UTC"}, Preview: true})
			return e
		})
		return out, err
	}
	got, err := resolve()
	if err != nil || got.Evaluation.PopulationCount != 2 || got.Evaluation.Applied {
		t.Fatalf("two rows %+v %v", got, err)
	}
	f.h.AdminExec(`UPDATE billing.invoice SET status='CANCELLED' WHERE tenant_id=$1 AND id=$2`, f.tenant, two)
	got, err = resolve()
	if err != nil || got.Evaluation.PopulationCount != 1 || !got.Evaluation.Applied || got.Evaluation.EffectiveMinimum != 1 {
		t.Fatalf("cancel excluded %+v %v", got, err)
	}
	v.Statuses = append(v.Statuses, "CANCELLED")
	got, err = resolve()
	if err != nil || got.Evaluation.PopulationCount != 2 || got.Evaluation.Applied {
		t.Fatalf("cancel included %+v %v", got, err)
	}
}

func TestMonthlyActivatedPolicyPersistsSubmitProof(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.h.AdminExec("UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1", f.tenant)
	var payer uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, "SELECT id FROM directory.tenant_organization WHERE tenant_id=$1 AND relationship_role='PAYER'", f.tenant).Scan(&payer); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec("UPDATE directory.tenant_organization SET valid_period=daterange('2026-01-01',NULL,'[)') WHERE tenant_id=$1 AND id=$2", f.tenant, payer)
	makerID := f.h.CreateActor("monthly-maker-"+uuid.NewString()[:8], "Monthly maker")
	checkerID := f.h.CreateActor("monthly-checker-"+uuid.NewString()[:8], "Monthly checker")
	maker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, makerID), Principal: identity.Principal{ActorID: makerID}}
	checker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, checkerID), Principal: identity.Principal{ActorID: checkerID}}
	repo := policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{})
	policy := policya.NewService(repo)
	proposal, err := policy.SubmitSchedule(ctx, maker, policya.SubmitScheduleCommand{Key: "monthly-count-submit-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = policy.PublishSchedule(ctx, checker, policya.PublishScheduleCommand{ScheduleID: proposal.ScheduleRevisionID, Key: "monthly-count-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"}); err != nil {
		t.Fatal(err)
	}
	countPreview, err := policy.PreviewBatchCountActivation(ctx, checker, policya.BatchCountActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID})
	if err != nil || !countPreview.Ready {
		t.Fatalf("count preview %+v %v", countPreview, err)
	}
	countActivation, err := policy.ActivateBatchCounts(ctx, checker, policya.ActivateBatchCountsCommand{
		BatchCountActivationPreviewInput: policya.BatchCountActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID},
		ReviewFingerprint:                countPreview.ReviewFingerprint, Key: "monthly-count-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	target := time.Date(time.Now().UTC().Year(), time.Now().UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	source := target.AddDate(0, -1, 0)
	sourceEnd := target.AddDate(0, 0, -1)
	targetEnd := target.AddDate(0, 1, -1)
	rule := policya.BatchEligibilityRule{EffectiveFrom: "0001-01-01", Grouping: policya.BatchGroupingNone,
		CarryOvers: []policya.BatchCarryOver{{SourceFrom: source.Format(time.DateOnly), SourceTo: sourceEnd.Format(time.DateOnly),
			TargetFrom: target.Format(time.DateOnly), TargetTo: targetEnd.Format(time.DateOnly)}},
		MonthlyCountException: &policya.MonthlyCountException{
			DefinitionVersion: policya.MonthlyCountDefinitionVersion, DateBasis: "INVOICE_DATE",
			Cohort: "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY", PopulationGrouping: "NONE",
			Statuses:  []string{"SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED", "REJECTED", "SETTLED"},
			CountMode: "INVOICE_ROWS", PopulationTiming: "COMMAND_SNAPSHOT", SourceRelation: "PREVIOUS_CALENDAR_MONTH",
			MemberMode: "ALL_MEMBERS_SOURCE_MONTH", ThresholdExclusive: 1, Waive: "MINIMUM",
		}}
	schema2, definition := 2, policya.MonthlyCountDefinitionVersion
	draft, err := policy.CreateBatchEligibilitySchedule(ctx, maker, policya.CreateBatchEligibilitySchedule{
		Key: "monthly-elig-create-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT", Rules: []policya.BatchEligibilityRule{rule},
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := policy.PublishBatchEligibilitySchedule(ctx, checker, policya.PublishBatchEligibilitySchedule{
		ScheduleID: draft.ScheduleID, Key: "monthly-elig-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition})
	if err != nil {
		t.Fatal(err)
	}
	eligPreview, err := policy.PreviewBatchEligibilityActivation(ctx, checker, pub.PublicationID)
	if err != nil || !eligPreview.Ready {
		t.Fatalf("elig preview %+v %v", eligPreview, err)
	}
	eligActivation, err := policy.ActivateBatchEligibility(ctx, checker, policya.ActivateBatchEligibility{
		ExpectedPublicationID: pub.PublicationID, ReviewFingerprint: eligPreview.ReviewFingerprint,
		AcknowledgementCode: policya.BatchEligibilityAcknowledgement, ReasonCode: "OPERATING_REQUIREMENT", Key: "monthly-elig-activate-" + uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	monthlyPreview, err := policy.PreviewMonthlyCountActivation(ctx, checker, pub.PublicationID)
	if err != nil || !monthlyPreview.Ready {
		t.Fatalf("monthly preview %+v %v", monthlyPreview, err)
	}
	monthlyActivation, err := policy.ActivateMonthlyCount(ctx, checker, policya.ActivateMonthlyCount{
		ExpectedEligibilityPublicationID: pub.PublicationID, ReviewFingerprint: monthlyPreview.ReviewFingerprint,
		AcknowledgementCode: policya.MonthlyCountAcknowledgement, ReasonCode: "OPERATING_REQUIREMENT", Key: "monthly-activate-" + uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	claim := f.approvedClaim(t, strings.ToUpper("MP-CLAIM-"+uuid.NewString()[:8]), "10")
	header := f.header("MP-INV-"+uuid.NewString()[:8], "10")
	header.PayerOrganizationID = &payer
	header.InvoiceDate = source
	rc := f.providerBatchRC()
	invoice, err := f.invoices.CreateInvoice(ctx, rc, header)
	if err != nil {
		t.Fatal(err)
	}
	allocated, err := f.invoices.PutAllocations(ctx, rc, invoice.Invoice.ID, []application.AllocationInput{{ClaimID: claim, AllocatedAmount: "10"}}, invoice.Invoice.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	submittedInvoice, err := f.invoices.SubmitInvoice(ctx, rc, allocated.Invoice.ID, allocated.Invoice.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := f.invoices.CreateBatch(ctx, rc, application.CreateBatchInput{
		ProviderOrganizationID: f.provider, PayerOrganizationID: &payer, PeriodFrom: target, PeriodTo: targetEnd})
	if err != nil {
		t.Fatal(err)
	}
	filled, err := f.invoices.PutBatchInvoices(ctx, rc, batch.Batch.ID, []uuid.UUID{submittedInvoice.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		Claims: billinggw.NewClaims(f.claims), WorkItems: billingpg.NewWorkItems(nil),
		BatchPolicyObserver: policypg.BatchObserver{}, BatchCountPolicyResolver: policypg.BatchCountPolicyResolver{},
		BatchEligibilityResolver: repo, BatchEligibilityRecorder: repo,
		CoupledBatchPolicyResolver: policypg.CoupledBatchPolicyResolver{Repository: repo},
		MonthlyCountResolver:       policypg.MonthlyCountResolver{}, Audit: auditpg.New()})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.SubmitBatch(ctx, rc, filled.Batch.ID, filled.Batch.RowVersion)
	if err != nil || got.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("activated monthly submit %+v %v", got.Batch, err)
	}
	var decisionID uuid.UUID
	var memberCount, witnessCount, populationCount int
	var monthlyID, countID, countScheduleID, eligID, eligPubID, eligScheduleID uuid.UUID
	if err = f.h.Admin.QueryRow(ctx, "SELECT id,selected_member_count,witness_count,population_count,activation_id,count_activation_id,count_schedule_id,eligibility_activation_id,eligibility_publication_id,eligibility_schedule_id FROM platform.health_finance_policy_monthly_count_decision WHERE tenant_id=$1 AND batch_id=$2 AND sealed", f.tenant, batch.Batch.ID).
		Scan(&decisionID, &memberCount, &witnessCount, &populationCount, &monthlyID, &countID, &countScheduleID, &eligID, &eligPubID, &eligScheduleID); err != nil {
		t.Fatal(err)
	}
	if memberCount != 1 || witnessCount != 1 || populationCount != 1 {
		t.Fatalf("proof %s member=%d witness=%d population=%d", decisionID, memberCount, witnessCount, populationCount)
	}
	if monthlyID != monthlyActivation.ActivationID || countID != countActivation.ActivationID || countScheduleID != proposal.ScheduleRevisionID || eligID != eligActivation.ActivationID || eligPubID != pub.PublicationID || eligScheduleID != draft.ScheduleID {
		t.Fatalf("proof family heads do not match activated heads: %s", decisionID)
	}
	var actualMembers, actualWitnesses int
	if err = f.h.Admin.QueryRow(ctx, "SELECT (SELECT count(*) FROM platform.health_finance_policy_monthly_count_member WHERE tenant_id=$1 AND decision_id=$2),(SELECT count(*) FROM platform.health_finance_policy_monthly_count_witness WHERE tenant_id=$1 AND decision_id=$2)", f.tenant, decisionID).Scan(&actualMembers, &actualWitnesses); err != nil {
		t.Fatal(err)
	}
	if actualMembers != memberCount || actualWitnesses != witnessCount {
		t.Fatalf("proof children incomplete: members=%d/%d witnesses=%d/%d", actualMembers, memberCount, actualWitnesses, witnessCount)
	}
}

func TestMonthlyHealthClassCaptureSurvivesReturnAndSourceCorrection(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var payer uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, "SELECT id FROM directory.tenant_organization WHERE tenant_id=$1 AND relationship_role='PAYER'", f.tenant).Scan(&payer); err != nil {
		t.Fatal(err)
	}
	target := time.Date(time.Now().UTC().Year(), time.Now().UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	source := target.AddDate(0, -1, 0)
	claim := f.approvedClaim(t, strings.ToUpper("MC-HC-"+uuid.NewString()[:8]), "10")
	var originalCase, replacementCase uuid.UUID
	insertCase := func(kind string) uuid.UUID {
		var id uuid.UUID
		if err := f.h.Admin.QueryRow(ctx, "INSERT INTO health.health_case (tenant_id,person_id,program_id,enrollment_id,case_type,provider_organization_id) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id",
			f.tenant, f.person, f.program, f.enrollment, kind, f.provider).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	originalCase = insertCase("OUTPATIENT")
	replacementCase = insertCase("CHRONIC")
	f.h.AdminExec("UPDATE claim.claim SET domain_code='HEALTH',case_id=$3,source_type='HEALTH_CASE',source_id=$3 WHERE tenant_id=$1 AND id=$2",
		f.tenant, claim, originalCase)
	header := f.header("MCHC"+strings.ToUpper(uuid.NewString()[:8]), "10")
	header.DomainCode = "HEALTH"
	header.PayerOrganizationID = &payer
	header.InvoiceDate = source
	rc := f.providerBatchRC()
	invoice, err := f.invoices.CreateInvoice(ctx, rc, header)
	if err != nil {
		t.Fatal(err)
	}
	allocated, err := f.invoices.PutAllocations(ctx, rc, invoice.Invoice.ID,
		[]application.AllocationInput{{ClaimID: claim, AllocatedAmount: "10"}}, invoice.Invoice.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := f.invoices.SubmitInvoice(ctx, rc, allocated.Invoice.ID, allocated.Invoice.RowVersion)
	if err != nil {
		t.Fatalf("health submit/capture: %v", err)
	}
	var outcome, capturedClass string
	var capturedLineage []byte
	if err = f.h.Admin.QueryRow(ctx, "SELECT outcome,case_type,lineage FROM claim.invoice_classification_capture WHERE tenant_id=$1 AND invoice_id=$2",
		f.tenant, submitted.Invoice.ID).Scan(&outcome, &capturedClass, &capturedLineage); err != nil {
		t.Fatal(err)
	}
	if outcome != "KNOWN" || capturedClass != "OUTPATIENT" || !strings.Contains(string(capturedLineage), originalCase.String()) {
		t.Fatalf("capture outcome=%s class=%s lineage=%s", outcome, capturedClass, capturedLineage)
	}
	for _, statement := range []string{
		"UPDATE claim.invoice_classification_capture SET case_type='CHRONIC' WHERE tenant_id=$1 AND invoice_id=$2",
		"DELETE FROM claim.invoice_classification_capture WHERE tenant_id=$1 AND invoice_id=$2",
	} {
		if _, e := f.h.Admin.Exec(ctx, statement, f.tenant, submitted.Invoice.ID); e == nil || !strings.Contains(e.Error(), "SQLSTATE 23514") {
			t.Fatalf("immutable saved capture accepted owner mutation or wrong SQLSTATE: %v", e)
		}
	}
	f.returnInvoice(submitted.Invoice.ID)
	f.h.AdminExec("UPDATE claim.claim SET case_id=$3,source_id=$3 WHERE tenant_id=$1 AND id=$2",
		f.tenant, claim, replacementCase)
	err = db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(ctx context.Context, tx pgx.Tx) error {
		var projected []byte
		if e := tx.QueryRow(ctx, "SELECT claim.monthly_invoice_case_classification_json($1,$2,$3)", f.tenant, submitted.Invoice.ID, f.provider).Scan(&projected); e != nil {
			return e
		}
		if !strings.Contains(string(projected), "OUTPATIENT") || strings.Contains(string(projected), "CHRONIC") ||
			strings.Contains(string(projected), originalCase.String()) {
			t.Fatalf("public projection leaked lineage or followed corrected header: %s", projected)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var storedClass string
	if err = f.h.Admin.QueryRow(ctx, "SELECT case_type FROM claim.invoice_classification_capture WHERE tenant_id=$1 AND invoice_id=$2",
		f.tenant, submitted.Invoice.ID).Scan(&storedClass); err != nil {
		t.Fatal(err)
	}
	if storedClass != "OUTPATIENT" {
		t.Fatalf("historical class changed: %s", storedClass)
	}
	replacement := f.header("MCHC"+strings.ToUpper(uuid.NewString()[:8]), "10")
	replacement.DomainCode = "HEALTH"
	replacement.PayerOrganizationID = &payer
	replacement.InvoiceDate = source
	newInvoice, err := f.invoices.CreateInvoice(ctx, rc, replacement)
	if err != nil {
		t.Fatal(err)
	}
	newAllocated, err := f.invoices.PutAllocations(ctx, rc, newInvoice.Invoice.ID,
		[]application.AllocationInput{{ClaimID: claim, AllocatedAmount: "10"}}, newInvoice.Invoice.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	newSubmitted, err := f.invoices.SubmitInvoice(ctx, rc, newAllocated.Invoice.ID, newAllocated.Invoice.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.h.Admin.QueryRow(ctx, "SELECT case_type FROM claim.invoice_classification_capture WHERE tenant_id=$1 AND invoice_id=$2",
		f.tenant, newSubmitted.Invoice.ID).Scan(&storedClass); err != nil {
		t.Fatal(err)
	}
	if storedClass != "CHRONIC" {
		t.Fatalf("replacement did not capture corrected class: %s", storedClass)
	}
	v := policya.MonthlyCountException{DefinitionVersion: policya.MonthlyCountDefinitionVersion, DateBasis: "INVOICE_DATE",
		Cohort: "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY", PopulationGrouping: "HEALTH_CASE_TYPE",
		Statuses:  []string{"SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED", "REJECTED", "SETTLED"},
		CountMode: "INVOICE_ROWS", PopulationTiming: "COMMAND_SNAPSHOT", SourceRelation: "PREVIOUS_CALENDAR_MONTH",
		MemberMode: "ALL_MEMBERS_SOURCE_MONTH", ThresholdExclusive: 2, Waive: "MINIMUM"}
	err = db.WithTenantTxOptions(ctx, f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(ctx context.Context, tx pgx.Tx) error {
		got, e := (policypg.MonthlyCountResolver{}).ResolveMonthlyCount(ctx, policya.MonthlyCountDecisionRequest{
			Tx: tx, TenantID: f.tenant, BatchID: uuid.New(), ProviderID: f.provider, PayerID: payer,
			DomainCode: "HEALTH", CurrencyCode: "TRY", PeriodFrom: target, PeriodTo: target.AddDate(0, 1, -1), MemberIDs: []uuid.UUID{newSubmitted.Invoice.ID}, Minimum: 2, Maximum: 100,
			Coupled: policya.CoupledBatchPolicyDecision{Count: policya.BatchCountDecision{Active: true}, Eligibility: policya.BatchEligibilityDecision{Active: true, RuleID: uuid.New(), MonthlyCountException: &v}, CapturedAt: time.Now().UTC(), CapturedZone: "UTC"}, Preview: true})
		if e != nil {
			return e
		}
		if got.Evaluation.PopulationCount != 1 || !got.Evaluation.Applied || got.Evaluation.EffectiveMinimum != 1 {
			t.Fatalf("grouped replacement population %+v", got.Evaluation)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A legitimate but unclassifiable HEALTH submission is retained as UNKNOWN.
	// It must not make the invoice submit fail or disappear from grouped cohorts.
	unknownClaim := f.approvedClaim(t, strings.ToUpper("MC-UNK-"+uuid.NewString()[:8]), "10")
	unknownHeader := f.header("MCUNK"+strings.ToUpper(uuid.NewString()[:8]), "10")
	unknownHeader.DomainCode = "HEALTH"
	unknownHeader.PayerOrganizationID = &payer
	unknownHeader.InvoiceDate = source
	unknownInvoice, err := f.invoices.CreateInvoice(ctx, rc, unknownHeader)
	if err != nil {
		t.Fatal(err)
	}
	unknownAllocated, err := f.invoices.PutAllocations(ctx, rc, unknownInvoice.Invoice.ID,
		[]application.AllocationInput{{ClaimID: unknownClaim, AllocatedAmount: "10"}}, unknownInvoice.Invoice.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	unknownSubmitted, err := f.invoices.SubmitInvoice(ctx, rc, unknownAllocated.Invoice.ID, unknownAllocated.Invoice.RowVersion)
	if err != nil {
		t.Fatalf("unknown clinical class must not reject legitimate invoice submit: %v", err)
	}
	if err = f.h.Admin.QueryRow(ctx, "SELECT outcome FROM claim.invoice_classification_capture WHERE tenant_id=$1 AND invoice_id=$2",
		f.tenant, unknownSubmitted.Invoice.ID).Scan(&outcome); err != nil {
		t.Fatal(err)
	}
	if outcome != "UNKNOWN" {
		t.Fatalf("unsupported source captured as %s", outcome)
	}
	err = db.WithTenantTxOptions(ctx, f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(ctx context.Context, tx pgx.Tx) error {
		_, e := (policypg.MonthlyCountResolver{}).ResolveMonthlyCount(ctx, policya.MonthlyCountDecisionRequest{
			Tx: tx, TenantID: f.tenant, BatchID: uuid.New(), ProviderID: f.provider, PayerID: payer,
			DomainCode: "HEALTH", CurrencyCode: "TRY", PeriodFrom: target, PeriodTo: target.AddDate(0, 1, -1), MemberIDs: []uuid.UUID{newSubmitted.Invoice.ID}, Minimum: 2, Maximum: 100,
			Coupled: policya.CoupledBatchPolicyDecision{Count: policya.BatchCountDecision{Active: true}, Eligibility: policya.BatchEligibilityDecision{Active: true, RuleID: uuid.New(), MonthlyCountException: &v}, CapturedAt: time.Now().UTC(), CapturedZone: "UTC"}, Preview: true})
		return e
	})
	if !errors.Is(err, policya.ErrMonthlyCountConfiguration) {
		t.Fatalf("unsupported source outside chosen exact class must fail closed: %v", err)
	}
}
