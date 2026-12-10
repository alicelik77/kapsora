package application_test

import (
	"context"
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

type fixedFinanceResolver struct {
	values map[string]string
	err    error
	calls  []policyapp.FinanceDecisionRequest
}

type allowFinancePolicy struct{}

func (allowFinancePolicy) CheckTx(context.Context, pgx.Tx, identity.RequestContext, string) error {
	return nil
}

func financePolicyCaller(f *fixture, name string) identity.RequestContext {
	actor := f.h.CreateActor(name+"-"+uuid.NewString()[:8], name)
	membership := f.h.CreateMembership(f.tenant, actor)
	return identity.RequestContext{TenantID: f.tenant, Principal: identity.Principal{ActorID: actor, ActorType: identity.ActorHuman}, MembershipID: membership, StepUpValid: true}
}

type failingFinanceObserver struct{}

func (failingFinanceObserver) ObserveFinance(context.Context, policyapp.FinanceObservation) (policyapp.FinanceComparison, error) {
	return policyapp.FinanceComparison{}, errors.New("synthetic shadow transaction failure")
}

func (r *fixedFinanceResolver) ResolveFinance(_ context.Context, in policyapp.FinanceDecisionRequest) (policyapp.FinanceDecision, error) {
	r.calls = append(r.calls, in)
	if r.err != nil {
		return policyapp.FinanceDecision{}, r.err
	}
	raw, ok := r.values[in.Consumer]
	if !ok {
		return policyapp.FinanceDecision{}, nil
	}
	field, _ := policydomain.Lookup(in.FieldKey)
	value, err := policydomain.ParseValue(field, raw, in.Currency)
	if err != nil {
		return policyapp.FinanceDecision{}, err
	}
	return policyapp.FinanceDecision{Active: true, Consumer: in.Consumer, FieldKey: in.FieldKey,
		Currency: in.Currency, ResourceID: in.ResourceID, PayerID: in.PayerID,
		Decision:     policydomain.Decision{Key: in.FieldKey, Value: value},
		ActivationID: uuid.New(), RevisionID: uuid.New(), BusinessDate: "2026-03-20", TenantZone: "UTC"}, nil
}

func TestFinanceActiveSettlementRetiresOnlyCheckerSettingAndKeepsExactBoundary(t *testing.T) {
	r := &fixedFinanceResolver{values: map[string]string{"settlement.approve": "500"}}
	f := newFixtureWithFinance(t, nil, nil, r, nil)
	f.contractWithTerm(t, 30, domain.MethodBankTransfer)
	_, view := f.openSettlement(t, "FINANCE-STL-1", "FINANCE-CLM-1", "500")
	f.setSetting(settings.KeySettlementCheckerThreshold, `null`)
	approved, err := f.invoices.ApproveSettlement(context.Background(), f.approverRC(f.approver), view.Settlement.ID, view.Settlement.RowVersion)
	if err != nil || approved.Settlement.CheckedBy != nil {
		t.Fatalf("equal threshold approval %+v %v", approved.Settlement, err)
	}
	if len(r.calls) < 1 || r.calls[len(r.calls)-1].FieldKey != policydomain.SettlementCheckerThreshold || !r.calls[len(r.calls)-1].Now.Equal(fixtureNow) {
		t.Fatalf("resolver calls %+v", r.calls)
	}
	detail := f.auditFor(t, domain.AggregateSettlement, view.Settlement.ID, "settlement.approve")
	if len(detail) != 1 || detail[0]["policy_decision_finance_value"] != "500" {
		t.Fatalf("policy audit %v", detail)
	}
}

func TestFinanceActiveSettlementDenialLeavesNoEffect(t *testing.T) {
	r := &fixedFinanceResolver{values: map[string]string{"settlement.approve": "100"}}
	f := newFixtureWithFinance(t, nil, nil, r, nil)
	f.contractWithTerm(t, 30, domain.MethodBankTransfer)
	_, view := f.openSettlement(t, "FINANCE-STL-2", "FINANCE-CLM-2", "500")
	f.setSetting(settings.KeySettlementCheckerThreshold, `null`)
	_, err := f.invoices.ApproveSettlement(context.Background(), f.approverRC(f.approver), view.Settlement.ID, view.Settlement.RowVersion)
	if !errors.Is(err, application.ErrSettlementDeciderCannotApprove) {
		t.Fatalf("checker denial %v", err)
	}
	if stored := f.settlementOf(t, view.Settlement.BatchID); stored.Settlement.Status != domain.SettlementPendingApproval || len(f.auditFor(t, domain.AggregateSettlement, view.Settlement.ID, "settlement.approve")) != 0 {
		t.Fatalf("denial mutated settlement %+v", stored.Settlement)
	}
	r.err = policyapp.ErrFinanceConfiguration
	_, err = f.invoices.ApproveSettlement(context.Background(), f.approverRC(f.reviewer), view.Settlement.ID, view.Settlement.RowVersion)
	if !errors.Is(err, policyapp.ErrFinanceConfiguration) {
		t.Fatalf("configuration denial %v", err)
	}
}

func TestFinanceActiveReimbursementCreateAndSubmitSelectIndependently(t *testing.T) {
	r := &fixedFinanceResolver{values: map[string]string{"reimbursement.create": "30", "reimbursement.submit": "60"}}
	f := newFixtureWithFinance(t, nil, nil, r, nil)
	f.setSetting(settings.KeyReimbursementWindowDays, `null`)
	request := f.reimbursementRequest(t, "2026-03-05")
	draft := f.draftReimbursement(t, request, f.receipt(t), "125.50")
	submitted, err := f.invoices.SubmitReimbursement(context.Background(), f.memberRC(), f.person, draft.ID, draft.RowVersion)
	if err != nil || submitted.Status != domain.ReimbursementSubmitted {
		t.Fatalf("submit %+v %v", submitted, err)
	}
	if len(r.calls) != 2 || r.calls[0].Consumer != "reimbursement.create" || r.calls[0].ResourceID != uuid.Nil || r.calls[1].Consumer != "reimbursement.submit" || r.calls[1].ResourceID != draft.ID {
		t.Fatalf("selections %+v", r.calls)
	}
	for _, action := range []string{"reimbursement.create", "reimbursement.submit"} {
		details := f.auditFor(t, domain.AggregateReimbursement, draft.ID, action)
		if len(details) != 1 || details[0]["policy_decision_finance_authority"] != "health_finance_policy" {
			t.Fatalf("%s audit %v", action, details)
		}
	}
}

func TestFinanceActiveBatchThresholdOverridesRetiredSetting(t *testing.T) {
	r := &fixedFinanceResolver{values: map[string]string{"batch.submit": "100"}}
	f := newFixtureWithFinance(t, nil, policypg.BatchObserver{}, r, nil)
	in := f.submittedInvoice(t, "FINANCE-BATCH-1", map[uuid.UUID]string{f.approvedClaim(t, "FINANCE-BATCH-CLM-1", "500"): "500"})
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	f.setSetting(settings.KeyBatchDecisionThreshold, `null`)
	rc.StepUpValid = false
	_, err = f.invoices.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion)
	if !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("step-up denial %v", err)
	}
	rc.StepUpValid = true
	submitted, err := f.invoices.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion)
	if err != nil || submitted.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("submit %+v %v", submitted.Batch, err)
	}
	detail := f.auditDetails(t, batch.Batch.ID, "batch.submit")
	if len(detail) != 1 || detail[0]["policy_shadow_field_set"] != "batch_min_max_invoices" || detail[0]["policy_decision_finance_value"] != "100" {
		t.Fatalf("mixed audit %v", detail)
	}
}

