package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func TestSourceEvidenceLegacyReceiptHash(t *testing.T) {
	cmd := policyContent("8", "source-legacy-hash-001")
	// The exact pre-3m serialized body is part of persisted receipt identity.
	legacy := `{"Content":{"Key":"health.inpatient.backdate_days","Scope":"tenant","PayerID":"00000000-0000-0000-0000-000000000000","Currency":"","Value":"8"},"ReasonCode":"OPERATING_REQUIREMENT"}`
	_, got, err := hashCommand("content.create", cmd.Key, struct {
		Content                        application.ContentInput
		ReasonCode                     string
		SupportedSourceEvidenceVersion *int `json:"SupportedSourceEvidenceVersion,omitempty"`
	}{cmd.Content, cmd.ReasonCode, nil})
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte("kapsora-health-finance-policy-v1\x00content.create\x00" + legacy))
	if got != want {
		t.Fatalf("legacy receipt hash drift: got %x, want %x", got, want)
	}
	cmd.Content.SourceEvidence = []application.SourceEvidence{}
	_, empty, err := hashCommand("content.create", cmd.Key, struct {
		Content                        application.ContentInput
		ReasonCode                     string
		SupportedSourceEvidenceVersion *int `json:"SupportedSourceEvidenceVersion,omitempty"`
	}{cmd.Content, cmd.ReasonCode, nil})
	if err != nil || empty != want {
		t.Fatalf("empty evidence hash drift: %x %v", empty, err)
	}
	legacyBatch := `{"Head":"00000000-0000-0000-0000-000000000000","Reason":"OPERATING_REQUIREMENT","Rules":[]}`
	_, batchHash, err := hashCommand("batch_eligibility.schedule.create", cmd.Key, struct {
		Head                                            uuid.UUID
		Reason                                          string
		Rules                                           []application.BatchEligibilityRule
		SupportedSchemaVersion                          *int                         `json:"SupportedSchemaVersion,omitempty"`
		SupportedMonthlyCountExceptionDefinitionVersion *string                      `json:"SupportedMonthlyCountExceptionDefinitionVersion,omitempty"`
		SourceEvidence                                  []application.SourceEvidence `json:"SourceEvidence,omitempty"`
		SupportedSourceEvidenceVersion                  *int                         `json:"SupportedSourceEvidenceVersion,omitempty"`
	}{Head: uuid.Nil, Reason: "OPERATING_REQUIREMENT", Rules: []application.BatchEligibilityRule{}})
	if err != nil || batchHash != sha256.Sum256([]byte("kapsora-health-finance-policy-v1\x00batch_eligibility.schedule.create\x00"+legacyBatch)) {
		t.Fatalf("legacy eligibility hash drift: %x %v", batchHash, err)
	}
	legacyRuleJSON, err := json.Marshal(application.BatchEligibilityRule{EffectiveFrom: "2026-01-01", Grouping: application.BatchGroupingNone})
	if err != nil || !strings.Contains(string(legacyRuleJSON), `"ruleId":"00000000-0000-0000-0000-000000000000"`) {
		t.Fatalf("legacy omitted rule identity drift: %s %v", legacyRuleJSON, err)
	}
}

