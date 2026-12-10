package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/billing/settings"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policydomain "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
)

func TestFinancePublishedBatchThresholdUsesCommandLocalRevisions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	invoice := f.submittedInvoice(t, "FINANCE-REVIEW-BATCH", map[uuid.UUID]string{
		f.approvedClaim(t, "FINANCE-REVIEW-CLAIM", "500"): "500",
	})
	maker := financePolicyCaller(f, "finance-batch-maker")
	checker := financePolicyCaller(f, "finance-batch-checker")
	policy := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowFinancePolicy{}))
	publish := func(expected uuid.UUID, value string) uuid.UUID {
		t.Helper()
		var entries []policyapp.IntervalInput
		if value != "" {
			content, err := policy.CreateContent(ctx, maker, policyapp.CreateContentCommand{
				Content: policyapp.ContentInput{Key: policydomain.BatchDecisionThreshold, Scope: policydomain.Tenant, Currency: "TRY", Value: value},
				Key:     "finance-batch-review-content-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
			})
			if err != nil {
				t.Fatal(err)
			}
			entries = []policyapp.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-03-20"}}
		}
		proposal, err := policy.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{
			ExpectedHeadID: expected, Entries: entries, Key: "finance-batch-review-submit-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = policy.PublishSchedule(ctx, checker, policyapp.PublishScheduleCommand{
			ScheduleID: proposal.ScheduleRevisionID, ExpectedHeadID: expected,
			Key: "finance-batch-review-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		}); err != nil {
			t.Fatal(err)
		}
		return proposal.ScheduleRevisionID
	}
	initial := publish(uuid.Nil, "")
	tuple := policyapp.FinanceActivationTuple{FieldKey: policydomain.BatchDecisionThreshold, CurrencySelector: "TRY"}
	preview, err := policy.PreviewFinanceActivation(ctx, checker, policyapp.FinanceActivationPreviewInput{FinanceActivationTuple: tuple, ExpectedHeadID: initial})
	if err != nil || !preview.Ready {
		t.Fatalf("threshold parity: %+v %v", preview, err)
	}
	if _, err = policy.ActivateFinanceField(ctx, checker, policyapp.ActivateFinanceFieldCommand{
		FinanceActivationPreviewInput: policyapp.FinanceActivationPreviewInput{FinanceActivationTuple: tuple, ExpectedHeadID: initial},
		ReviewFingerprint:             preview.ReviewFingerprint, Key: "finance-batch-review-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	}); err != nil {
		t.Fatal(err)
	}
	submitRevision := publish(initial, "1000")
	f.setSetting(settings.KeyBatchDecisionThreshold, `null`)
	rc := f.providerBatchRC()
	draft := f.draftBatch(t)
	filled, err := f.invoices.PutBatchInvoices(ctx, rc, draft.Batch.ID, []uuid.UUID{invoice.Invoice.ID}, draft.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := f.invoices.SubmitBatch(ctx, rc, filled.Batch.ID, filled.Batch.RowVersion)
	if err != nil || submitted.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("submit under high published threshold: %+v %v", submitted.Batch, err)
	}
	submitAudit := f.auditDetails(t, submitted.Batch.ID, "batch.submit")
	if len(submitAudit) != 1 || submitAudit[0]["policy_decision_finance_schedule_id"] != submitRevision.String() ||
		submitAudit[0]["policy_decision_finance_value"] != "1000" {
		t.Fatalf("submit authority: %v", submitAudit)
	}
	decideRevision := publish(submitRevision, "100")
	reviewer := f.reviewerRC(f.reviewer)
	reviewed := f.approveAll(t, reviewer, submitted)
	_, err = f.invoices.DecideBatch(ctx, reviewer, reviewed.Batch.ID, reviewed.Batch.RowVersion)
	if !errors.Is(err, application.ErrBatchSecondReviewerRequired) || len(f.auditDetails(t, reviewed.Batch.ID, "batch.decide")) != 0 {
		t.Fatalf("low published threshold must require second reviewer: %v", err)
	}
	decided, err := f.invoices.DecideBatch(ctx, f.reviewerRC(f.approver), reviewed.Batch.ID, reviewed.Batch.RowVersion)
	if err != nil || decided.Batch.Status != domain.BatchDecided {
		t.Fatalf("second reviewer under low threshold: %+v %v", decided.Batch, err)
	}
	decideAudit := f.auditDetails(t, reviewed.Batch.ID, "batch.decide")
	if len(decideAudit) != 1 || decideAudit[0]["policy_decision_finance_schedule_id"] != decideRevision.String() ||
		decideAudit[0]["policy_decision_finance_value"] != "100" {
		t.Fatalf("decide authority: %v", decideAudit)
	}
}

