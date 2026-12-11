package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func testMonthlyRule() application.BatchEligibilityRule {
	return application.BatchEligibilityRule{EffectiveFrom: "2026-01-01", Grouping: application.BatchGroupingNone,
		MonthlyCountException: &application.MonthlyCountException{DefinitionVersion: application.MonthlyCountDefinitionVersion,
			DateBasis: "INVOICE_DATE", Cohort: "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY", PopulationGrouping: "NONE",
			Statuses:  []string{"SETTLED", "SUBMITTED", "RETURNED", "REJECTED", "PARTIALLY_APPROVED", "IN_BATCH", "APPROVED"},
			CountMode: "INVOICE_ROWS", PopulationTiming: "COMMAND_SNAPSHOT", SourceRelation: "PREVIOUS_CALENDAR_MONTH",
			MemberMode: "ALL_MEMBERS_SOURCE_MONTH", ThresholdExclusive: 50, Waive: "MINIMUM"}}
}

func TestMonthlyExceptionSchemaTwoPublicationAndSeparateActivationBlockers(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_MONTHLY_ADMIN")
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Europe/Istanbul' WHERE id=$1`, tenant)
	maker := policyCaller(h, tenant, "monthly_maker_"+uuid.NewString()[:8])
	checker := policyCaller(h, tenant, "monthly_checker_"+uuid.NewString()[:8])
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	schema2, definition := 2, application.MonthlyCountDefinitionVersion
	if _, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{
		Key: "monthly-old-writer-create-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT", Rules: []application.BatchEligibilityRule{testMonthlyRule()},
	}); !errors.Is(err, application.ErrBatchEligibilityWriterUnsupported) {
		t.Fatalf("legacy writer created schema 2: %v", err)
	}
	createCommand := application.CreateBatchEligibilitySchedule{Key: "monthly-create-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT", Rules: []application.BatchEligibilityRule{testMonthlyRule()},
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition}
	draft, err := svc.CreateBatchEligibilitySchedule(ctx, maker, createCommand)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := svc.ReadBatchEligibilitySchedule(ctx, maker, draft.ScheduleID)
	if err != nil || stored.SchemaVersion != 2 || len(stored.Rules) != 1 || stored.Rules[0].MonthlyCountException == nil {
		t.Fatalf("stored %+v %v", stored, err)
	}
	statuses := stored.Rules[0].MonthlyCountException.Statuses
	for i := 1; i < len(statuses); i++ {
		if statuses[i-1] > statuses[i] {
			t.Fatalf("noncanonical statuses %v", statuses)
		}
	}
	if _, err := svc.PublishBatchEligibilitySchedule(ctx, checker, application.PublishBatchEligibilitySchedule{
		ScheduleID: draft.ScheduleID, Key: "monthly-old-writer-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	}); !errors.Is(err, application.ErrBatchEligibilityWriterUnsupported) {
		t.Fatalf("legacy checker published schema 2: %v", err)
	}
	publishCommand := application.PublishBatchEligibilitySchedule{ScheduleID: draft.ScheduleID, Key: "monthly-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition}
	pub, err := svc.PublishBatchEligibilitySchedule(ctx, checker, publishCommand)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{
		ExpectedHeadID: pub.PublicationID, Key: "monthly-old-writer-remove-" + uuid.NewString(), ReasonCode: "CORRECT_CONFIGURATION",
		Rules: []application.BatchEligibilityRule{{EffectiveFrom: "2026-01-01", Grouping: application.BatchGroupingNone}},
	}); !errors.Is(err, application.ErrBatchEligibilityWriterUnsupported) {
		t.Fatalf("legacy writer removed monthly-bearing head: %v", err)
	}
	preview, err := svc.PreviewMonthlyCountActivation(ctx, checker, pub.PublicationID)
	if err != nil || preview.Ready || preview.ExceptionRuleCount != 1 || preview.CapturedZone != "Europe/Istanbul" || len(preview.Blockers) < 2 {
		t.Fatalf("activation preview %+v %v", preview, err)
	}
	if active, err := svc.GetMonthlyCountActivation(ctx, checker); err != nil || active != nil {
		t.Fatalf("unexpected activation %+v %v", active, err)
	}
	forwardRules := []application.BatchEligibilityRule{{EffectiveFrom: "2026-01-01", Grouping: application.BatchGroupingNone}}
	forwardDraft, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{
		ExpectedHeadID: pub.PublicationID, Key: "monthly-forward-create-" + uuid.NewString(), ReasonCode: "CORRECT_CONFIGURATION",
		Rules: forwardRules, SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition})
	if err != nil {
		t.Fatalf("aware writer could not draft forward correction: %v", err)
	}
	if _, err := svc.PublishBatchEligibilitySchedule(ctx, checker, application.PublishBatchEligibilitySchedule{
		ScheduleID: forwardDraft.ScheduleID, ExpectedHeadID: pub.PublicationID,
		Key: "monthly-old-checker-forward-" + uuid.NewString(), ReasonCode: "CORRECT_CONFIGURATION",
	}); !errors.Is(err, application.ErrBatchEligibilityWriterUnsupported) {
		t.Fatalf("legacy checker published forward removal of schema 2: %v", err)
	}
	forwardPub, err := svc.PublishBatchEligibilitySchedule(ctx, checker, application.PublishBatchEligibilitySchedule{
		ScheduleID: forwardDraft.ScheduleID, ExpectedHeadID: pub.PublicationID,
		Key: "monthly-aware-checker-forward-" + uuid.NewString(), ReasonCode: "CORRECT_CONFIGURATION",
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition})
	if err != nil || forwardPub.PublicationID == uuid.Nil {
		t.Fatalf("aware checker could not publish forward correction: %+v %v", forwardPub, err)
	}
	if replay, err := svc.CreateBatchEligibilitySchedule(ctx, maker, createCommand); err != nil || !replay.Replayed || replay.ScheduleID != draft.ScheduleID {
		t.Fatalf("create receipt replay after later head: %+v %v", replay, err)
	}
	if replay, err := svc.PublishBatchEligibilitySchedule(ctx, checker, publishCommand); err != nil || !replay.Replayed || replay.PublicationID != pub.PublicationID {
		t.Fatalf("publish receipt replay after later head: %+v %v", replay, err)
	}
	schema1 := 1
	createCommand.SupportedSchemaVersion = &schema1
	createCommand.SupportedMonthlyCountExceptionDefinitionVersion = nil
	if _, err := svc.CreateBatchEligibilitySchedule(ctx, maker, createCommand); !errors.Is(err, application.ErrKeyReused) {
		t.Fatalf("changed capability reused create receipt key: %v", err)
	}
}

