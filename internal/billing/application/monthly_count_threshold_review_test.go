package application_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	billinggw "github.com/celikbros/kapsora/internal/billing/infrastructure/gateway"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	policya "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policyd "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
)

type monthlyCountEpochPause struct {
	inner   policya.CoupledBatchPolicyResolver
	reached chan error
	release chan struct{}
	once    sync.Once
}

func (p *monthlyCountEpochPause) ResolveCoupledBatchPolicy(ctx context.Context, in policya.CoupledBatchPolicyRequest) (policya.CoupledBatchPolicyDecision, error) {
	out, err := p.inner.ResolveCoupledBatchPolicy(ctx, in)
	p.once.Do(func() {
		p.reached <- err
		if err == nil {
			<-p.release
		}
	})
	return out, err
}

// The waiver's 50-row threshold is evaluated against actual source invoices,
// not the single invoice selected into either target batch.
func TestMonthlyCountReviewActualSourceRowsAt49And50(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.h.AdminExec(`UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1`, f.tenant)
	var payer uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT id FROM directory.tenant_organization WHERE tenant_id=$1 AND relationship_role='PAYER'`, f.tenant).Scan(&payer); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`UPDATE directory.tenant_organization SET valid_period=daterange('2026-01-01',NULL,'[)') WHERE tenant_id=$1 AND id=$2`, f.tenant, payer)
	target := time.Date(time.Now().UTC().Year(), time.Now().UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	source := target.AddDate(0, -1, 0)
	sourceEnd := target.AddDate(0, 0, -1)
	targetEnd := target.AddDate(0, 1, -1)
	makerID := f.h.CreateActor("monthly-49-maker-"+uuid.NewString()[:8], "Monthly 49 maker")
	checkerID := f.h.CreateActor("monthly-49-checker-"+uuid.NewString()[:8], "Monthly 49 checker")
	maker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, makerID), Principal: identity.Principal{ActorID: makerID}}
	checker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, checkerID), Principal: identity.Principal{ActorID: checkerID}}
	repo := policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{})
	policy := policya.NewService(repo)
	initial, err := policy.SubmitSchedule(ctx, maker, policya.SubmitScheduleCommand{Key: "monthly-49-initial-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = policy.PublishSchedule(ctx, checker, policya.PublishScheduleCommand{ScheduleID: initial.ScheduleRevisionID, Key: "monthly-49-initial-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"}); err != nil {
		t.Fatal(err)
	}
	countPreview, err := policy.PreviewBatchCountActivation(ctx, checker, policya.BatchCountActivationPreviewInput{ExpectedHeadID: initial.ScheduleRevisionID})
	if err != nil || !countPreview.Ready {
		t.Fatalf("count activation preview %+v %v", countPreview, err)
	}
	if _, err = policy.ActivateBatchCounts(ctx, checker, policya.ActivateBatchCountsCommand{
		BatchCountActivationPreviewInput: policya.BatchCountActivationPreviewInput{ExpectedHeadID: initial.ScheduleRevisionID},
		ReviewFingerprint:                countPreview.ReviewFingerprint, Key: "monthly-49-count-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	}); err != nil {
		t.Fatal(err)
	}
	minContent, err := policy.CreateContent(ctx, maker, policya.CreateContentCommand{
		Content: policya.ContentInput{Key: policyd.BatchMinInvoices, Scope: policyd.Tenant, Value: "50"},
		Key:     "monthly-49-min-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	maxContent, err := policy.CreateContent(ctx, maker, policya.CreateContentCommand{
		Content: policya.ContentInput{Key: policyd.BatchMaxInvoices, Scope: policyd.Tenant, Value: "100"},
		Key:     "monthly-49-max-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	countSchedule, err := policy.SubmitSchedule(ctx, maker, policya.SubmitScheduleCommand{
		ExpectedHeadID: initial.ScheduleRevisionID,
		Entries: []policya.IntervalInput{
			{ContentVersionID: minContent.ContentVersionID, From: "0001-01-01"},
			{ContentVersionID: maxContent.ContentVersionID, From: "0001-01-01"},
		}, Key: "monthly-49-count-schedule-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = policy.PublishSchedule(ctx, checker, policya.PublishScheduleCommand{
		ScheduleID: countSchedule.ScheduleRevisionID, ExpectedHeadID: initial.ScheduleRevisionID,
		Key: "monthly-49-count-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	}); err != nil {
		t.Fatal(err)
	}
	rule := policya.BatchEligibilityRule{
		EffectiveFrom: "0001-01-01", Grouping: policya.BatchGroupingNone,
		CarryOvers: []policya.BatchCarryOver{{SourceFrom: source.Format(time.DateOnly), SourceTo: sourceEnd.Format(time.DateOnly),
			TargetFrom: target.Format(time.DateOnly), TargetTo: targetEnd.Format(time.DateOnly)}},
		MonthlyCountException: &policya.MonthlyCountException{
			DefinitionVersion: policya.MonthlyCountDefinitionVersion, DateBasis: "INVOICE_DATE",
			Cohort: "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY", PopulationGrouping: "NONE",
			Statuses:  []string{"SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED", "REJECTED", "SETTLED"},
			CountMode: "INVOICE_ROWS", PopulationTiming: "COMMAND_SNAPSHOT", SourceRelation: "PREVIOUS_CALENDAR_MONTH",
			MemberMode: "ALL_MEMBERS_SOURCE_MONTH", ThresholdExclusive: 50, Waive: "MINIMUM",
		},
	}
	schema2 := 2
	definition := policya.MonthlyCountDefinitionVersion
	eligibilityDraft, err := policy.CreateBatchEligibilitySchedule(ctx, maker, policya.CreateBatchEligibilitySchedule{
		Key: "monthly-49-elig-create-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT", Rules: []policya.BatchEligibilityRule{rule},
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition,
	})
	if err != nil {
		t.Fatal(err)
	}
	eligibilityPub, err := policy.PublishBatchEligibilitySchedule(ctx, checker, policya.PublishBatchEligibilitySchedule{
		ScheduleID: eligibilityDraft.ScheduleID, Key: "monthly-49-elig-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition,
	})
	if err != nil {
		t.Fatal(err)
	}
	eligibilityPreview, err := policy.PreviewBatchEligibilityActivation(ctx, checker, eligibilityPub.PublicationID)
	if err != nil || !eligibilityPreview.Ready {
		t.Fatalf("eligibility preview %+v %v", eligibilityPreview, err)
	}
	if _, err = policy.ActivateBatchEligibility(ctx, checker, policya.ActivateBatchEligibility{
		ExpectedPublicationID: eligibilityPub.PublicationID, ReviewFingerprint: eligibilityPreview.ReviewFingerprint,
		AcknowledgementCode: policya.BatchEligibilityAcknowledgement, ReasonCode: "OPERATING_REQUIREMENT", Key: "monthly-49-elig-activate-" + uuid.NewString(),
	}); err != nil {
		t.Fatal(err)
	}
	monthlyPreview, err := policy.PreviewMonthlyCountActivation(ctx, checker, eligibilityPub.PublicationID)
	if err != nil || !monthlyPreview.Ready {
		t.Fatalf("monthly activation preview %+v %v", monthlyPreview, err)
	}
	if _, err = policy.ActivateMonthlyCount(ctx, checker, policya.ActivateMonthlyCount{
		ExpectedEligibilityPublicationID: eligibilityPub.PublicationID, ReviewFingerprint: monthlyPreview.ReviewFingerprint,
		AcknowledgementCode: policya.MonthlyCountAcknowledgement, ReasonCode: "OPERATING_REQUIREMENT", Key: "monthly-49-activate-" + uuid.NewString(),
	}); err != nil {
		t.Fatal(err)
	}
	pause := &monthlyCountEpochPause{inner: policypg.CoupledBatchPolicyResolver{Repository: repo}, reached: make(chan error, 1), release: make(chan struct{})}
	defer func() {
		select {
		case <-pause.release:
		default:
			close(pause.release)
		}
	}()
	service, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		Claims: billinggw.NewClaims(f.claims), WorkItems: billingpg.NewWorkItems(nil),
		BatchPolicyObserver: policypg.BatchObserver{}, BatchCountPolicyResolver: policypg.BatchCountPolicyResolver{},
		BatchEligibilityResolver: repo, BatchEligibilityRecorder: repo,
		CoupledBatchPolicyResolver: pause,
		MonthlyCountResolver:       policypg.MonthlyCountResolver{}, Audit: auditpg.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rc := f.providerBatchRC()
	createSourceInvoice := func(n int) uuid.UUID {
		t.Helper()
		ref := strings.ToUpper(fmt.Sprintf("MC49-C-%02d-%s", n, uuid.NewString()[:8]))
		claim := f.approvedClaim(t, ref, "10")
		header := f.header(strings.ToUpper(fmt.Sprintf("MC49-I-%02d-%s", n, uuid.NewString()[:8])), "10")
		header.PayerOrganizationID = &payer
		header.InvoiceDate = source
		invoice, e := f.invoices.CreateInvoice(ctx, rc, header)
		if e != nil {
			t.Fatal(e)
		}
		allocated, e := f.invoices.PutAllocations(ctx, rc, invoice.Invoice.ID, []application.AllocationInput{{ClaimID: claim, AllocatedAmount: "10"}}, invoice.Invoice.RowVersion)
		if e != nil {
			t.Fatal(e)
		}
		submitted, e := f.invoices.SubmitInvoice(ctx, rc, allocated.Invoice.ID, allocated.Invoice.RowVersion)
		if e != nil {
			t.Fatal(e)
		}
		return submitted.Invoice.ID
	}
	ids := make([]uuid.UUID, 0, 50)
	for n := 0; n < 49; n++ {
		ids = append(ids, createSourceInvoice(n))
	}
	makeBatch := func(members []uuid.UUID) (uuid.UUID, int64) {
		t.Helper()
		batch, e := f.invoices.CreateBatch(ctx, rc, application.CreateBatchInput{
			ProviderOrganizationID: f.provider, PayerOrganizationID: &payer, PeriodFrom: target, PeriodTo: targetEnd,
		})
		if e != nil {
			t.Fatal(e)
		}
		filled, e := f.invoices.PutBatchInvoices(ctx, rc, batch.Batch.ID, members, batch.Batch.RowVersion)
		if e != nil {
			t.Fatal(e)
		}
		return filled.Batch.ID, filled.Batch.RowVersion
	}
	firstBatch, firstVersion := makeBatch([]uuid.UUID{ids[0]})
	preview49, previewErr := policy.PreviewMonthlyCount(ctx, checker, firstBatch)
	if previewErr != nil {
		t.Fatalf("49-row factual preview: %v", previewErr)
	}
	if !preview49.Applied || preview49.PopulationCount != 49 || preview49.OriginalMinimum != 50 || preview49.OriginalMaximum != 100 || preview49.EffectiveMinimum != 1 {
		t.Fatalf("49-row factual preview: %+v", preview49)
	}
	firstDone := make(chan error, 1)
	go func() {
		first, e := service.SubmitBatch(ctx, rc, firstBatch, firstVersion)
		if e == nil && first.Batch.Status != domain.BatchSubmitted {
			e = fmt.Errorf("batch status %s", first.Batch.Status)
		}
		firstDone <- e
	}()
	select {
	case e := <-pause.reached:
		if e != nil {
			t.Fatalf("coupled epoch resolution: %v", e)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("coupled epoch was not reached")
	}
	// An unrelated source invoice changes after the epoch was read but before
	// population and witnesses are queried. The persisted proof must retain the
	// pre-update row visible in the SubmitBatch transaction's RR snapshot.
	f.h.AdminExec(`UPDATE billing.invoice SET status='SETTLED' WHERE tenant_id=$1 AND id=$2`, f.tenant, ids[48])
	close(pause.release)
	if err := <-firstDone; err != nil {
		t.Fatalf("49 source rows should waive min 50: %v", err)
	}
	var population, selected, witnesses, actualMembers, actualWitnesses int
	var kind string
	if err = f.h.Admin.QueryRow(ctx, `SELECT d.population_count,d.selected_member_count,d.witness_count,d.witness_kind,
	 (SELECT count(*) FROM platform.health_finance_policy_monthly_count_member m WHERE m.tenant_id=d.tenant_id AND m.decision_id=d.id),
	 (SELECT count(*) FROM platform.health_finance_policy_monthly_count_witness w WHERE w.tenant_id=d.tenant_id AND w.decision_id=d.id)
	 FROM platform.health_finance_policy_monthly_count_decision d WHERE d.tenant_id=$1 AND d.batch_id=$2 AND d.sealed`, f.tenant, firstBatch).
		Scan(&population, &selected, &witnesses, &kind, &actualMembers, &actualWitnesses); err != nil {
		t.Fatal(err)
	}
	if population != 49 || selected != 1 || witnesses != 49 || actualMembers != 1 || actualWitnesses != 49 || kind != "COMPLETE" {
		t.Fatalf("49-row COMPLETE proof: population=%d selected=%d witnesses=%d actualMembers=%d actualWitnesses=%d kind=%s",
			population, selected, witnesses, actualMembers, actualWitnesses, kind)
	}
	var witnessedStatus, currentStatus string
	if err = f.h.Admin.QueryRow(ctx, `SELECT status FROM platform.health_finance_policy_monthly_count_witness WHERE tenant_id=$1 AND decision_id=(SELECT id FROM platform.health_finance_policy_monthly_count_decision WHERE tenant_id=$1 AND batch_id=$2) AND invoice_id=$3`, f.tenant, firstBatch, ids[48]).Scan(&witnessedStatus); err != nil {
		t.Fatal(err)
	}
	if err = f.h.Admin.QueryRow(ctx, `SELECT status FROM billing.invoice WHERE tenant_id=$1 AND id=$2`, f.tenant, ids[48]).Scan(&currentStatus); err != nil {
		t.Fatal(err)
	}
	if witnessedStatus != "SUBMITTED" || currentStatus != "SETTLED" {
		t.Fatalf("RR witness mixed snapshots: witnessed=%s current=%s", witnessedStatus, currentStatus)
	}
	ids = append(ids, createSourceInvoice(49))
	secondBatch, secondVersion := makeBatch([]uuid.UUID{ids[1]})
	_, err = service.SubmitBatch(ctx, rc, secondBatch, secondVersion)
	var size *application.BatchSizeError
	if !errors.As(err, &size) || size.Count != 1 || size.Min != 50 || size.Max != 100 {
		t.Fatalf("50 source rows must restore regular min 50/max 100: size=%+v err=%v", size, err)
	}
	var status string
	var decisions int
	if err = f.h.Admin.QueryRow(ctx, `SELECT status FROM billing.batch WHERE tenant_id=$1 AND id=$2`, f.tenant, secondBatch).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err = f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_monthly_count_decision WHERE tenant_id=$1 AND batch_id=$2`, f.tenant, secondBatch).Scan(&decisions); err != nil {
		t.Fatal(err)
	}
	if status != "DRAFT" || decisions != 0 {
		t.Fatalf("rejected 50-row submit left effects: batch=%s decisions=%d", status, decisions)
	}
	// The rejected draft still holds invoice 1; invoice 48 is now SETTLED.
	// Three additional source invoices leave 50 distinct SUBMITTED members.
	ids = append(ids, createSourceInvoice(50), createSourceInvoice(51), createSourceInvoice(52))
	thirdMembers := append(append([]uuid.UUID{}, ids[2:48]...), ids[49:]...)
	thirdBatch, thirdVersion := makeBatch(thirdMembers)
	third, err := service.SubmitBatch(ctx, rc, thirdBatch, thirdVersion)
	if err != nil || third.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("53 source rows and 50 members should submit normally: %+v %v", third.Batch, err)
	}
	if err = f.h.Admin.QueryRow(ctx, `SELECT d.population_count,d.selected_member_count,d.witness_count,d.witness_kind,
	 (SELECT count(*) FROM platform.health_finance_policy_monthly_count_member m WHERE m.tenant_id=d.tenant_id AND m.decision_id=d.id),
	 (SELECT count(*) FROM platform.health_finance_policy_monthly_count_witness w WHERE w.tenant_id=d.tenant_id AND w.decision_id=d.id)
	 FROM platform.health_finance_policy_monthly_count_decision d WHERE d.tenant_id=$1 AND d.batch_id=$2 AND d.sealed`, f.tenant, thirdBatch).
		Scan(&population, &selected, &witnesses, &kind, &actualMembers, &actualWitnesses); err != nil {
		t.Fatal(err)
	}
	if population != 53 || selected != 50 || witnesses != 50 || actualMembers != 50 || actualWitnesses != 50 || kind != "THRESHOLD" {
		t.Fatalf("53-row THRESHOLD proof: population=%d selected=%d witnesses=%d actualMembers=%d actualWitnesses=%d kind=%s",
			population, selected, witnesses, actualMembers, actualWitnesses, kind)
	}
}

