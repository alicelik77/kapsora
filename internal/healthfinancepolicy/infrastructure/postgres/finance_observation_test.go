package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestFinanceDaysObservationUsesPublishedHeadWithoutCurrency(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_FINANCE_DAYS_SHADOW")
	maker := policyCaller(h, tenant, "hf_finance_days_maker")
	checker := policyCaller(h, tenant, "hf_finance_days_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	submitted, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "hf-finance-days-submit"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "hf-finance-days-publish")); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := application.FinanceObservation{Tx: tx, TenantID: tenant, ResourceID: uuid.New(), Consumer: "reimbursement.submit",
			FieldKey: domain.ReimbursementDuplicateWindowDays, Now: time.Date(2026, 3, 20, 9, 0, 0, 0, time.UTC), ActualValue: "180"}
		got, err := (FinanceObserver{}).ObserveFinance(ctx, in)
		if err != nil {
			return err
		}
		if got.Status != "compared" || got.Field.Decision.Value.Integer != 180 || !got.Field.Equal {
			t.Fatalf("days shadow %+v", got)
		}
		in.Consumer = "settlement.approve"
		got, err = (FinanceObserver{}).ObserveFinance(ctx, in)
		if err != nil {
			return err
		}
		if got.Code != "shadow_context_invalid" {
			t.Fatalf("mismatched pair %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json,is_sensitive)
		VALUES($1,$2,'"classified"'::jsonb,true)`, tenant, string(domain.ReimbursementDuplicateWindowDays))
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := application.FinanceObservation{Tx: tx, TenantID: tenant, ResourceID: uuid.New(), Consumer: "reimbursement.create",
			FieldKey: domain.ReimbursementDuplicateWindowDays, Now: time.Date(2026, 3, 20, 9, 0, 0, 0, time.UTC), ActualValue: "180"}
		got, err := (FinanceObserver{}).ObserveFinance(ctx, in)
		if err != nil {
			return err
		}
		detail := got.AuditDetail()
		if got.Status != "compared" {
			t.Fatalf("sensitive row status %+v", got)
		}
		if _, ok := detail["policy_shadow_finance_field_equal"]; ok {
			t.Fatalf("sensitive equality leaked %v", detail)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`DELETE FROM platform.tenant_setting WHERE tenant_id=$1 AND setting_key=$2`, tenant, string(domain.ReimbursementDuplicateWindowDays))
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json,is_sensitive)
		VALUES($1,'billing.allocation_tolerance','null'::jsonb,false)`, tenant)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := application.FinanceObservation{Tx: tx, TenantID: tenant, ResourceID: uuid.New(), Consumer: "reimbursement.submit",
			FieldKey: domain.ReimbursementDuplicateWindowDays, Now: time.Date(2026, 3, 20, 9, 0, 0, 0, time.UTC), ActualValue: "180"}
		got, err := (FinanceObserver{}).ObserveFinance(ctx, in)
		if err != nil {
			return err
		}
		if got.Status != "compared" || !got.Field.Equal {
			t.Fatalf("unrelated null changed selected comparison %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
