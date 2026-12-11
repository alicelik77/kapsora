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

func TestBatchCountPublishedPolicyGatesRealSubmitAndPreservesThreshold(t *testing.T) {
	f := newFixture(t) // production PostgreSQL count resolver and batch observer
	f.createReviewQueue(t)
	ctx := context.Background()
	f.setSetting(settings.KeyBatchDecisionThreshold, `"200"`)
	makerID := f.h.CreateActor("count-policy-maker-"+uuid.NewString()[:8], "Policy maker")
	checkerID := f.h.CreateActor("count-policy-checker-"+uuid.NewString()[:8], "Policy checker")
	maker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, makerID), Principal: identity.Principal{ActorID: makerID}}
	checker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, checkerID), Principal: identity.Principal{ActorID: checkerID}}
	policy := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{}))
	publish := func(expected uuid.UUID, entries []policyapp.IntervalInput) uuid.UUID {
		t.Helper()
		proposal, err := policy.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{
			ExpectedHeadID: expected, Entries: entries, Key: "count-command-submit-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = policy.PublishSchedule(ctx, checker, policyapp.PublishScheduleCommand{
			ScheduleID: proposal.ScheduleRevisionID, ExpectedHeadID: expected, Key: "count-command-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		}); err != nil {
			t.Fatal(err)
		}
		return proposal.ScheduleRevisionID
	}
	initial := publish(uuid.Nil, nil)
	preview, err := policy.PreviewBatchCountActivation(ctx, checker, policyapp.BatchCountActivationPreviewInput{ExpectedHeadID: initial})
	if err != nil || !preview.Ready || !preview.CountPredicateParityProven {
		t.Fatalf("initial parity: %+v %v", preview, err)
	}
	activation, err := policy.ActivateBatchCounts(ctx, checker, policyapp.ActivateBatchCountsCommand{
		BatchCountActivationPreviewInput: policyapp.BatchCountActivationPreviewInput{ExpectedHeadID: initial},
		ReviewFingerprint:                preview.ReviewFingerprint, Key: "count-command-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	countContent := func(key policydomain.Key) uuid.UUID {
		t.Helper()
		created, err := policy.CreateContent(ctx, maker, policyapp.CreateContentCommand{
			Content: policyapp.ContentInput{Key: key, Scope: policydomain.Tenant, Value: "2"},
			Key:     "count-command-content-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatal(err)
		}
		return created.ContentVersionID
	}
	minimumContent := countContent(policydomain.BatchMinInvoices)
	maximumContent := countContent(policydomain.BatchMaxInvoices)
	revision := publish(initial, []policyapp.IntervalInput{
		{ContentVersionID: minimumContent, From: "2026-03-01"},
		{ContentVersionID: maximumContent, From: "2026-03-01"},
	})
	invoice1 := f.submittedInvoice(t, "COUNT-POLICY-REAL-01", map[uuid.UUID]string{
		f.approvedClaim(t, "COUNT-POLICY-CLAIM-01", "100"): "100",
	})
	invoice2 := f.submittedInvoice(t, "COUNT-POLICY-REAL-02", map[uuid.UUID]string{
		f.approvedClaim(t, "COUNT-POLICY-CLAIM-02", "100"): "100",
	})
	rc := f.providerBatchRC()
	denied := f.draftBatch(t)
	denied, err = f.invoices.PutBatchInvoices(ctx, rc, denied.Batch.ID, []uuid.UUID{invoice1.Invoice.ID}, denied.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.invoices.SubmitBatch(ctx, rc, denied.Batch.ID, denied.Batch.RowVersion)
	var size *application.BatchSizeError
	if !errors.As(err, &size) || size.Count != 1 || size.Min != 2 || size.Max != 2 {
		t.Fatalf("published count denial: %+v %v", size, err)
	}
	stored, err := f.invoices.GetBatch(ctx, rc, denied.Batch.ID)
	if err != nil || stored.Batch.Status != domain.BatchDraft || f.invoiceStatus(t, invoice1.Invoice.ID) != domain.StatusSubmitted ||
		len(f.auditDetails(t, denied.Batch.ID, "batch.submit")) != 0 || len(f.outboxTypes(t, denied.Batch.ID)) != 0 {
		t.Fatalf("denied count caused effects: %+v %v", stored.Batch, err)
	}
	if _, found := f.batchWorkItem(t, denied.Batch.ID); found {
		t.Fatal("denied count raised work item")
	}
	allowed, err := f.invoices.PutBatchInvoices(ctx, rc, denied.Batch.ID, []uuid.UUID{invoice1.Invoice.ID, invoice2.Invoice.ID}, denied.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	// Total equals the still-legacy threshold, so no fresh step-up is required.
	submitted, err := f.invoices.SubmitBatch(ctx, rc, allowed.Batch.ID, allowed.Batch.RowVersion)
	if err != nil || submitted.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("inclusive count/threshold edge: %+v %v", submitted.Batch, err)
	}
	details := f.auditDetails(t, allowed.Batch.ID, "batch.submit")
	if len(details) != 1 {
		t.Fatalf("success audit count: %v", details)
	}
	detail := details[0]
	for key, want := range map[string]any{
		"policy_decision_batch_count_authority":      "policy",
		"policy_decision_batch_count_activation_id":  activation.ActivationID.String(),
		"policy_decision_batch_count_revision_id":    revision.String(),
		"policy_decision_batch_count_business_date":  "2026-03-01",
		"policy_decision_batch_count_minimum":        float64(2),
		"policy_decision_batch_count_maximum":        float64(2),
		"policy_decision_batch_count_minimum_origin": "configured",
		"policy_decision_batch_count_maximum_origin": "configured",
		"policy_decision_batch_count_minimum_scope":  string(policydomain.Tenant),
		"policy_decision_batch_count_maximum_scope":  string(policydomain.Tenant),
		"policy_shadow_field_set":                    "batch_decision_threshold",
	} {
		if detail[key] != want {
			t.Errorf("audit %s = %v, want %v", key, detail[key], want)
		}
	}
	for _, key := range []string{"policy_shadow_count_day", "policy_shadow_count_acceptance_equal", "policy_shadow_fields_equal"} {
		if _, exists := detail[key]; exists {
			t.Errorf("mixed authority audit contains retired count claim %s", key)
		}
	}

	invoice3 := f.submittedInvoice(t, "COUNT-POLICY-REAL-03", map[uuid.UUID]string{
		f.approvedClaim(t, "COUNT-POLICY-CLAIM-03", "100"): "100",
	})
	invoice4 := f.submittedInvoice(t, "COUNT-POLICY-REAL-04", map[uuid.UUID]string{
		f.approvedClaim(t, "COUNT-POLICY-CLAIM-04", "101"): "101",
	})
	above := f.draftBatch(t)
	above, err = f.invoices.PutBatchInvoices(ctx, rc, above.Batch.ID, []uuid.UUID{invoice3.Invoice.ID, invoice4.Invoice.ID}, above.Batch.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.invoices.SubmitBatch(ctx, rc, above.Batch.ID, above.Batch.RowVersion); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("above legacy threshold without step-up: %v", err)
	}
	if len(f.auditDetails(t, above.Batch.ID, "batch.submit")) != 0 || len(f.outboxTypes(t, above.Batch.ID)) != 0 {
		t.Fatal("step-up denial caused batch effects")
	}
	rc.StepUpValid = true
	if submitted, err = f.invoices.SubmitBatch(ctx, rc, above.Batch.ID, above.Batch.RowVersion); err != nil || submitted.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("above threshold with step-up: %+v %v", submitted.Batch, err)
	}
}
