package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/billing/settings"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policydomain "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestBatchPolicyReviewPublishedRevisionsOnlyObserveLegacyCommands(t *testing.T) {
	f := newFixtureWithObservers(t, nil, policypg.BatchObserver{})
	ctx := context.Background()
	makerID := f.h.CreateActor("batch-review-policy-maker-"+uuid.NewString()[:8], "Policy maker")
	checkerID := f.h.CreateActor("batch-review-policy-checker-"+uuid.NewString()[:8], "Policy checker")
	maker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, makerID), Principal: identity.Principal{ActorID: makerID}}
	checker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, checkerID), Principal: identity.Principal{ActorID: checkerID}}
	policy := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{}))
	content := func(key policydomain.Key, value, suffix string) uuid.UUID {
		t.Helper()
		input := policyapp.ContentInput{Key: key, Scope: policydomain.Tenant, Value: value}
		if key == policydomain.BatchDecisionThreshold {
			input.Currency = "TRY"
		}
		created, err := policy.CreateContent(ctx, maker, policyapp.CreateContentCommand{
			Content: input, Key: "batch-review-content-" + suffix, ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatal(err)
		}
		return created.ContentVersionID
	}
	publish := func(expected uuid.UUID, entries []policyapp.IntervalInput, suffix string) uuid.UUID {
		t.Helper()
		submitted, err := policy.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{
			ExpectedHeadID: expected, Entries: entries, Key: "batch-review-submit-" + suffix,
			ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := policy.PublishSchedule(ctx, checker, policyapp.PublishScheduleCommand{
			ScheduleID: submitted.ScheduleRevisionID, ExpectedHeadID: expected,
			Key: "batch-review-publish-" + suffix, ReasonCode: "CORRECT_CONFIGURATION",
		}); err != nil {
			t.Fatal(err)
		}
		return submitted.ScheduleRevisionID
	}
	first := publish(uuid.Nil, []policyapp.IntervalInput{
		{ContentVersionID: content(policydomain.BatchMinInvoices, "2", "min"), From: "2026-03-01"},
		{ContentVersionID: content(policydomain.BatchDecisionThreshold, "100", "first-threshold"), From: "2026-03-20"},
	}, "first")

	invoice := f.submittedInvoice(t, "BATCH-POLICY-REVIEW-01", map[uuid.UUID]string{
		f.approvedClaim(t, "BATCH-POLICY-CLAIM-01", "500"): "500",
	})
	submitted := f.submittedBatch(t, invoice.Invoice.ID)
	assertBatchReviewAudit(t, f, submitted.Batch.ID, "batch.submit", first, map[string]any{
		"policy_shadow_count_day":                 "2026-03-01",
		"policy_shadow_command_day":               "2026-03-20",
		"policy_shadow_policy_count_accepted":     false,
		"policy_shadow_actual_count_accepted":     true,
		"policy_shadow_policy_threshold_exceeded": true,
		"policy_shadow_actual_threshold_exceeded": false,
	})

	second := publish(first, []policyapp.IntervalInput{
		{ContentVersionID: content(policydomain.BatchDecisionThreshold, "1", "second-threshold"), From: "2026-03-20"},
	}, "second")
	reviewer := f.reviewerRC(f.reviewer)
	reviewed := f.review(t, reviewer, submitted, invoice.Invoice.ID, application.ReviewBatchInvoiceInput{
		Decision: domain.DecisionReject, ReasonCode: "NOT_COVERED",
	})
	decided, err := f.invoices.DecideBatch(ctx, reviewer, reviewed.Batch.ID, reviewed.Batch.RowVersion)
	if err != nil {
		t.Fatalf("legacy decide with approved zero: %v", err)
	}
	assertBatchReviewAudit(t, f, decided.Batch.ID, "batch.decide", second, map[string]any{
		"policy_shadow_command_day":               "2026-03-20",
		"policy_shadow_policy_threshold_exceeded": false,
		"policy_shadow_actual_threshold_exceeded": false,
	})

	// A policy default of one cannot rescue the legacy loader's configured minimum of two.
	f.setSetting(settings.KeyBatchMinInvoices, `"2"`)
	other := f.submittedInvoice(t, "BATCH-POLICY-REVIEW-02", map[uuid.UUID]string{
		f.approvedClaim(t, "BATCH-POLICY-CLAIM-02", "50"): "50",
	})
	draft := f.draftBatch(t)
	rc := f.providerBatchRC()
	filled, err := f.invoices.PutBatchInvoices(ctx, rc, draft.Batch.ID, []uuid.UUID{other.Invoice.ID}, draft.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.invoices.SubmitBatch(ctx, rc, filled.Batch.ID, filled.Batch.RowVersion)
	var size *application.BatchSizeError
	if !errors.As(err, &size) {
		t.Fatalf("looser policy rescued legacy size gate: %v", err)
	}
	if rows := f.auditDetails(t, filled.Batch.ID, "batch.submit"); len(rows) != 0 {
		t.Fatalf("denied batch was observed: %v", rows)
	}
}

func assertBatchReviewAudit(t *testing.T, f *fixture, id uuid.UUID, action string, revision uuid.UUID, expected map[string]any) {
	t.Helper()
	rows := f.auditDetails(t, id, action)
	if len(rows) != 1 {
		t.Fatalf("%s audit rows: %d", action, len(rows))
	}
	detail := rows[0]
	if detail["policy_shadow_status"] != "compared" || detail["policy_shadow_consumer"] != action ||
		detail["policy_shadow_revision_id"] != revision.String() {
		t.Fatalf("%s shadow evidence: %v", action, detail)
	}
	for key, value := range expected {
		if detail[key] != value {
			t.Fatalf("%s %s = %v, want %v", action, key, detail[key], value)
		}
	}
	if action == "batch.decide" {
		for _, key := range []string{"policy_shadow_count_day", "policy_shadow_policy_count_accepted", "policy_shadow_batch_min_invoices_value"} {
			if _, ok := detail[key]; ok {
				t.Fatalf("decide contains count evidence %s", key)
			}
		}
	}
}