// Monthly capture must not make an inactive legacy batch depend on a valid
// tenant time zone; only an active monthly rule needs the new civil-time fact.
func TestMonthlyCountReviewInactiveLegacyIgnoresInvalidZone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Invalid/Legacy' WHERE id=$1`, f.tenant)
	var payer uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT id FROM directory.tenant_organization WHERE tenant_id=$1 AND relationship_role='PAYER'`, f.tenant).Scan(&payer); err != nil {
		t.Fatal(err)
	}
	rc := f.providerBatchRC()
	claim := f.approvedClaim(t, "MC-LEGACY-CLAIM-"+strings.ToUpper(uuid.NewString()[:8]), "10")
	header := f.header("MC-LEGACY-INVOICE-"+strings.ToUpper(uuid.NewString()[:8]), "10")
	header.PayerOrganizationID = &payer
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
	day, _ := time.Parse(time.DateOnly, invoiceDay)
	from := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	batch, err := f.invoices.CreateBatch(ctx, rc, application.CreateBatchInput{
		ProviderOrganizationID: f.provider, PayerOrganizationID: &payer, PeriodFrom: from, PeriodTo: from.AddDate(0, 1, -1),
	})
	if err != nil {
		t.Fatal(err)
	}
	filled, err := f.invoices.PutBatchInvoices(ctx, rc, batch.Batch.ID, []uuid.UUID{submitted.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	repo := policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{})
	service, err := application.New(application.Deps{
		Pool: f.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		Claims: billinggw.NewClaims(f.claims), WorkItems: billingpg.NewWorkItems(nil),
		BatchPolicyObserver: policypg.BatchObserver{}, BatchCountPolicyResolver: policypg.BatchCountPolicyResolver{},
		BatchEligibilityResolver: repo, BatchEligibilityRecorder: repo,
		CoupledBatchPolicyResolver: policypg.CoupledBatchPolicyResolver{Repository: repo},
		MonthlyCountResolver:       policypg.MonthlyCountResolver{}, Audit: auditpg.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.SubmitBatch(ctx, rc, filled.Batch.ID, filled.Batch.RowVersion)
	if err != nil || got.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("inactive legacy submit with invalid tenant zone: %+v %v", got.Batch, err)
	}
}