func TestFinancePublishedWindowRechecksDuplicateAtUTCBoundary(t *testing.T) {
	f := newFixture(t) // real finance adapter and reimbursement commands
	ctx := context.Background()
	receipt := f.receipt(t)
	firstRequest := f.reimbursementRequest(t, "2026-03-05")
	first := f.draftReimbursement(t, firstRequest, receipt, "125.50")
	// The exact UTC boundary is controlled independently of PostgreSQL wall time.
	f.h.AdminExec(`UPDATE billing.reimbursement SET created_at=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, first.ID, fixtureNow.AddDate(0, 0, -2))
	var seededAt time.Time
	if err := f.h.Admin.QueryRow(ctx, `SELECT created_at FROM billing.reimbursement WHERE tenant_id=$1 AND id=$2`, f.tenant, first.ID).Scan(&seededAt); err != nil || !seededAt.Equal(fixtureNow.AddDate(0, 0, -2)) {
		t.Fatalf("duplicate boundary seed %v %v", seededAt, err)
	}

	maker := financePolicyCaller(f, "finance-window-maker")
	checker := financePolicyCaller(f, "finance-window-checker")
	policy := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowFinancePolicy{}))
	publish := func(expected uuid.UUID, value string) uuid.UUID {
		t.Helper()
		var entries []policyapp.IntervalInput
		if value != "" {
			content, err := policy.CreateContent(ctx, maker, policyapp.CreateContentCommand{
				Content: policyapp.ContentInput{Key: policydomain.ReimbursementDuplicateWindowDays, Scope: policydomain.Tenant, Value: value},
				Key:     "finance-window-content-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
			})
			if err != nil {
				t.Fatal(err)
			}
			entries = []policyapp.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-03-20"}}
		}
		proposal, err := policy.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{
			ExpectedHeadID: expected, Entries: entries, Key: "finance-window-submit-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = policy.PublishSchedule(ctx, checker, policyapp.PublishScheduleCommand{
			ScheduleID: proposal.ScheduleRevisionID, ExpectedHeadID: expected,
			Key: "finance-window-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		}); err != nil {
			t.Fatal(err)
		}
		return proposal.ScheduleRevisionID
	}
	initial := publish(uuid.Nil, "")
	tuple := policyapp.FinanceActivationTuple{FieldKey: policydomain.ReimbursementDuplicateWindowDays}
	preview, err := policy.PreviewFinanceActivation(ctx, checker, policyapp.FinanceActivationPreviewInput{
		FinanceActivationTuple: tuple, ExpectedHeadID: initial,
	})
	if err != nil || !preview.Ready {
		t.Fatalf("initial window parity: %+v %v", preview, err)
	}
	if _, err = policy.ActivateFinanceField(ctx, checker, policyapp.ActivateFinanceFieldCommand{
		FinanceActivationPreviewInput: policyapp.FinanceActivationPreviewInput{FinanceActivationTuple: tuple, ExpectedHeadID: initial},
		ReviewFingerprint:             preview.ReviewFingerprint, Key: "finance-window-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	}); err != nil {
		t.Fatal(err)
	}
	createRevision := publish(initial, "1")
	if err := f.h.AppTx(f.tenant, func(ctx context.Context, tx pgx.Tx) error {
		decision, err := (policypg.FinancePolicyResolver{}).ResolveFinance(ctx, policyapp.FinanceDecisionRequest{
			Tx: tx, TenantID: f.tenant, FieldKey: policydomain.ReimbursementDuplicateWindowDays,
			Consumer: "reimbursement.create", Now: fixtureNow,
		})
		if err != nil {
			return err
		}
		if !decision.Active || decision.Decision.Value.Integer != 1 || decision.RevisionID != createRevision {
			t.Errorf("published one-day decision: %+v", decision)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	secondRequest := f.reimbursementRequest(t, "2026-03-05")
	second := f.draftReimbursement(t, secondRequest, f.receipt(t), "125.50")
	createdAudit := f.auditFor(t, domain.AggregateReimbursement, second.ID, "reimbursement.create")
	if len(createdAudit) != 1 || createdAudit[0]["policy_decision_finance_schedule_id"] != createRevision.String() ||
		createdAudit[0]["policy_decision_finance_value"] != "1" {
		t.Fatalf("creation selected published one-day window: %v", createdAudit)
	}

	boundaryRevision := publish(createRevision, "2")
	_, err = f.invoices.SubmitReimbursement(ctx, f.memberRC(), f.person, second.ID, second.RowVersion)
	var duplicate *application.DuplicateReimbursementError
	if !errors.As(err, &duplicate) || duplicate.ExistingID != first.ID || duplicate.ByReceipt {
		t.Fatalf("two-day inclusive UTC boundary: %+v %v", duplicate, err)
	}
	if len(f.auditFor(t, domain.AggregateReimbursement, second.ID, "reimbursement.submit")) != 0 ||
		len(f.outboxTypes(t, second.ID)) != 0 {
		t.Fatal("duplicate denial caused effects")
	}
	if stored, err := f.invoices.GetReimbursement(ctx, f.memberRC(), &f.person, second.ID); err != nil || stored.Status != domain.ReimbursementDraft {
		t.Fatalf("duplicate denial changed draft: %+v %v", stored, err)
	}
	if boundaryRevision == createRevision {
		t.Fatal("boundary publication did not advance")
	}
	submitRevision := publish(boundaryRevision, "1")
	submitted, err := f.invoices.SubmitReimbursement(ctx, f.memberRC(), f.person, second.ID, second.RowVersion)
	if err != nil || submitted.Status != domain.ReimbursementSubmitted {
		t.Fatalf("later one-day window submit: %+v %v", submitted, err)
	}
	submittedAudit := f.auditFor(t, domain.AggregateReimbursement, second.ID, "reimbursement.submit")
	if len(submittedAudit) != 1 || submittedAudit[0]["policy_decision_finance_schedule_id"] != submitRevision.String() ||
		submittedAudit[0]["policy_decision_finance_value"] != "1" || submitRevision == createRevision {
		t.Fatalf("submission selected its own published revision: %v", submittedAudit)
	}
}