func TestSourceEvidencePreexistingReceiptReplay(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SOURCE_OLD_RECEIPT")
	maker := policyCaller(h, tenant, "hf_source_old_receipt_maker")
	ctx := context.Background()
	cmd := policyContent("8", "source-old-receipt-001")
	legacy := `{"Content":{"Key":"health.inpatient.backdate_days","Scope":"tenant","PayerID":"00000000-0000-0000-0000-000000000000","Currency":"","Value":"8"},"ReasonCode":"OPERATING_REQUIREMENT"}`
	keyHash := sha256.Sum256([]byte(cmd.Key))
	requestHash := sha256.Sum256([]byte("kapsora-health-finance-policy-v1\x00content.create\x00" + legacy))
	oldID := uuid.New()
	result, err := json.Marshal(application.CommandResult{ContentVersionID: oldID})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithTenantTx(ctx, h.App, db.TenantContext{TenantID: tenant, ActorID: maker.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		return sqlcgen.New(tx).HealthFinancePolicyInsertReceipt(ctx, sqlcgen.HealthFinancePolicyInsertReceiptParams{TenantID: tenant, ActorID: maker.Principal.ActorID, MembershipID: maker.MembershipID, OperationCode: "content.create", KeyHash: keyHash[:], RequestHash: requestHash[:], ResultBody: result})
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	replayed, err := svc.CreateContent(ctx, maker, cmd)
	if err != nil || !replayed.Replayed || replayed.ContentVersionID != oldID {
		t.Fatalf("preexisting receipt replay: %+v %v", replayed, err)
	}
	version := application.SourceEvidenceVersion
	cmd.SupportedSourceEvidenceVersion = &version
	if _, err := svc.CreateContent(ctx, maker, cmd); !errors.Is(err, application.ErrKeyReused) {
		t.Fatalf("changed capability reused key: %v", err)
	}
	var count int
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_content WHERE tenant_id=$1`, tenant).Scan(&count); err != nil || count != 0 {
		t.Fatalf("replay wrote content: count=%d err=%v", count, err)
	}
}

func TestSourceEvidenceContentAndScheduleRoundTrip(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SOURCE_A")
	otherTenant := h.CreateTenant("HF_SOURCE_B")
	maker := policyCaller(h, tenant, "hf_source_maker")
	checker := policyCaller(h, tenant, "hf_source_checker")
	other := policyCaller(h, otherTenant, "hf_source_other")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	version := application.SourceEvidenceVersion
	evidence := application.SourceEvidence{SourceID: "MEDIGAP-1.9", Title: "Facility guide", Revision: "1.9", SHA256: strings.Repeat("a", 64), Locator: "physical page 19", SourceRuleID: "MED-BATCH-001", Basis: "PROJECT_BASELINE"}
	cmd := policyContent("10", "source-content-key-001")
	cmd.Content.SourceEvidence = []application.SourceEvidence{evidence}
	if _, err := svc.CreateContent(ctx, maker, cmd); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("unacknowledged source accepted: %v", err)
	}
	cmd.SupportedSourceEvidenceVersion = &version
	created, err := svc.CreateContent(ctx, maker, cmd)
	if err != nil {
		t.Fatal(err)
	}
	view, err := svc.ReadContent(ctx, maker, created.ContentVersionID)
	if err != nil || len(view.SourceEvidence) != 1 || view.SourceCoverage != application.SourceCoverageReferenced {
		t.Fatalf("content evidence: %+v %v", view, err)
	}
	if err := db.WithTenantTx(ctx, h.App, db.TenantContext{TenantID: tenant, ActorID: maker.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE platform.health_finance_policy_content SET source_evidence='[]'::jsonb WHERE tenant_id=$1 AND id=$2`, tenant, created.ContentVersionID)
		return e
	}); err == nil {
		t.Fatal("application-role changed immutable content evidence")
	}
	if _, err := svc.ReadContent(ctx, other, created.ContentVersionID); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("cross-tenant source read: %v", err)
	}
	changed := cmd
	changed.Content.SourceEvidence = append([]application.SourceEvidence(nil), cmd.Content.SourceEvidence...)
	changed.Content.SourceEvidence[0].Note = "a changed assertion"
	if _, err := svc.CreateContent(ctx, maker, changed); !errors.Is(err, application.ErrKeyReused) {
		t.Fatalf("changed source replay: %v", err)
	}
	replayed, err := svc.CreateContent(ctx, maker, cmd)
	if err != nil || !replayed.Replayed || replayed.ContentVersionID != created.ContentVersionID {
		t.Fatalf("exact source replay: %+v %v", replayed, err)
	}
	submitted, err := svc.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, []application.IntervalInput{{ContentVersionID: created.ContentVersionID, From: "2026-01-01"}}, "source-submit-key-001"))
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := svc.ReadSchedule(ctx, maker, submitted.ScheduleRevisionID)
	if err != nil || len(schedule.ContentEvidence) != 1 || len(schedule.ContentEvidence[0]) != 1 {
		t.Fatalf("schedule evidence: %+v %v", schedule, err)
	}
	if _, err := svc.PublishSchedule(ctx, checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "source-publish-key-001")); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("unacknowledged publish: %v", err)
	}
	pub := policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "source-publish-key-001")
	pub.SupportedSourceEvidenceVersion = &version
	if _, err := svc.PublishSchedule(ctx, checker, pub); err != nil {
		t.Fatalf("acknowledged publish: %v", err)
	}
	old, err := svc.ReadContent(ctx, checker, created.ContentVersionID)
	if err != nil || old.SourceEvidence[0].Note != "" {
		t.Fatalf("immutable source changed: %+v %v", old, err)
	}
	secondCommand := policyContent("12", "source-content-key-003")
	secondCommand.Content.SourceEvidence = []application.SourceEvidence{evidence}
	secondCommand.SupportedSourceEvidenceVersion = &version
	secondContent, err := svc.CreateContent(ctx, maker, secondCommand)
	if err != nil {
		t.Fatal(err)
	}
	secondSchedule, err := svc.SubmitSchedule(ctx, maker, policySubmit(submitted.ScheduleRevisionID, []application.IntervalInput{{ContentVersionID: secondContent.ContentVersionID, From: "2026-01-01"}}, "source-submit-key-003"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(ctx, checker, policyPublish(secondSchedule.ScheduleRevisionID, submitted.ScheduleRevisionID, "source-publish-key-003")); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("both sourced without capability: %v", err)
	}
	both := policyPublish(secondSchedule.ScheduleRevisionID, submitted.ScheduleRevisionID, "source-publish-key-003")
	both.SupportedSourceEvidenceVersion = &version
	if _, err := svc.PublishSchedule(ctx, checker, both); err != nil {
		t.Fatalf("both sourced publish: %v", err)
	}
	if _, err := svc.PublishSchedule(ctx, other, both); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("foreign publish source visibility: %v", err)
	}
	plain, err := svc.CreateContent(ctx, maker, policyContent("11", "source-content-key-002"))
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := svc.SubmitSchedule(ctx, maker, policySubmit(secondSchedule.ScheduleRevisionID, []application.IntervalInput{{ContentVersionID: plain.ContentVersionID, From: "2026-01-01"}}, "source-submit-key-002"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(ctx, checker, policyPublish(replacement.ScheduleRevisionID, submitted.ScheduleRevisionID, "source-publish-key-stale")); !errors.Is(err, application.ErrStale) {
		t.Fatalf("stale head before source guard: %v", err)
	}
	if _, err := svc.PublishSchedule(ctx, checker, policyPublish(replacement.ScheduleRevisionID, secondSchedule.ScheduleRevisionID, "source-publish-key-002")); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("old publisher stripped source: %v", err)
	}
	acknowledgedRemoval := policyPublish(replacement.ScheduleRevisionID, secondSchedule.ScheduleRevisionID, "source-publish-key-002")
	acknowledgedRemoval.SupportedSourceEvidenceVersion = &version
	if _, err := svc.PublishSchedule(ctx, checker, acknowledgedRemoval); err != nil {
		t.Fatalf("acknowledged source removal: %v", err)
	}
	if replay, err := svc.PublishSchedule(ctx, checker, both); err != nil || !replay.Replayed {
		t.Fatalf("authorized historical replay: %+v %v", replay, err)
	}
	retained, err := svc.ReadSchedule(ctx, checker, submitted.ScheduleRevisionID)
	if err != nil || len(retained.ContentEvidence) != 1 || len(retained.ContentEvidence[0]) != 1 {
		t.Fatalf("historical source lost: %+v %v", retained, err)
	}
}