func TestFinanceActiveBatchDecideUsesOwnSelectedThreshold(t *testing.T) {
	r := &fixedFinanceResolver{values: map[string]string{"batch.decide": "100"}}
	f := newFixtureWithFinance(t, nil, policypg.BatchObserver{}, r, nil)
	in := f.submittedInvoice(t, "FINANCE-BATCH-DECIDE", map[uuid.UUID]string{f.approvedClaim(t, "FINANCE-BATCH-DECIDE-CLM", "500"): "500"})
	batch := f.submittedBatch(t, in.Invoice.ID)
	reviewer := f.reviewerRC(f.reviewer)
	batch = f.approveAll(t, reviewer, batch)
	f.setSetting(settings.KeyBatchDecisionThreshold, `null`)
	_, err := f.invoices.DecideBatch(context.Background(), reviewer, batch.Batch.ID, batch.Batch.RowVersion)
	if !errors.Is(err, application.ErrBatchSecondReviewerRequired) {
		t.Fatalf("same reviewer above active threshold %v", err)
	}
	decided, err := f.invoices.DecideBatch(context.Background(), f.reviewerRC(f.approver), batch.Batch.ID, batch.Batch.RowVersion)
	if err != nil || decided.Batch.Status != domain.BatchDecided {
		t.Fatalf("second reviewer %+v %v", decided.Batch, err)
	}
	detail := f.auditDetails(t, batch.Batch.ID, "batch.decide")
	if len(detail) != 1 || detail[0]["policy_decision_finance_value"] != "100" {
		t.Fatalf("decision audit %v", detail)
	}
	if _, ok := detail[0]["policy_shadow_revision_id"]; ok {
		t.Fatalf("active threshold was shadowed: %v", detail)
	}
}

