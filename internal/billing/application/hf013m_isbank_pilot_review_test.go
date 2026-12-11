package application_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/billing/settings"
	billinghttp "github.com/celikbros/kapsora/internal/billing/transport/http"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policydomain "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// ISBANK_PDF_REGULAR_COUNT_LOCAL uses disposable synthetic actors and invoices.
// The PDF identifies the source of the two numbers, not a live bank configuration.
func TestISBANKPDFRegularCountLocalRealCommands(t *testing.T) { //nolint:funlen // one chronological command proof
	f := newFixture(t)
	f.createReviewQueue(t)
	ctx := context.Background()
	f.setSetting(settings.KeyBatchDecisionThreshold, `"1"`)
	makerID := f.h.CreateActor("isbank-local-maker-"+uuid.NewString()[:8], "Local policy maker")
	checkerID := f.h.CreateActor("isbank-local-checker-"+uuid.NewString()[:8], "Local policy checker")
	maker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, makerID), Principal: identity.Principal{ActorID: makerID}}
	checker := identity.RequestContext{TenantID: f.tenant, MembershipID: f.h.CreateMembership(f.tenant, checkerID), Principal: identity.Principal{ActorID: checkerID}}
	policy := policyapp.NewService(policypg.NewPublicationRepository(f.h.App, allowShadowPolicy{}))
	capability := policyapp.SourceEvidenceVersion
	key := func(action string) string { return "isbank-local-" + action + "-" + uuid.NewString() }
	publish := func(head uuid.UUID, entries []policyapp.IntervalInput, capable bool) uuid.UUID {
		t.Helper()
		submitted, err := policy.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{
			ExpectedHeadID: head, Entries: entries, Key: key("submit"), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatalf("submit policy: %v", err)
		}
		command := policyapp.PublishScheduleCommand{ScheduleID: submitted.ScheduleRevisionID, ExpectedHeadID: head, Key: key("publish"), ReasonCode: "OPERATING_REQUIREMENT"}
		if capable {
			command.SupportedSourceEvidenceVersion = &capability
		}
		if _, err = policy.PublishSchedule(ctx, checker, command); err != nil {
			t.Fatalf("publish policy: %v", err)
		}
		return submitted.ScheduleRevisionID
	}
	// The complete default schedule is an exact legacy count policy. Its preview
	// proves the predicate parity required before isolated activation.
	legacy := publish(uuid.Nil, nil, false)
	preview, err := policy.PreviewBatchCountActivation(ctx, checker, policyapp.BatchCountActivationPreviewInput{ExpectedHeadID: legacy})
	if err != nil || !preview.Ready || !preview.CountPredicateParityProven {
		t.Fatalf("legacy parity: %+v %v", preview, err)
	}
	activation, err := policy.ActivateBatchCounts(ctx, checker, policyapp.ActivateBatchCountsCommand{
		BatchCountActivationPreviewInput: policyapp.BatchCountActivationPreviewInput{ExpectedHeadID: legacy},
		ReviewFingerprint:                preview.ReviewFingerprint, Key: key("activate"), ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatalf("activate legacy-equivalent policy: %v", err)
	}

	evidence := policyapp.SourceEvidence{
		SourceID: "ISBANK-MEDIGAP-PDF", Title: "ISBANK MEDIGAP rules", Revision: "1.9",
		SHA256:  "259a252fabc218367443e34acc0b92ad8063f4ead573d8615797af49348df1d0",
		Locator: "PDF physical page 19", SourceRuleID: "MED-BATCH-001", Basis: "PROJECT_BASELINE",
		Note: "Regular numeric 50/100 pilot mapping only; this does not establish complete MEDIGAP conformity.",
	}
	makeContent := func(field policydomain.Key, value string, source policyapp.SourceEvidence) uuid.UUID {
		t.Helper()
		created, err := policy.CreateContent(ctx, maker, policyapp.CreateContentCommand{
			Content: policyapp.ContentInput{Key: field, Scope: policydomain.Tenant, Value: value, SourceEvidence: []policyapp.SourceEvidence{source}},
			Key:     key("content"), ReasonCode: "OPERATING_REQUIREMENT", SupportedSourceEvidenceVersion: &capability,
		})
		if err != nil {
			t.Fatalf("create %s: %v", field, err)
		}
		return created.ContentVersionID
	}
	minimumID := makeContent(policydomain.BatchMinInvoices, "50", evidence)
	maximumID := makeContent(policydomain.BatchMaxInvoices, "100", evidence)
	// March 1 resolves to the activated legacy defaults; March 15 and later
	// resolves to the separately published, PDF-referenced 50/100 pair.
	entries := []policyapp.IntervalInput{{ContentVersionID: minimumID, From: "2026-03-15"}, {ContentVersionID: maximumID, From: "2026-03-15"}}
	proposal, err := policy.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{ExpectedHeadID: legacy, Entries: entries, Key: key("submit"), ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatalf("submit sourced schedule: %v", err)
	}
	if _, err = policy.PublishSchedule(ctx, maker, policyapp.PublishScheduleCommand{ScheduleID: proposal.ScheduleRevisionID, ExpectedHeadID: legacy, Key: key("maker-publish"), ReasonCode: "OPERATING_REQUIREMENT", SupportedSourceEvidenceVersion: &capability}); !errors.Is(err, policyapp.ErrMakerCheckerSame) {
		t.Fatalf("maker published own sourced schedule: %v", err)
	}
	if _, err = policy.PublishSchedule(ctx, checker, policyapp.PublishScheduleCommand{ScheduleID: proposal.ScheduleRevisionID, ExpectedHeadID: legacy, Key: key("old-writer-publish"), ReasonCode: "OPERATING_REQUIREMENT"}); err == nil {
		t.Fatal("old writer published sourced content without source capability")
	}
	publishCommand := policyapp.PublishScheduleCommand{ScheduleID: proposal.ScheduleRevisionID, ExpectedHeadID: legacy, Key: key("sourced-publish"), ReasonCode: "OPERATING_REQUIREMENT", SupportedSourceEvidenceVersion: &capability}
	firstPublish, err := policy.PublishSchedule(ctx, checker, publishCommand)
	if err != nil {
		t.Fatalf("publish sourced schedule: %v", err)
	}
	publicationEffects := func(id uuid.UUID) int {
		t.Helper()
		var count int
		if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='health_finance_policy.schedule.publish' AND resource_id=$2`, f.tenant, id).Scan(&count); err != nil {
			t.Fatalf("publication audit count: %v", err)
		}
		return count
	}
	if publicationEffects(proposal.ScheduleRevisionID) != 1 {
		t.Fatal("first publication missing exactly one audit effect")
	}
	replayPublish, err := policy.PublishSchedule(ctx, checker, publishCommand)
	if err != nil || !replayPublish.Replayed || replayPublish.HeadRevisionID != firstPublish.HeadRevisionID || publicationEffects(proposal.ScheduleRevisionID) != 1 {
		t.Fatalf("publish replay: %+v %v", replayPublish, err)
	}
	changedPublish := publishCommand
	changedPublish.SupportedSourceEvidenceVersion = nil
	if _, err = policy.PublishSchedule(ctx, checker, changedPublish); !errors.Is(err, policyapp.ErrKeyReused) {
		t.Fatalf("changed capability reused publish key: %v", err)
	}
	sourcedRevision := proposal.ScheduleRevisionID
	for _, id := range []uuid.UUID{minimumID, maximumID} {
		view, err := policy.ReadContent(ctx, checker, id)
		if err != nil || view.SourceCoverage != policyapp.SourceCoverageReferenced || len(view.SourceEvidence) != 1 || view.SourceEvidence[0] != evidence {
			t.Fatalf("source lookup %s: %+v %v", id, view, err)
		}
	}
	// The request hash binds authored source text and the capability to the key.
	conflictKey := key("content-conflict")
	conflictCommand := policyapp.CreateContentCommand{
		Content: policyapp.ContentInput{Key: policydomain.BatchMaxInvoices, Scope: policydomain.Tenant, Value: "100", SourceEvidence: []policyapp.SourceEvidence{evidence}},
		Key:     conflictKey, ReasonCode: "OPERATING_REQUIREMENT", SupportedSourceEvidenceVersion: &capability,
	}
	firstContent, err := policy.CreateContent(ctx, maker, conflictCommand)
	if err != nil {
		t.Fatalf("create replay source: %v", err)
	}
	secondContent, err := policy.CreateContent(ctx, maker, conflictCommand)
	if err != nil || !secondContent.Replayed || secondContent.ContentVersionID != firstContent.ContentVersionID {
		t.Fatalf("create source replay: %+v %v", secondContent, err)
	}
	conflictCommand.Content.SourceEvidence[0].Note += " Changed under the same key."
	if _, err = policy.CreateContent(ctx, maker, conflictCommand); !errors.Is(err, policyapp.ErrKeyReused) {
		t.Fatalf("changed source reused command key: %v", err)
	}
	var createEffects int
	if err = f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='health_finance_policy.content.create' AND resource_id=$2`, f.tenant, firstContent.ContentVersionID).Scan(&createEffects); err != nil || createEffects != 1 {
		t.Fatalf("content replay/conflict audit effects: %d %v", createEffects, err)
	}

	// These four outcomes use production billing commands and the PostgreSQL
	// count resolver. All invoices have ordinary submitted prerequisites.
	invoiceIDs := make([]uuid.UUID, 151)
	for i := range invoiceIDs {
		ref := fmt.Sprintf("ISBANK-LOCAL-%03d", i)
		claim := f.approvedClaim(t, ref+"-CLAIM", "1")
		invoiceIDs[i] = f.submittedInvoice(t, ref+"-INVOICE", map[uuid.UUID]string{claim: "1"}).Invoice.ID
	}
	rc := f.providerBatchRC()
	postFrom := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	newBatch := func() application.BatchView {
		t.Helper()
		view, err := f.invoices.CreateBatch(ctx, rc, application.CreateBatchInput{
			ProviderOrganizationID: f.provider, PeriodFrom: postFrom, PeriodTo: batchTo,
		})
		if err != nil {
			t.Fatalf("create pilot batch: %v", err)
		}
		return view
	}
	put := func(batch application.BatchView, ids []uuid.UUID) application.BatchView {
		t.Helper()
		view, err := f.invoices.PutBatchInvoices(ctx, rc, batch.Batch.ID, ids, batch.Batch.RowVersion)
		if err != nil {
			t.Fatalf("put %d invoices: %v", len(ids), err)
		}
		return view
	}
	assertSize := func(batch application.BatchView, count int) {
		t.Helper()
		_, err := f.invoices.SubmitBatch(ctx, rc, batch.Batch.ID, batch.Batch.RowVersion)
		var size *application.BatchSizeError
		if !errors.As(err, &size) || size.Count != count || size.Min != 50 || size.Max != 100 {
			t.Fatalf("%d count result: %+v %v", count, size, err)
		}
		stored, err := f.invoices.GetBatch(ctx, rc, batch.Batch.ID)
		if err != nil || stored.Batch.Status != domain.BatchDraft || len(f.auditDetails(t, batch.Batch.ID, "batch.submit")) != 0 || len(f.outboxTypes(t, batch.Batch.ID)) != 0 {
			t.Fatalf("denied %d altered financial effects: %+v %v", count, stored.Batch, err)
		}
	}
	batch50 := put(newBatch(), invoiceIDs[:49])
	assertSize(batch50, 49)
	batch50 = put(batch50, invoiceIDs[:50])
	if _, err = f.invoices.SubmitBatch(ctx, rc, batch50.Batch.ID, batch50.Batch.RowVersion); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("allowed count bypassed ordinary step-up guard: %v", err)
	}
	if len(f.auditDetails(t, batch50.Batch.ID, "batch.submit")) != 0 {
		t.Fatal("step-up denial wrote submit audit")
	}
	rc.StepUpValid = true
	// Retry the real submit over authenticated HTTP with the same idempotency key.
	// The second response is an exact replay and may not repeat financial effects.
	handler := billinghttp.NewHandler(f.invoices, nil, nil)
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			next.ServeHTTP(w, request.WithContext(identity.WithRequestContext(request.Context(), rc)))
		})
	})
	router.Route("/batches", func(route chi.Router) {
		handler.BatchRoutes(route, billinghttp.BatchMiddlewares{SubmitBatch: idempotency.Middleware(f.h.App, idempotency.Options{
			CommandCode: "batch.submit", Scope: func(request *http.Request) (idempotency.Scope, bool) {
				actual, ok := identity.FromContext(request.Context())
				return idempotency.Scope{TenantID: actual.TenantID, ActorID: actual.Principal.ActorID}, ok
			}, HashHeaders: []string{"If-Match"},
		})})
	})
	requestSubmit := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/batches/"+batch50.Batch.ID.String()+"/submit", nil)
		request.Header.Set("If-Match", fmt.Sprintf("\"%d\"", batch50.Batch.RowVersion))
		request.Header.Set(idempotency.KeyHeader, "isbank-local-batch-50-replay")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	firstSubmit := requestSubmit()
	if firstSubmit.Code != http.StatusOK {
		t.Fatalf("50 HTTP submit: %d %s", firstSubmit.Code, firstSubmit.Body.String())
	}
	auditCount, outboxCount := len(f.auditDetails(t, batch50.Batch.ID, "batch.submit")), len(f.outboxTypes(t, batch50.Batch.ID))
	replayedSubmit := requestSubmit()
	if replayedSubmit.Code != firstSubmit.Code || replayedSubmit.Body.String() != firstSubmit.Body.String() || replayedSubmit.Header().Get(idempotency.ReplayedHeader) != "true" ||
		len(f.auditDetails(t, batch50.Batch.ID, "batch.submit")) != auditCount || len(f.outboxTypes(t, batch50.Batch.ID)) != outboxCount || auditCount != 1 {
		t.Fatalf("50 HTTP replay duplicated effects: first=%d second=%d audit=%d outbox=%d", firstSubmit.Code, replayedSubmit.Code, auditCount, outboxCount)
	}
	submitted50, err := f.invoices.GetBatch(ctx, rc, batch50.Batch.ID)
	if err != nil || submitted50.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("50 submit: %+v %v", submitted50.Batch, err)
	}
	batch101 := put(newBatch(), invoiceIDs[50:])
	assertSize(batch101, 101)
	batch101 = put(batch101, invoiceIDs[50:150])
	submitted100, err := f.invoices.SubmitBatch(ctx, rc, batch101.Batch.ID, batch101.Batch.RowVersion)
	if err != nil || submitted100.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("100 submit: %+v %v", submitted100.Batch, err)
	}
	// The leftover submitted invoice is in a March 1 period. The same active
	// policy resolves the legacy default pair before the synthetic effective date.
	preEffective := put(f.draftBatch(t), invoiceIDs[150:])
	submittedPre, err := f.invoices.SubmitBatch(ctx, rc, preEffective.Batch.ID, preEffective.Batch.RowVersion)
	if err != nil || submittedPre.Batch.Status != domain.BatchSubmitted {
		t.Fatalf("pre-effective legacy count: %+v %v", submittedPre.Batch, err)
	}
	preAudit := f.auditDetails(t, preEffective.Batch.ID, "batch.submit")
	if len(preAudit) != 1 || preAudit[0]["policy_decision_batch_count_business_date"] != "2026-03-01" ||
		preAudit[0]["policy_decision_batch_count_minimum"] != float64(1) || preAudit[0]["policy_decision_batch_count_maximum"] != float64(500) {
		t.Fatalf("pre-effective legacy selection: %+v", preAudit)
	}
	for _, batchID := range []uuid.UUID{batch50.Batch.ID, batch101.Batch.ID} {
		details := f.auditDetails(t, batchID, "batch.submit")
		if len(details) != 1 || details[0]["policy_decision_batch_count_revision_id"] != sourcedRevision.String() ||
			details[0]["policy_decision_batch_count_activation_id"] != activation.ActivationID.String() ||
			details[0]["policy_decision_batch_count_minimum"] != float64(50) || details[0]["policy_decision_batch_count_maximum"] != float64(100) {
			t.Fatalf("sourced policy audit %s: %+v", batchID, details)
		}
		if _, ok := details[0]["sourceEvidence"]; ok {
			t.Fatal("financial audit leaked complete source evidence")
		}
		// Follow only the revision identifier actually captured by the command.
		auditRevision, parseErr := uuid.Parse(details[0]["policy_decision_batch_count_revision_id"].(string))
		if parseErr != nil {
			t.Fatalf("parse audited revision: %v", parseErr)
		}
		published, readErr := policy.ReadSchedule(ctx, checker, auditRevision)
		if readErr != nil || !published.Published || len(published.Schedule.Records) != 2 {
			t.Fatalf("audited schedule lookup: %+v %v", published, readErr)
		}
		seen := map[uuid.UUID]bool{}
		for _, record := range published.Schedule.Records {
			seen[record.ContentVersionID] = true
			content, contentErr := policy.ReadContent(ctx, checker, record.ContentVersionID)
			if contentErr != nil || len(content.SourceEvidence) != 1 || content.SourceEvidence[0] != evidence {
				t.Fatalf("audited source lookup: %+v %v", content, contentErr)
			}
		}
		if !seen[minimumID] || !seen[maximumID] {
			t.Fatalf("audited schedule lost exact content identities: %v", seen)
		}
	}
	var firstPayer uuid.UUID
	if err = f.h.Admin.QueryRow(ctx, `SELECT payer_tenant_organization_id FROM benefit.program WHERE tenant_id=$1 AND id=$2`, f.tenant, f.program).Scan(&firstPayer); err != nil {
		t.Fatalf("read synthetic payer: %v", err)
	}
	resolveFirst := func() policyapp.BatchCountDecision {
		t.Helper()
		var decision policyapp.BatchCountDecision
		resolveErr := db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: checkerID}, func(txCtx context.Context, tx pgx.Tx) error {
			var e error
			decision, e = (policypg.BatchCountPolicyResolver{}).ResolveBatchCounts(txCtx, policyapp.BatchCountDecisionRequest{
				Tx: tx, TenantID: f.tenant, PayerID: firstPayer, BatchID: uuid.New(), PeriodFrom: postFrom,
			})
			return e
		})
		if resolveErr != nil {
			t.Fatalf("resolve first payer: %v", resolveErr)
		}
		return decision
	}
	beforeCorrection := resolveFirst()

	// A correction replaces immutable content. Earlier command audits keep the
	// earlier revision ID and that revision still resolves to the original hash.
	corrected := evidence
	corrected.Note = "Corrected pilot annotation; regular numeric mapping only, not complete MEDIGAP conformity."
	correctedMaxID := makeContent(policydomain.BatchMaxInvoices, "100", corrected)
	correctedRevision := publish(sourcedRevision, []policyapp.IntervalInput{
		{ContentVersionID: minimumID, From: "2026-03-15"}, {ContentVersionID: correctedMaxID, From: "2026-03-15"},
	}, true)
	if correctedRevision == sourcedRevision {
		t.Fatal("correction reused the old immutable revision")
	}
	afterCorrection := resolveFirst()
	if !beforeCorrection.Active || !afterCorrection.Active || beforeCorrection.RevisionID != sourcedRevision ||
		afterCorrection.RevisionID != correctedRevision || beforeCorrection.Minimum != 50 || beforeCorrection.Maximum != 100 ||
		afterCorrection.Minimum != beforeCorrection.Minimum || afterCorrection.Maximum != beforeCorrection.Maximum {
		t.Fatalf("source-only correction changed numeric outcome: before=%+v after=%+v", beforeCorrection, afterCorrection)
	}
	old, err := policy.ReadContent(ctx, checker, maximumID)
	if err != nil || len(old.SourceEvidence) != 1 || old.SourceEvidence[0] != evidence {
		t.Fatalf("old source changed after correction: %+v %v", old, err)
	}
	for _, batchID := range []uuid.UUID{batch50.Batch.ID, batch101.Batch.ID} {
		if f.auditDetails(t, batchID, "batch.submit")[0]["policy_decision_batch_count_revision_id"] != sourcedRevision.String() {
			t.Fatal("correction rewrote command audit")
		}
	}

	// A second payer in the same disposable database gets its own published
	// synthetic limits. The resolver is still the production PostgreSQL path;
	// no bank payer identity is inferred from this fixture.
	otherTenant := f.h.CreateTenant("ISB" + uuid.NewString()[:6])
	otherPayer := f.h.CreateTenantOrganization(otherTenant, "Other synthetic payer", "PAYER")
	otherMakerID := f.h.CreateActor("isbank-other-maker-"+uuid.NewString()[:8], "Other local maker")
	otherCheckerID := f.h.CreateActor("isbank-other-checker-"+uuid.NewString()[:8], "Other local checker")
	otherMaker := identity.RequestContext{TenantID: otherTenant, MembershipID: f.h.CreateMembership(otherTenant, otherMakerID), Principal: identity.Principal{ActorID: otherMakerID}}
	otherChecker := identity.RequestContext{TenantID: otherTenant, MembershipID: f.h.CreateMembership(otherTenant, otherCheckerID), Principal: identity.Principal{ActorID: otherCheckerID}}
	otherLegacy := func() uuid.UUID {
		proposal, submitErr := policy.SubmitSchedule(ctx, otherMaker, policyapp.SubmitScheduleCommand{Key: key("other-legacy-submit"), ReasonCode: "OPERATING_REQUIREMENT"})
		if submitErr != nil {
			t.Fatalf("other legacy submit: %v", submitErr)
		}
		if _, publishErr := policy.PublishSchedule(ctx, otherChecker, policyapp.PublishScheduleCommand{ScheduleID: proposal.ScheduleRevisionID, Key: key("other-legacy-publish"), ReasonCode: "OPERATING_REQUIREMENT"}); publishErr != nil {
			t.Fatalf("other legacy publish: %v", publishErr)
		}
		return proposal.ScheduleRevisionID
	}()
	otherPreview, err := policy.PreviewBatchCountActivation(ctx, otherChecker, policyapp.BatchCountActivationPreviewInput{ExpectedHeadID: otherLegacy})
	if err != nil || !otherPreview.Ready || !otherPreview.CountPredicateParityProven {
		t.Fatalf("other legacy parity: %+v %v", otherPreview, err)
	}
	if _, err = policy.ActivateBatchCounts(ctx, otherChecker, policyapp.ActivateBatchCountsCommand{
		BatchCountActivationPreviewInput: policyapp.BatchCountActivationPreviewInput{ExpectedHeadID: otherLegacy},
		ReviewFingerprint:                otherPreview.ReviewFingerprint, Key: key("other-activate"), ReasonCode: "OPERATING_REQUIREMENT",
	}); err != nil {
		t.Fatalf("other activate: %v", err)
	}
	otherContent := func(field policydomain.Key, value string) uuid.UUID {
		created, createErr := policy.CreateContent(ctx, otherMaker, policyapp.CreateContentCommand{
			Content: policyapp.ContentInput{Key: field, Scope: policydomain.Payer, PayerID: otherPayer, Value: value},
			Key:     key("other-content"), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if createErr != nil {
			t.Fatalf("other content %s: %v", field, createErr)
		}
		return created.ContentVersionID
	}
	otherMin := otherContent(policydomain.BatchMinInvoices, "2")
	otherMax := otherContent(policydomain.BatchMaxInvoices, "3")
	otherProposal, err := policy.SubmitSchedule(ctx, otherMaker, policyapp.SubmitScheduleCommand{
		ExpectedHeadID: otherLegacy, Key: key("other-submit"), ReasonCode: "OPERATING_REQUIREMENT",
		Entries: []policyapp.IntervalInput{{ContentVersionID: otherMin, From: "2026-03-15"}, {ContentVersionID: otherMax, From: "2026-03-15"}},
	})
	if err != nil {
		t.Fatalf("other policy submit: %v", err)
	}
	if _, err = policy.PublishSchedule(ctx, otherChecker, policyapp.PublishScheduleCommand{
		ScheduleID: otherProposal.ScheduleRevisionID, ExpectedHeadID: otherLegacy, Key: key("other-publish"), ReasonCode: "OPERATING_REQUIREMENT",
	}); err != nil {
		t.Fatalf("other policy publish: %v", err)
	}
	var otherDecision policyapp.BatchCountDecision
	err = db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: otherTenant, ActorID: otherCheckerID}, func(txCtx context.Context, tx pgx.Tx) error {
		var resolveErr error
		otherDecision, resolveErr = (policypg.BatchCountPolicyResolver{}).ResolveBatchCounts(txCtx, policyapp.BatchCountDecisionRequest{
			Tx: tx, TenantID: otherTenant, PayerID: otherPayer, BatchID: uuid.New(), PeriodFrom: postFrom,
		})
		return resolveErr
	})
	if err != nil || !otherDecision.Active || otherDecision.Minimum != 2 || otherDecision.Maximum != 3 || otherDecision.RevisionID != otherProposal.ScheduleRevisionID {
		t.Fatalf("other tenant/payer leaked limits: %+v %v", otherDecision, err)
	}
	if _, err = policy.ReadContent(ctx, otherChecker, maximumID); !errors.Is(err, policyapp.ErrNotFound) {
		t.Fatalf("other tenant read first tenant source content: %v", err)
	}
	firstHead, err := policy.ReadHead(ctx, checker)
	if err != nil || firstHead.HeadRevisionID != correctedRevision {
		t.Fatalf("other tenant changed first head: %+v %v", firstHead, err)
	}
}