func TestSourceEvidenceEligibilityOwnershipAndWriterGuard(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SOURCE_ELIGIBILITY")
	maker := policyCaller(h, tenant, "hf_source_eligibility_maker")
	checker := policyCaller(h, tenant, "hf_source_eligibility_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	version := application.SourceEvidenceVersion
	provisional := uuid.New()
	evidence := application.SourceEvidence{SourceID: "MEDIGAP-1.9", Title: "Facility guide", Revision: "1.9", SHA256: strings.Repeat("a", 64), Locator: "physical page 19", SourceRuleID: "MED-BATCH-001", Basis: "PROJECT_BASELINE", RuleID: &provisional}
	rule := application.BatchEligibilityRule{RuleID: provisional, EffectiveFrom: "2026-01-01", Grouping: application.BatchGroupingNone}
	create := application.CreateBatchEligibilitySchedule{ReasonCode: "OPERATING_REQUIREMENT", Key: "source-eligibility-key-001", Rules: []application.BatchEligibilityRule{rule}, SourceEvidence: []application.SourceEvidence{evidence}, SupportedSourceEvidenceVersion: &version}
	if _, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{ReasonCode: create.ReasonCode, Key: "source-eligibility-key-000", Rules: create.Rules, SourceEvidence: create.SourceEvidence}); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("unacknowledged create: %v", err)
	}
	created, err := svc.CreateBatchEligibilitySchedule(ctx, maker, create)
	if err != nil {
		t.Fatal(err)
	}
	view, err := svc.ReadBatchEligibilitySchedule(ctx, maker, created.ScheduleID)
	if err != nil || len(view.Rules) != 1 || len(view.SourceEvidence) != 1 || view.SourceCoverage != application.SourceCoverageReferenced {
		t.Fatalf("schedule read: %+v %v", view, err)
	}
	if view.Rules[0].RuleID == provisional || *view.SourceEvidence[0].RuleID != view.Rules[0].RuleID {
		t.Fatalf("request identity not remapped: %+v", view)
	}
	if _, err := svc.PublishBatchEligibilitySchedule(ctx, checker, application.PublishBatchEligibilitySchedule{ScheduleID: created.ScheduleID, ReasonCode: "OPERATING_REQUIREMENT", Key: "source-eligibility-publish-001"}); !errors.Is(err, application.ErrBatchEligibilityWriterUnsupported) {
		t.Fatalf("unacknowledged publish: %v", err)
	}
	pub, err := svc.PublishBatchEligibilitySchedule(ctx, checker, application.PublishBatchEligibilitySchedule{ScheduleID: created.ScheduleID, ReasonCode: "OPERATING_REQUIREMENT", Key: "source-eligibility-publish-001", SupportedSourceEvidenceVersion: &version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{ExpectedHeadID: pub.PublicationID, ReasonCode: "CORRECT_CONFIGURATION", Key: "source-eligibility-key-002"}); !errors.Is(err, application.ErrBatchEligibilityWriterUnsupported) {
		t.Fatalf("unacknowledged replacement: %v", err)
	}
	replacement, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{ExpectedHeadID: pub.PublicationID, ReasonCode: "CORRECT_CONFIGURATION", Key: "source-eligibility-key-002", SupportedSourceEvidenceVersion: &version})
	if err != nil {
		t.Fatalf("acknowledged removal create: %v", err)
	}
	removed, err := svc.ReadBatchEligibilitySchedule(ctx, maker, replacement.ScheduleID)
	if err != nil || len(removed.SourceEvidence) != 0 || removed.SourceCoverage != application.SourceCoverageUnreferenced {
		t.Fatalf("deliberate removal: %+v %v", removed, err)
	}

	// Even an application-role direct SQL writer cannot attach another
	// schedule's rule to a newly sealed schedule.
	err = db.WithTenantTx(ctx, h.App, db.TenantContext{TenantID: tenant, ActorID: maker.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		newID := uuid.New()
		body, e := json.Marshal(view.SourceEvidence)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_schedule
		(id,tenant_id,author_id,membership_id,reason_code,rule_count,source_evidence)
		VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT',0,$5)`, newID, tenant, maker.Principal.ActorID, maker.MembershipID, body)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE platform.health_finance_policy_batch_eligibility_schedule SET sealed=true WHERE tenant_id=$1 AND id=$2`, tenant, newID)
		return e
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("foreign source ownership rejection: %v", err)
	}
	err = db.WithTenantTx(ctx, h.App, db.TenantContext{TenantID: tenant, ActorID: maker.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_content
		(id,tenant_id,field_key,scope_type,value_integer,created_by,membership_id,source_evidence)
		VALUES($1,$2,'health.inpatient.backdate_days','tenant',10,$3,$4,$5)`,
			uuid.New(), tenant, maker.Principal.ActorID, maker.MembershipID,
			`[{"sourceId":"BAD","unexpected":"untrusted"}]`)
		return e
	})
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("malformed source DB check: %v", err)
	}
	err = db.WithTenantTx(ctx, h.App, db.TenantContext{TenantID: tenant, ActorID: maker.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		badURL := `[{"sourceId":"MEDIGAP-1.9","title":"Guide","revision":"1.9","sha256":"` + strings.Repeat("a", 64) + `","locator":"physical page 19","sourceRuleId":"MED-BATCH-001","basis":"PROJECT_BASELINE","url":"https://example.org/%ZZ"}]`
		_, e := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_content
		(id,tenant_id,field_key,scope_type,value_integer,created_by,membership_id,source_evidence)
		VALUES($1,$2,'health.inpatient.backdate_days','tenant',10,$3,$4,$5)`,
			uuid.New(), tenant, maker.Principal.ActorID, maker.MembershipID, badURL)
		return e
	})
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("malformed source URL DB check: %v", err)
	}
}
