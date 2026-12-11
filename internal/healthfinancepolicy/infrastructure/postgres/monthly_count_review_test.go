package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func monthlyReviewException() application.MonthlyCountException {
	return application.MonthlyCountException{
		DefinitionVersion: application.MonthlyCountDefinitionVersion,
		DateBasis:         "INVOICE_DATE", Cohort: "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY",
		PopulationGrouping: "NONE", Statuses: []string{
			"SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED", "REJECTED", "SETTLED",
		},
		CountMode: "INVOICE_ROWS", PopulationTiming: "COMMAND_SNAPSHOT",
		SourceRelation: "PREVIOUS_CALENDAR_MONTH", MemberMode: "ALL_MEMBERS_SOURCE_MONTH",
		ThresholdExclusive: 50, Waive: "MINIMUM",
	}
}

func TestMonthlyCountReviewPublishedExceptionIsImmutable(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_MONTHLY_IMMUTABLE_REVIEW")
	maker := policyCaller(h, tenant, "monthly_review_maker")
	checker := policyCaller(h, tenant, "monthly_review_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	schema2 := 2
	definition := application.MonthlyCountDefinitionVersion
	created, err := svc.CreateBatchEligibilitySchedule(ctx, maker, application.CreateBatchEligibilitySchedule{
		Key: "monthly-review-create-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition,
		Rules: []application.BatchEligibilityRule{{
			EffectiveFrom: "2026-01-01", Grouping: application.BatchGroupingNone,
			MonthlyCountException: func() *application.MonthlyCountException { v := monthlyReviewException(); return &v }(),
		}},
	})
	if err != nil {
		t.Fatalf("create monthly schedule: %v", err)
	}
	if _, err := svc.PublishBatchEligibilitySchedule(ctx, checker, application.PublishBatchEligibilitySchedule{
		ScheduleID: created.ScheduleID, Key: "monthly-review-publish-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		SupportedSchemaVersion: &schema2, SupportedMonthlyCountExceptionDefinitionVersion: &definition,
	}); err != nil {
		t.Fatalf("publish monthly schedule: %v", err)
	}
	var ruleID uuid.UUID
	if err := h.Admin.QueryRow(ctx,
		`SELECT rule_id FROM platform.health_finance_policy_monthly_count_exception WHERE tenant_id=$1 AND schedule_id=$2`,
		tenant, created.ScheduleID,
	).Scan(&ruleID); err != nil {
		t.Fatalf("load monthly rule: %v", err)
	}
	for _, tc := range []struct{ name, sql string }{
		{"update", `UPDATE platform.health_finance_policy_monthly_count_exception SET waive='BOTH' WHERE tenant_id=$1 AND rule_id=$2`},
		{"delete", `DELETE FROM platform.health_finance_policy_monthly_count_exception WHERE tenant_id=$1 AND rule_id=$2`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, tc.sql, tenant, ruleID)
				return err
			})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "42501" && pgErr.Code != "23514" {
				t.Fatalf("app-role %s exception: want privilege or immutable rejection, got %v", tc.name, err)
			}
		})
	}
	err = h.AdminExecErr(`UPDATE platform.health_finance_policy_monthly_count_exception SET waive='BOTH' WHERE tenant_id=$1 AND rule_id=$2`, tenant, ruleID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != dbtest.SQLStateIntegrityConstraint {
		t.Fatalf("owner-level update of published exception: want append-only rejection, got %v", err)
	}
}

// The ordinary application role must not be able to inspect clinical class or
// invoice-level population evidence, even when the tenant has no proof rows yet.
func TestMonthlyCountReviewRestrictedEvidenceSelectDeniedToAppRole(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_MONTHLY_RESTRICTED_REVIEW")
	for _, tc := range []struct{ table, column string }{
		{"platform.health_finance_policy_monthly_count_decision", "selected_case_type"},
		{"platform.health_finance_policy_monthly_count_member", "lineage"},
		{"platform.health_finance_policy_monthly_count_witness", "lineage"},
	} {
		t.Run(tc.table, func(t *testing.T) {
			err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
				var sensitive any
				return tx.QueryRow(ctx, "SELECT "+tc.column+" FROM "+tc.table+" LIMIT 1").Scan(&sensitive)
			})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
				t.Fatalf("ordinary app role SELECT %s.%s: want 42501, got %v", tc.table, tc.column, err)
			}
		})
	}
}

// The app role may call only the class-only projection; the raw projection is
// private and the real-invoice path is exercised in the billing package tests.
func TestMonthlyCountReviewClassOnlyProjectionGrant(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_MONTHLY_PROJECTION_REVIEW")
	err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		var classOnly, raw bool
		if err := tx.QueryRow(ctx, `SELECT
			has_function_privilege(current_user,'claim.monthly_invoice_case_classification_json(uuid,uuid,uuid)','EXECUTE'),
			has_function_privilege(current_user,'claim.monthly_invoice_case_classification_full(uuid,uuid,uuid)','EXECUTE')`).
			Scan(&classOnly, &raw); err != nil {
			return err
		}
		if !classOnly || raw {
			t.Fatalf("projection grants: class-only=%t raw=%t", classOnly, raw)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read app-role projection grants: %v", err)
	}
}

// A direct resolver caller must not combine policy and population reads under
// READ COMMITTED, even if SubmitBatch and the factual preview normally use RR.
func TestMonthlyCountReviewDirectResolverRejectsReadCommitted(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_MONTHLY_RC_REVIEW")
	v := monthlyReviewException()
	err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		_, err := (MonthlyCountResolver{}).ResolveMonthlyCount(ctx, application.MonthlyCountDecisionRequest{
			Tx: tx, TenantID: tenant, PayerID: uuid.New(), MemberIDs: []uuid.UUID{uuid.New()}, Preview: true,
			Coupled: application.CoupledBatchPolicyDecision{
				Count: application.BatchCountDecision{Active: true},
				Eligibility: application.BatchEligibilityDecision{
					Active: true, RuleID: uuid.New(), MonthlyCountException: &v,
				},
			},
		})
		return err
	})
	if !errors.Is(err, application.ErrMonthlyCountConfiguration) {
		t.Fatalf("direct READ COMMITTED resolver: want configuration rejection, got %v", err)
	}
}

func TestMonthlyCountReviewCaptureTableAndCommandArePrivate(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_MONTHLY_CAPTURE_PRIVATE_REVIEW")
	for _, tc := range []struct{ name, sql string }{
		{"capture lineage SELECT", `SELECT lineage FROM claim.invoice_classification_capture LIMIT 1`},
		{"direct capture EXECUTE", `SELECT claim.capture_invoice_classification($1,$2,$3)`},
		{"raw lineage projection EXECUTE", `SELECT claim.monthly_invoice_case_classification_full($1,$2,$3)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
				var result any
				if tc.name == "capture lineage SELECT" {
					return tx.QueryRow(ctx, tc.sql).Scan(&result)
				}
				return tx.QueryRow(ctx, tc.sql, tenant, uuid.New(), uuid.New()).Scan(&result)
			})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != dbtest.SQLStateInsufficientPrivilege {
				t.Fatalf("%s: want app-role 42501, got %v", tc.name, err)
			}
		})
	}
}