func TestFinanceBatchBothActivatedSkipsLegacyLoaderAndShadow(t *testing.T) {
	r := &fixedFinanceResolver{values: map[string]string{"batch.submit": "100"}}
	counts := &fixedBatchCountResolver{decision: policyapp.BatchCountDecision{
		Active: true, Minimum: 1, Maximum: 1, ActivationID: uuid.New(), RevisionID: uuid.New(), BusinessDate: "2026-03-17",
	}}
	observer := &recordingBatchObserver{}
	f := newFixtureWithFinanceAndCounts(t, nil, observer, r, nil, counts)
	in := f.submittedInvoice(t, "FINANCE-BATCH-BOTH", map[uuid.UUID]string{f.approvedClaim(t, "FINANCE-BATCH-BOTH-CLM", "100"): "100"})
	rc := f.providerBatchRC()
	batch := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(context.Background(), rc, batch.Batch.ID, []uuid.UUID{in.Invoice.ID}, batch.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	f.setSetting(settings.KeyBatchMinInvoices, `null`)
	f.setSetting(settings.KeyBatchMaxInvoices, `null`)
	f.setSetting(settings.KeyBatchDecisionThreshold, `null`)
	f.setSetting(settings.KeyAllocationTolerance, `null`)
	submitted, err := f.invoices.SubmitBatch(context.Background(), rc, filled.Batch.ID, filled.Batch.RowVersion)
	if err != nil || submitted.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("both active %+v %v", submitted.Batch, err)
	}
	if len(observer.calls) != 0 {
		t.Fatalf("observed fully active fields %+v", observer.calls)
	}
	detail := f.auditDetails(t, batch.Batch.ID, "batch.submit")
	if len(detail) != 1 || detail[0]["policy_decision_finance_value"] != "100" || detail[0]["policy_decision_batch_count_minimum"] != float64(1) {
		t.Fatalf("independent authorities %v", detail)
	}
}