func TestMonthlyWriterLegacyReceiptReplaysAfterSchemaTwoHead(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_MONTHLY_WRITER_REPLAY")
	maker := policyCaller(h, tenant, "monthly_replay_maker_"+uuid.NewString()[:8])
	checker := policyCaller(h, tenant, "monthly_replay_checker_"+uuid.NewString()[:8])
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	legacyCreate := application.CreateBatchEligibilitySchedule{
		Key: "monthly-legacy-create-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		Rules: []application.BatchEligibilityRule{{EffectiveFrom: "2026-01-01", Grouping: application.BatchGroupingNone}},
	}
	legacyDraft, err := svc.CreateBatchEligibilitySchedule(ctx, maker, legacyCreate)
	if err != nil {
		t.Fatal(err)
	}
	legacyPublish := application.PublishBatchEligibilitySchedule{
		ScheduleID: legacyDraft.ScheduleID, Key: "monthly-legacy-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
	}
	legacyPub, err := svc.PublishBatchEligibilitySchedule(ctx, checker, legacyPublish)
	if err != nil {
		t.Fatal(err)
	}
	schema2, definition := 2, application.MonthlyCountDefinitionVersion
	modernDraft, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{
		ExpectedHeadID: legacyPub.PublicationID, Key: "monthly-replay-modern-create-" + uuid.NewString(),
		ReasonCode: "CORRECT_CONFIGURATION", Rules: []application.BatchEligibilityRule{testMonthlyRule()},
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishBatchEligibilitySchedule(ctx, checker, application.PublishBatchEligibilitySchedule{
		ScheduleID: modernDraft.ScheduleID, ExpectedHeadID: legacyPub.PublicationID,
		Key: "monthly-replay-modern-publish-" + uuid.NewString(), ReasonCode: "CORRECT_CONFIGURATION",
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition,
	}); err != nil {
		t.Fatal(err)
	}
	if replay, err := svc.CreateBatchEligibilitySchedule(ctx, maker, legacyCreate); err != nil || !replay.Replayed || replay.ScheduleID != legacyDraft.ScheduleID {
		t.Fatalf("legacy create receipt did not replay after schema 2 publication: %+v %v", replay, err)
	}
	if replay, err := svc.PublishBatchEligibilitySchedule(ctx, checker, legacyPublish); err != nil || !replay.Replayed || replay.PublicationID != legacyPub.PublicationID {
		t.Fatalf("legacy publish receipt did not replay after schema 2 publication: %+v %v", replay, err)
	}
}
