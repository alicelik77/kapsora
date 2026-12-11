package dbtests

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestHealthFinancePolicyFinanceActivationConstraintsAndRLS(t *testing.T) {
	s := seedPolicySchema(t)
	if e := s.exec(`INSERT INTO platform.health_finance_policy_publication(tenant_id,schedule_id,published_by,membership_id,reason_code) VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT')`, s.tenant, s.schedule, s.actor, s.member); e != nil {
		t.Fatal(e)
	}
	const insert = `INSERT INTO platform.health_finance_policy_finance_activation
	(tenant_id,field_key,currency_selector,checked_schedule_id,actor_id,membership_id,reason_code,validator_version,
	legacy_source_status,legacy_normalized_value,legacy_row_version,legacy_created_at,legacy_updated_at,
	coverage_date_partitions,coverage_payer_contexts,review_fingerprint)
	VALUES($1,$2,$3,$4,$5,$6,'OPERATING_REQUIREMENT','finance-field-parity-v1',$7,$8,$9,$10,$11,1,1,repeat('a',64))`
	insertRow := func(tenant uuid.UUID, key, selector, status, value string, version, created, updated any) error {
		return s.exec(insert, tenant, key, selector, s.schedule, s.actor, s.member, status, value, version, created, updated)
	}
	dbtest.ExpectSQLState(t, insertRow(s.tenant, "billing.batch_decision_threshold", "", "absent", "100000", nil, nil, nil), dbtest.SQLStateCheckViolation, "money selector")
	dbtest.ExpectSQLState(t, insertRow(s.tenant, "billing.reimbursement_duplicate_window_days", "TRY", "absent", "180", nil, nil, nil), dbtest.SQLStateCheckViolation, "days selector")
	dbtest.ExpectSQLState(t, insertRow(s.tenant, "billing.invoice_requires_image", "", "absent", "true", nil, nil, nil), dbtest.SQLStateCheckViolation, "allowlist")
	dbtest.ExpectSQLState(t, insertRow(s.tenant, "billing.batch_decision_threshold", "TRY", "valid_legacy", "100000", nil, "2026-01-01", "2026-01-01"), dbtest.SQLStateCheckViolation, "missing source version")
	dbtest.ExpectSQLState(t, insertRow(s.other, "billing.batch_decision_threshold", "TRY", "absent", "100000", nil, nil, nil), dbtest.SQLStateForeignKeyViolation, "tenant publication")
	if e := insertRow(s.tenant, "billing.batch_decision_threshold", "TRY", "absent", "100000", nil, nil, nil); e != nil {
		t.Fatal(e)
	}
	dbtest.ExpectSQLState(t, insertRow(s.tenant, "billing.batch_decision_threshold", "TRY", "absent", "100000", nil, nil, nil), dbtest.SQLStateUniqueViolation, "tuple unique")
	if e := insertRow(s.tenant, "billing.batch_decision_threshold", "USD", "absent", "100000", nil, nil, nil); e != nil {
		t.Fatalf("independent currency: %v", e)
	}
	if e := insertRow(s.tenant, "billing.settlement_checker_threshold", "TRY", "absent", "50000", nil, nil, nil); e != nil {
		t.Fatalf("independent field: %v", e)
	}
	if e := insertRow(s.tenant, "billing.reimbursement_duplicate_window_days", "", "absent", "180", nil, nil, nil); e != nil {
		t.Fatalf("tenant-only days: %v", e)
	}
	for _, sql := range []string{
		`UPDATE platform.health_finance_policy_finance_activation SET legacy_normalized_value='1' WHERE tenant_id=$1`,
		`DELETE FROM platform.health_finance_policy_finance_activation WHERE tenant_id=$1`,
	} {
		dbtest.ExpectSQLState(t, s.h.AdminExecErr(sql, s.tenant), dbtest.SQLStateIntegrityConstraint, "append only")
	}
	ctx, cancel := s.h.Ctx()
	defer cancel()
	var rls, forced bool
	if e := s.h.Admin.QueryRow(ctx, `SELECT relrowsecurity,relforcerowsecurity FROM pg_class WHERE oid='platform.health_finance_policy_finance_activation'::regclass`).Scan(&rls, &forced); e != nil || !rls || !forced {
		t.Fatalf("RLS %v %v %v", rls, forced, e)
	}
	for _, tc := range []struct {
		tenant uuid.UUID
		want   int
	}{{s.tenant, 4}, {s.other, 0}} {
		var got int
		e := s.h.AppTx(tc.tenant, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_finance_activation`).Scan(&got)
		})
		if e != nil || got != tc.want {
			t.Fatalf("tenant isolation got %d want %d: %v", got, tc.want, e)
		}
	}
}
