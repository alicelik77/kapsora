package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func batchObservationInput(tenant uuid.UUID, tx pgx.Tx) application.BatchObservation {
	return application.BatchObservation{Tx: tx, TenantID: tenant, BatchID: uuid.New(), Consumer: "batch.submit",
		PeriodFrom: time.Date(2026, 3, 17, 0, 0, 0, 0, time.UTC),
		Now:        time.Date(2026, 3, 18, 22, 30, 0, 0, time.UTC), Currency: "TRY",
		InvoiceCount: 1, Amount: "100000", ActualMinInvoices: 1, ActualMaxInvoices: 500,
		ActualDecisionThreshold: "100000"}
}

func TestBatchObservationNoHeadPayerZoneAndPublishedDefaults(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_BATCH_SHADOW_DEFAULT")
	foreign := h.CreateTenant("HF_BATCH_SHADOW_FOREIGN")
	foreignPayer := h.CreateTenantOrganization(foreign, "Foreign batch payer", "PAYER")
	nonPayer := h.CreateTenantOrganization(tenant, "Batch provider", "PROVIDER")
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := batchObservationInput(tenant, tx)
		got, err := (BatchObserver{}).ObserveBatch(ctx, in)
		if err != nil {
			return err
		}
		if got.Status != "no_published_head" {
			t.Fatalf("no head: %+v", got)
		}
		in.PayerID = foreignPayer
		got, err = (BatchObserver{}).ObserveBatch(ctx, in)
		if err != nil {
			return err
		}
		if got.Code != "shadow_payer_invalid" {
			t.Fatalf("foreign payer: %+v", got)
		}
		in.PayerID = nonPayer
		got, err = (BatchObserver{}).ObserveBatch(ctx, in)
		if err != nil {
			return err
		}
		if got.Code != "shadow_payer_invalid" {
			t.Fatalf("nonpayer: %+v", got)
		}
		in.PayerID = uuid.Nil
		in.Currency = "bad"
		got, err = (BatchObserver{}).ObserveBatch(ctx, in)
		if err != nil {
			return err
		}
		if got.Code != "shadow_context_invalid" {
			t.Fatalf("bad currency before head: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	maker := policyCaller(h, tenant, "hf_batch_default_maker")
	checker := policyCaller(h, tenant, "hf_batch_default_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	submitted, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "hf-batch-default-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "hf-batch-default-publish-001")); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (BatchObserver{}).ObserveBatch(ctx, batchObservationInput(tenant, tx))
		if err != nil {
			return err
		}
		if got.Status != "compared" || got.RevisionID != submitted.ScheduleRevisionID || !got.FieldsEqual ||
			got.Minimum.Decision.Provenance.Origin != "application_default" || got.PolicyThresholdExceeded {
			t.Fatalf("published defaults: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	foreignMaker := policyCaller(h, foreign, "hf_batch_foreign_maker")
	foreignChecker := policyCaller(h, foreign, "hf_batch_foreign_checker")
	foreignSchedule, err := svc.SubmitSchedule(context.Background(), foreignMaker, policySubmit(uuid.Nil, nil, "hf-batch-foreign-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), foreignChecker, policyPublish(foreignSchedule.ScheduleRevisionID, uuid.Nil, "hf-batch-foreign-publish-001")); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(foreign, func(ctx context.Context, tx pgx.Tx) error {
		in := batchObservationInput(foreign, tx)
		in.Currency = "EUR"
		in.PayerID = foreignPayer
		got, err := (BatchObserver{}).ObserveBatch(ctx, in)
		if err != nil {
			return err
		}
		if got.Status != "compared" || got.RevisionID != foreignSchedule.ScheduleRevisionID ||
			got.Threshold.Decision.Value.Currency != "EUR" || got.RevisionID == submitted.ScheduleRevisionID {
			t.Fatalf("tenant/currency isolation: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Local' WHERE id=$1`, tenant)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (BatchObserver{}).ObserveBatch(ctx, batchObservationInput(tenant, tx))
		if err != nil {
			return err
		}
		if got.Code != "shadow_zone_invalid" {
			t.Fatalf("bad zone: %+v", got)
		}
		if _, exists := got.AuditDetail()["policy_shadow_tenant_zone"]; exists {
			t.Fatal("zone leaked")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBatchObservationDatesBlockedInventoryAndSavepoint(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_BATCH_SHADOW_CONTENT")
	maker := policyCaller(h, tenant, "hf_batch_content_maker")
	checker := policyCaller(h, tenant, "hf_batch_content_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	min, err := svc.CreateContent(context.Background(), maker, application.CreateContentCommand{
		Content: application.ContentInput{Key: domain.BatchMinInvoices, Scope: domain.Tenant, Value: "2"},
		Key:     "hf-batch-min-content-001", ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	threshold, err := svc.CreateContent(context.Background(), maker, application.CreateContentCommand{
		Content: application.ContentInput{Key: domain.BatchDecisionThreshold, Scope: domain.Tenant, Currency: "TRY", Value: "90000"},
		Key:     "hf-batch-threshold-content-001", ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, []application.IntervalInput{
		{ContentVersionID: min.ContentVersionID, From: "2026-03-17"},
		{ContentVersionID: threshold.ContentVersionID, From: "2026-03-19"},
	}, "hf-batch-content-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "hf-batch-content-publish-001")); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Asia/Tokyo' WHERE id=$1`, tenant)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := batchObservationInput(tenant, tx)
		got, err := (BatchObserver{}).ObserveBatch(ctx, in)
		if err != nil {
			return err
		}
		if got.Status != "compared" || got.CountDay != "2026-03-17" || got.CommandDay != "2026-03-19" ||
			got.Minimum.Decision.Value.Integer != 2 || got.Threshold.Decision.Value.String() != "90000" ||
			got.PolicyCountAccepted || !got.PolicyThresholdExceeded || got.ActualThresholdExceeded {
			t.Fatalf("date and predicate selection: %+v", got)
		}
		in.Consumer, in.Amount = "batch.decide", "85000"
		decide, err := (BatchObserver{}).ObserveBatch(ctx, in)
		if err != nil {
			return err
		}
		if decide.Minimum.Decision.Key != "" || decide.PolicyThresholdExceeded || decide.CommandDay != "2026-03-19" {
			t.Fatalf("decide threshold only: %+v", decide)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json,is_sensitive) VALUES($1,$2,'"secret"'::jsonb,true)`, tenant, domain.SettlementCheckerThreshold)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (BatchObserver{}).ObserveBatch(ctx, batchObservationInput(tenant, tx))
		if err != nil {
			return err
		}
		if got.Status != "compared" {
			t.Fatalf("blocked inventory status: %+v", got)
		}
		for _, key := range []string{"policy_shadow_fields_equal", "policy_shadow_count_acceptance_equal", "policy_shadow_threshold_exceeded_equal"} {
			if _, exists := got.AuditDetail()[key]; exists {
				t.Fatalf("blocked parity %s", key)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`UPDATE platform.tenant_setting SET value_json='null'::jsonb,is_sensitive=false WHERE tenant_id=$1 AND setting_key=$2`, tenant, domain.SettlementCheckerThreshold)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (BatchObserver{}).ObserveBatch(ctx, batchObservationInput(tenant, tx))
		if err != nil {
			return err
		}
		if got.Status != "compared" || !got.Threshold.Inventory.Blocker {
			t.Fatalf("null group blocker: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`UPDATE platform.tenant_setting SET value_json='"100"'::jsonb WHERE tenant_id=$1 AND setting_key=$2`, tenant, domain.SettlementCheckerThreshold)
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json) VALUES($1,$2,'"3"'::jsonb)`, tenant, domain.BatchMinInvoices)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (BatchObserver{}).ObserveBatch(ctx, batchObservationInput(tenant, tx))
		if err != nil {
			return err
		}
		if got.Status != "compared" || got.Minimum.LegacyObservedMatchesActual {
			t.Fatalf("changed source attribution: %+v", got)
		}
		if got.AuditDetail()["policy_shadow_batch_min_invoices_legacy_code"] != "legacy_changed_or_unavailable" {
			t.Fatal(got.AuditDetail())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := batchObservationInput(tenant, &failingHeadTx{Tx: tx, failHead: true})
		got, err := (BatchObserver{}).ObserveBatch(ctx, in)
		if err != nil {
			return err
		}
		if got.Code != "shadow_read_unavailable" {
			t.Fatalf("SQL failure: %+v", got)
		}
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil {
			return err
		}
		if one != 1 {
			t.Fatal(one)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBatchObservationTransactionControlAndCancellation(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_BATCH_SHADOW_TX")
	err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := batchObservationInput(tenant, &failedCleanupTx{failingHeadTx: failingHeadTx{Tx: tx}})
		_, err := (BatchObserver{}).ObserveBatch(ctx, in)
		if err == nil {
			t.Fatal("failed rollback swallowed")
		}
		return err
	})
	if err == nil {
		t.Fatal("outer transaction accepted broken savepoint")
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := (BatchObserver{}).ObserveBatch(cancelled, batchObservationInput(tenant, tx))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation = %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
