package dbtests

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestHealthFinancePolicyAdmissionActivationConstraintsAndRLS(t *testing.T) {
	s := seedPolicySchema(t)
	if e := s.exec(`INSERT INTO platform.health_finance_policy_publication(tenant_id,schedule_id,published_by,membership_id,reason_code) VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT')`, s.tenant, s.schedule, s.actor, s.member); e != nil {
		t.Fatal(e)
	}
	const insert = `INSERT INTO platform.health_finance_policy_admission_activation
	(tenant_id,checked_schedule_id,tenant_zone,date_basis,date_transition_ack,actor_id,membership_id,reason_code,validator_version,
	backdate_source_status,backdate_normalized_value,backdate_row_version,backdate_created_at,backdate_updated_at,
	future_source_status,future_normalized_value,future_row_version,future_created_at,future_updated_at,coverage_date_partitions,review_fingerprint)
	VALUES($1,$2,'UTC','tenant_calendar_day','utc_to_tenant_calendar_day_v1',$3,$4,'OPERATING_REQUIREMENT','admission-parity-v1',
	$5,3,$6,$7,$8,'absent',30,NULL,NULL,NULL,1,repeat('a',64))`
	insertRow := func(tenant uuid.UUID, status string, version, created, updated any) error {
		return s.exec(insert, tenant, s.schedule, s.actor, s.member, status, version, created, updated)
	}
	dbtest.ExpectSQLState(t, insertRow(s.tenant, "valid_legacy", nil, "2026-01-01", "2026-01-01"), dbtest.SQLStateCheckViolation, "null valid version")
	dbtest.ExpectSQLState(t, insertRow(s.other, "absent", nil, nil, nil), dbtest.SQLStateForeignKeyViolation, "foreign publication")
	if e := insertRow(s.tenant, "absent", nil, nil, nil); e != nil {
		t.Fatalf("valid activation: %v", e)
	}
	dbtest.ExpectSQLState(t, insertRow(s.tenant, "absent", nil, nil, nil), dbtest.SQLStateUniqueViolation, "one grouped activation")
	for _, sql := range []string{
		`UPDATE platform.health_finance_policy_admission_activation SET tenant_zone='Europe/Istanbul' WHERE tenant_id=$1`,
		`DELETE FROM platform.health_finance_policy_admission_activation WHERE tenant_id=$1`,
	} {
		dbtest.ExpectSQLState(t, s.h.AdminExecErr(sql, s.tenant), dbtest.SQLStateIntegrityConstraint, "append-only activation")
	}
	ctx, cancel := s.h.Ctx()
	defer cancel()
	var rls, forced bool
	if e := s.h.Admin.QueryRow(ctx, `SELECT relrowsecurity,relforcerowsecurity FROM pg_class WHERE oid='platform.health_finance_policy_admission_activation'::regclass`).Scan(&rls, &forced); e != nil || !rls || !forced {
		t.Fatalf("RLS %v %v %v", rls, forced, e)
	}
	for _, tc := range []struct {
		tenant uuid.UUID
		want   int
	}{{s.tenant, 1}, {s.other, 0}} {
		var got int
		e := s.h.AppTx(tc.tenant, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_admission_activation`).Scan(&got)
		})
		if e != nil || got != tc.want {
			t.Fatalf("tenant isolation got %d want %d: %v", got, tc.want, e)
		}
	}
}