func TestFinancePublishedPolicyControlsActualSettlementCommand(t *testing.T) {
	f := newFixture(t)
	f.contractWithTerm(t, 30, domain.MethodBankTransfer)
	_, view := f.openSettlement(t, "FINANCE-PG-STL", "FINANCE-PG-CLM", "500")
	maker := financePolicyCaller(f, "finance-policy-maker")
	checker := financePolicyCaller(f, "finance-policy-checker")
	svc := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowFinancePolicy{}))
	first, err := svc.SubmitSchedule(context.Background(), maker, policyapp.SubmitScheduleCommand{Key: "finance-pg-first-submit", ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyapp.PublishScheduleCommand{ScheduleID: first.ScheduleRevisionID, Key: "finance-pg-first-publish", ReasonCode: "CORRECT_CONFIGURATION"}); err != nil {
		t.Fatal(err)
	}
	preview, err := svc.PreviewFinanceActivation(context.Background(), checker, policyapp.FinanceActivationPreviewInput{
		FinanceActivationTuple: policyapp.FinanceActivationTuple{FieldKey: policydomain.SettlementCheckerThreshold, CurrencySelector: "TRY"}, ExpectedHeadID: first.ScheduleRevisionID,
	})
	if err != nil || !preview.Ready {
		t.Fatalf("activation preview %+v %v", preview, err)
	}
	if _, err := svc.ActivateFinanceField(context.Background(), checker, policyapp.ActivateFinanceFieldCommand{
		FinanceActivationPreviewInput: policyapp.FinanceActivationPreviewInput{FinanceActivationTuple: preview.FinanceActivationTuple, ExpectedHeadID: first.ScheduleRevisionID},
		ReviewFingerprint:             preview.ReviewFingerprint, Key: "finance-pg-activate", ReasonCode: "OPERATING_REQUIREMENT",
	}); err != nil {
		t.Fatal(err)
	}
	content, err := svc.CreateContent(context.Background(), maker, policyapp.CreateContentCommand{
		Content: policyapp.ContentInput{Key: policydomain.SettlementCheckerThreshold, Scope: policydomain.Tenant, Currency: "TRY", Value: "100"},
		Key:     "finance-pg-content", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.SubmitSchedule(context.Background(), maker, policyapp.SubmitScheduleCommand{
		ExpectedHeadID: first.ScheduleRevisionID, Entries: []policyapp.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-03-01"}},
		Key: "finance-pg-second-submit", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyapp.PublishScheduleCommand{
		ScheduleID: second.ScheduleRevisionID, ExpectedHeadID: first.ScheduleRevisionID,
		Key: "finance-pg-second-publish", ReasonCode: "CORRECT_CONFIGURATION",
	}); err != nil {
		t.Fatal(err)
	}
	f.setSetting(settings.KeySettlementCheckerThreshold, `null`)
	_, err = f.invoices.ApproveSettlement(context.Background(), f.approverRC(f.approver), view.Settlement.ID, view.Settlement.RowVersion)
	if !errors.Is(err, application.ErrSettlementDeciderCannotApprove) {
		t.Fatalf("current published threshold refusal %v", err)
	}
	approved, err := f.invoices.ApproveSettlement(context.Background(), f.approverRC(f.reviewer), view.Settlement.ID, view.Settlement.RowVersion)
	if err != nil || approved.Settlement.CheckedBy == nil {
		t.Fatalf("second approver %+v %v", approved.Settlement, err)
	}
	detail := f.auditFor(t, domain.AggregateSettlement, view.Settlement.ID, "settlement.approve")
	if len(detail) != 1 || detail[0]["policy_decision_finance_value"] != "100" || detail[0]["policy_decision_finance_schedule_id"] != second.ScheduleRevisionID.String() {
		t.Fatalf("PG policy audit %v", detail)
	}
}

func TestFinanceObserverTransactionErrorRollsBackSettlement(t *testing.T) {
	f := newFixtureWithFinance(t, nil, nil, &fixedFinanceResolver{}, failingFinanceObserver{})
	f.contractWithTerm(t, 30, domain.MethodBankTransfer)
	_, view := f.openSettlement(t, "FINANCE-SHADOW-ROLLBACK", "FINANCE-SHADOW-CLM", "500")
	_, err := f.invoices.ApproveSettlement(context.Background(), f.approverRC(f.reviewer), view.Settlement.ID, view.Settlement.RowVersion)
	if err == nil {
		t.Fatal("observer transaction error was ignored")
	}
	stored := f.settlementOf(t, view.Settlement.BatchID)
	if stored.Settlement.Status != domain.SettlementPendingApproval || len(f.auditFor(t, domain.AggregateSettlement, view.Settlement.ID, "settlement.approve")) != 0 || contains(f.outboxTypes(t, view.Settlement.ID), application.SettlementApprovedEvent) {
		t.Fatalf("observer failure committed effects: %+v", stored.Settlement)
	}
}
