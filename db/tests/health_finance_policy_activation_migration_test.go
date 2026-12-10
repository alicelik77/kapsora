package dbtests

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestHealthFinancePolicyInvoiceActivationConstraintsAndRLS(t *testing.T) {
	s := seedPolicySchema(t)
	if err := s.exec(`INSERT INTO platform.health_finance_policy_publication
		(tenant_id,schedule_id,published_by,membership_id,reason_code)
		VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT')`, s.tenant, s.schedule, s.actor, s.member); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO platform.health_finance_policy_invoice_activation
		(tenant_id,field_key,currency_selector,checked_schedule_id,actor_id,membership_id,reason_code,
		validator_version,legacy_source_status,legacy_normalized_value,legacy_row_version,
		legacy_created_at,legacy_updated_at,coverage_date_partitions,coverage_payer_contexts,review_fingerprint)
		VALUES($1,$2,$3,$4,$5,$6,'OPERATING_REQUIREMENT','invoice-parity-v1',$7,$8,$9,$10,$11,1,1,
		repeat('a',64))`
	valid := func(tenant uuid.UUID, key, selector, status, value string, version, created, updated any) error {
		return s.exec(insert, tenant, key, selector, s.schedule, s.actor, s.member, status, value, version, created, updated)
	}
	if err := valid(s.tenant, "billing.invoice_requires_image", "", "absent", "true", nil, nil, nil); err != nil {
		t.Fatalf("valid image: %v", err)
	}
	dbtest.ExpectSQLState(t, valid(s.tenant, "billing.invoice_requires_image", "", "absent", "true", nil, nil, nil), dbtest.SQLStateUniqueViolation, "duplicate currency-independent image")
	dbtest.ExpectSQLState(t, valid(s.tenant, "billing.invoice_requires_image", "TRY", "absent", "true", nil, nil, nil), dbtest.SQLStateCheckViolation, "image selector")
	dbtest.ExpectSQLState(t, valid(s.tenant, "billing.allocation_tolerance", "", "absent", "0.01", nil, nil, nil), dbtest.SQLStateCheckViolation, "missing money selector")
	dbtest.ExpectSQLState(t, valid(s.tenant, "billing.batch_max_invoices", "TRY", "absent", "1", nil, nil, nil), dbtest.SQLStateCheckViolation, "field whitelist")
	dbtest.ExpectSQLState(t, valid(s.other, "billing.allocation_tolerance", "TRY", "absent", "0.01", nil, nil, nil), dbtest.SQLStateForeignKeyViolation, "foreign publication")
	dbtest.ExpectSQLState(t, valid(s.tenant, "billing.allocation_tolerance", "TRY", "valid_legacy", "0.01", nil, "2026-01-01", "2026-01-01"), dbtest.SQLStateCheckViolation, "null valid row version")
	if err := valid(s.tenant, "billing.allocation_tolerance", "TRY", "valid_legacy", "0.01", int64(2), "2026-01-01", "2026-01-01"); err != nil {
		t.Fatalf("valid money: %v", err)
	}
	for _, sql := range []string{
		`UPDATE platform.health_finance_policy_invoice_activation SET reason_code='CORRECT_CONFIGURATION' WHERE tenant_id=$1`,
		`DELETE FROM platform.health_finance_policy_invoice_activation WHERE tenant_id=$1`,
	} {
		dbtest.ExpectSQLState(t, s.h.AdminExecErr(sql, s.tenant), dbtest.SQLStateIntegrityConstraint, "append-only activation")
	}
	ctx, cancel := s.h.Ctx()
	defer cancel()
	var rls, forced bool
	if err := s.h.Admin.QueryRow(ctx, `SELECT relrowsecurity,relforcerowsecurity FROM pg_class WHERE oid='platform.health_finance_policy_invoice_activation'::regclass`).Scan(&rls, &forced); err != nil || !rls || !forced {
		t.Fatalf("forced RLS: %v %v %v", rls, forced, err)
	}
	for _, tc := range []struct {
		tenant uuid.UUID
		want   int
	}{{s.tenant, 2}, {s.other, 0}} {
		var got int
		err := s.h.AppTx(tc.tenant, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_invoice_activation`).Scan(&got)
		})
		if err != nil || got != tc.want {
			t.Fatalf("tenant %s sees %d, want %d: %v", tc.tenant, got, tc.want, err)
		}
	}
	var unbound int
	if err := s.h.App.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_invoice_activation`).Scan(&unbound); err != nil || unbound != 0 {
		t.Fatalf("unbound sees %d: %v", unbound, err)
	}
}
