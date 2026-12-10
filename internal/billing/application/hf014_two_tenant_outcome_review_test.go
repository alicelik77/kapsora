package application_test

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policydomain "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
)

// The same real billing command runs at the same civil date for two synthetic
// tenants. Their distinct published minimums, not a deploy switch or legacy
// setting, must explain the different financial outcomes.
func TestHF014TwoActivatedTenantsSameBatchCommandDifferentOutcomesReview(t *testing.T) {
	if os.Getenv("KAPSORA_TEST_ADMIN_DATABASE_URL") == "" {
		t.Skip("KAPSORA_TEST_ADMIN_DATABASE_URL is not set")
	}
	type outcome struct {
		tenant, activation, revision uuid.UUID
		minimum                      int
		status                       string
	}
	results := make([]outcome, 0, 2)
	for _, tc := range []struct {
		name    string
		minimum int
	}{
		{"institution_a", 1},
		{"institution_b", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.createReviewQueue(t)
			ctx := context.Background()
			makerID := f.h.CreateActor("hf014-maker-"+uuid.NewString()[:8], "HF-01.4 maker")
			checkerID := f.h.CreateActor("hf014-checker-"+uuid.NewString()[:8], "HF-01.4 checker")
			maker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, makerID), Principal: identity.Principal{ActorID: makerID}}
			checker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, checkerID), Principal: identity.Principal{ActorID: checkerID}}
			policy := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{}))
			publish := func(head uuid.UUID, entries []policyapp.IntervalInput) uuid.UUID {
				t.Helper()
				proposal, err := policy.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{
					ExpectedHeadID: head, Entries: entries, Key: "hf014-propose-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
				})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = policy.PublishSchedule(ctx, checker, policyapp.PublishScheduleCommand{
					ScheduleID: proposal.ScheduleRevisionID, ExpectedHeadID: head, Key: "hf014-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
				}); err != nil {
					t.Fatal(err)
				}
				return proposal.ScheduleRevisionID
			}
			initial := publish(uuid.Nil, nil)
			preview, err := policy.PreviewBatchCountActivation(ctx, checker, policyapp.BatchCountActivationPreviewInput{ExpectedHeadID: initial})
			if err != nil || !preview.Ready || !preview.CountPredicateParityProven {
				t.Fatalf("parity preview %+v %v", preview, err)
			}
			activated, err := policy.ActivateBatchCounts(ctx, checker, policyapp.ActivateBatchCountsCommand{
				BatchCountActivationPreviewInput: policyapp.BatchCountActivationPreviewInput{ExpectedHeadID: initial},
				ReviewFingerprint:                preview.ReviewFingerprint, Key: "hf014-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
			})
			if err != nil {
				t.Fatal(err)
			}
			content, err := policy.CreateContent(ctx, maker, policyapp.CreateContentCommand{
				Content: policyapp.ContentInput{Key: policydomain.BatchMinInvoices, Scope: policydomain.Tenant, Value: strconv.Itoa(tc.minimum)},
				Key:     "hf014-content-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
			})
			if err != nil {
				t.Fatal(err)
			}
			revision := publish(initial, []policyapp.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-03-01"}})
			claim := f.approvedClaim(t, "HF014-SAME-SERVICE-CLAIM", "100")
			invoice := f.submittedInvoice(t, "HF014-SAME-SERVICE-INVOICE", map[uuid.UUID]string{claim: "100"})
			rc := f.providerBatchRC()
			batch := f.draftBatch(t)
			filled, err := f.invoices.PutBatchInvoices(ctx, rc, batch.Batch.ID, []uuid.UUID{invoice.Invoice.ID}, batch.Batch.RowVersion)
			if err != nil {
				t.Fatal(err)
			}
			submitted, err := f.invoices.SubmitBatch(ctx, rc, filled.Batch.ID, filled.Batch.RowVersion)
			if tc.minimum == 1 {
				if err != nil || submitted.Batch.Status != domain.BatchSubmitted {
					t.Fatalf("one-invoice policy should allow: %+v %v", submitted.Batch, err)
				}
				details := f.auditDetails(t, filled.Batch.ID, "batch.submit")
				if len(details) != 1 || details[0]["policy_decision_batch_count_authority"] != "policy" || details[0]["policy_decision_batch_count_activation_id"] != activated.ActivationID.String() || details[0]["policy_decision_batch_count_revision_id"] != revision.String() || details[0]["policy_decision_batch_count_business_date"] != "2026-03-01" || details[0]["policy_decision_batch_count_minimum"] != float64(1) {
					t.Fatalf("allowed provenance %+v", details)
				}
				results = append(results, outcome{f.tenant, activated.ActivationID, revision, tc.minimum, submitted.Batch.Status})
				return
			}
			var size *application.BatchSizeError
			if !errors.As(err, &size) || size.Count != 1 || size.Min != 2 {
				t.Fatalf("one-invoice policy should deny: %+v %v", size, err)
			}
			stored, err := f.invoices.GetBatch(ctx, rc, filled.Batch.ID)
			if err != nil || stored.Batch.Status != domain.BatchDraft || stored.Batch.RowVersion != filled.Batch.RowVersion || f.invoiceStatus(t, invoice.Invoice.ID) != domain.StatusSubmitted || len(f.auditDetails(t, filled.Batch.ID, "batch.submit")) != 0 || len(f.outboxTypes(t, filled.Batch.ID)) != 0 {
				t.Fatalf("denied command changed effects: %+v %v", stored.Batch, err)
			}
			if _, found := f.batchWorkItem(t, filled.Batch.ID); found {
				t.Fatal("denied command created work item")
			}
			results = append(results, outcome{f.tenant, activated.ActivationID, revision, tc.minimum, stored.Batch.Status})
		})
	}
	if len(results) != 2 || results[0].tenant == results[1].tenant || results[0].activation == results[1].activation || results[0].revision == results[1].revision || results[0].status != domain.BatchSubmitted || results[1].status != domain.BatchDraft {
		t.Fatalf("two-tenant outcomes %+v", results)
	}
}
