package dbtests

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

type policySchemaSeed struct {
	h              *dbtest.Harness
	tenant, other  uuid.UUID
	actor, member  uuid.UUID
	otherMember    uuid.UUID
	content, empty uuid.UUID
	schedule       uuid.UUID
}

func seedPolicySchema(t *testing.T) policySchemaSeed {
	t.Helper()
	h := dbtest.New(t)
	s := policySchemaSeed{h: h}
	s.tenant = h.CreateTenant("POLICY_SCHEMA_A")
	s.other = h.CreateTenant("POLICY_SCHEMA_B")
	s.actor = h.CreateActor("policy-schema-actor", "Synthetic")
	s.member = h.CreateMembership(s.tenant, s.actor)
	s.otherMember = h.CreateMembership(s.other, s.actor)
	s.content, s.schedule, s.empty = uuid.New(), uuid.New(), uuid.New()
	if err := s.exec(`INSERT INTO platform.health_finance_policy_content
		(id,tenant_id,field_key,scope_type,value_integer,created_by,membership_id)
		VALUES($1,$2,'billing.batch_min_invoices','tenant',2,$3,$4)`, s.content, s.tenant, s.actor, s.member); err != nil {
		t.Fatalf("seed content: %v", err)
	}
	if err := s.exec(`WITH proposal AS (INSERT INTO platform.health_finance_policy_schedule
		(id,tenant_id,entry_count,created_by,membership_id,reason_code)
		VALUES($1,$2,1,$3,$4,'OPERATING_REQUIREMENT') RETURNING id,tenant_id)
		INSERT INTO platform.health_finance_policy_schedule_entry
		(tenant_id,schedule_id,ordinal,content_id,effective_from)
		SELECT tenant_id,id,0,$5,'2026-01-01' FROM proposal`,
		s.schedule, s.tenant, s.actor, s.member, s.content); err != nil {
		t.Fatalf("seed sealed schedule: %v", err)
	}
	if err := s.exec(`INSERT INTO platform.health_finance_policy_schedule
		(id,tenant_id,entry_count,created_by,membership_id,reason_code)
		VALUES($1,$2,0,$3,$4,'OPERATING_REQUIREMENT')`, s.empty, s.tenant, s.actor, s.member); err != nil {
		t.Fatalf("seed empty schedule: %v", err)
	}
	return s
}

// exec uses the schema-owner connection so each case reaches the SQL constraint under test.
// The actor GUC is still bound because policy authorship must be checked by the trigger.
func (s policySchemaSeed) exec(sql string, args ...any) error {
	ctx, cancel := s.h.Ctx()
	defer cancel()
	tx, err := s.h.Admin.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.actor_id',$1,true)`, s.actor.String()); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func TestHealthFinancePolicyMigration61To62PreservesStateWithoutGrants(t *testing.T) {
	h := dbtest.NewAtVersion(t, 61)
	s := seedRoleChange(t, h, "POLICY_UPGRADE")
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json)
		VALUES($1,'accommodation.hold_minutes','27'::jsonb)`, s.tenant)
	h.AdminExec(`INSERT INTO iam.access_grant
		(tenant_id,tenant_membership_id,role_id,scope_type,valid_period,granted_by,grant_reason)
		VALUES($1,$2,$3,'TENANT',tstzrange('2025-01-01','2027-01-01','[)'),$4,'legacy fixture')`,
		s.tenant, s.members[0], s.role, s.actors[1])
	const snapshot = `SELECT jsonb_build_object(
		'settings',(SELECT jsonb_agg(to_jsonb(x) ORDER BY x.setting_key) FROM platform.tenant_setting x WHERE x.tenant_id=$1),
		'roles',(SELECT jsonb_agg(to_jsonb(x) ORDER BY x.id) FROM iam.role x WHERE x.tenant_id=$1),
		'role_permissions',(SELECT jsonb_agg(to_jsonb(x) ORDER BY x.permission_code) FROM iam.role_permission x WHERE x.tenant_id=$1),
		'grants',(SELECT jsonb_agg(to_jsonb(x) ORDER BY x.id) FROM iam.access_grant x WHERE x.tenant_id=$1))::text`
	ctx, cancel := h.Ctx()
	defer cancel()
	var before, after string
	if err := h.Admin.QueryRow(ctx, snapshot, s.tenant).Scan(&before); err != nil {
		t.Fatalf("snapshot before: %v", err)
	}
	status, err := dbmigrate.UpTo(h.AdminURL, 62)
	if err != nil || status.Version != 62 || status.Dirty {
		t.Fatalf("upgrade 61 to 62: %+v %v", status, err)
	}
	if err := h.Admin.QueryRow(ctx, snapshot, s.tenant).Scan(&after); err != nil {
		t.Fatalf("snapshot after: %v", err)
	}
	if before != after {
		t.Fatal("migration changed existing settings, roles, role permissions, or grants")
	}
	var definitions, rolePermissions, grants int
	err = h.Admin.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM iam.permission WHERE code IN
		 ('health_finance_policy.read','health_finance_policy.draft','health_finance_policy.publish')
		 AND ((code='health_finance_policy.read' AND sensitivity='NORMAL') OR
		 (code IN ('health_finance_policy.draft','health_finance_policy.publish') AND sensitivity='SENSITIVE'))),
		(SELECT count(*) FROM iam.role_permission WHERE permission_code LIKE 'health_finance_policy.%'),
		(SELECT count(*) FROM iam.access_grant g JOIN iam.role_permission rp
		 ON rp.tenant_id=g.tenant_id AND rp.role_id=g.role_id
		 WHERE rp.permission_code LIKE 'health_finance_policy.%')`).Scan(&definitions, &rolePermissions, &grants)
	if err != nil || definitions != 3 || rolePermissions != 0 || grants != 0 {
		t.Fatalf("catalog/role permissions/grants = %d/%d/%d, err %v", definitions, rolePermissions, grants, err)
	}
}

func TestHealthFinancePolicySchemaRLSAndTenantReferences(t *testing.T) {
	s := seedPolicySchema(t)
	if err := s.exec(`INSERT INTO platform.health_finance_policy_publication
		(tenant_id,schedule_id,published_by,membership_id,reason_code)
		VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT')`,
		s.tenant, s.schedule, s.actor, s.member); err != nil {
		t.Fatalf("seed RLS publication: %v", err)
	}
	if err := s.exec(`INSERT INTO platform.health_finance_policy_head(tenant_id,schedule_id)
		VALUES($1,$2)`, s.tenant, s.schedule); err != nil {
		t.Fatalf("seed RLS head: %v", err)
	}
	if err := s.exec(`INSERT INTO platform.health_finance_policy_command_receipt
		(tenant_id,actor_id,membership_id,operation_code,key_hash,request_hash,result_body)
		VALUES($1,$2,$3,'schedule.publish',sha256('key'::bytea),sha256('request'::bytea),'{}'::bytea)`,
		s.tenant, s.actor, s.member); err != nil {
		t.Fatalf("seed RLS receipt: %v", err)
	}
	ctx, cancel := s.h.Ctx()
	defer cancel()
	var protected int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM pg_class WHERE oid=ANY(ARRAY[
		'platform.health_finance_policy_content'::regclass,
		'platform.health_finance_policy_schedule'::regclass,
		'platform.health_finance_policy_schedule_entry'::regclass,
		'platform.health_finance_policy_publication'::regclass,
		'platform.health_finance_policy_head'::regclass,
		'platform.health_finance_policy_command_receipt'::regclass])
		AND relrowsecurity AND relforcerowsecurity`).Scan(&protected); err != nil || protected != 6 {
		t.Fatalf("forced RLS tables = %d, err %v; want 6", protected, err)
	}
	for _, tc := range []struct {
		table string
		own   int
	}{
		{"content", 1}, {"schedule", 2}, {"schedule_entry", 1},
		{"publication", 1}, {"head", 1}, {"command_receipt", 1},
	} {
		query := `SELECT count(*) FROM platform.health_finance_policy_` + tc.table
		for _, tenant := range []uuid.UUID{s.tenant, s.other} {
			var count int
			err := s.h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx, query).Scan(&count)
			})
			want := 0
			if tenant == s.tenant {
				want = tc.own
			}
			if err != nil || count != want {
				t.Fatalf("tenant %s %s count = %d, err %v; want %d", tenant, tc.table, count, err, want)
			}
		}
		var unbound int
		if err := s.h.App.QueryRow(ctx, query).Scan(&unbound); err != nil || unbound != 0 {
			t.Fatalf("unbound %s count = %d, err %v", tc.table, unbound, err)
		}
	}
	// Admin bypasses RLS, so these generated reads must also bind the tenant explicitly.
	queries := sqlcgen.New(s.h.Admin)
	if _, err := queries.HealthFinancePolicyGetContent(ctx, sqlcgen.HealthFinancePolicyGetContentParams{
		TenantID: s.tenant, ID: s.content,
	}); err != nil {
		t.Fatalf("owner-tenant generated content read: %v", err)
	}
	if _, err := queries.HealthFinancePolicyGetContent(ctx, sqlcgen.HealthFinancePolicyGetContentParams{
		TenantID: s.other, ID: s.content,
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("bypass-RLS foreign content read: got %v, want no rows", err)
	}
	if _, err := queries.HealthFinancePolicyGetSchedule(ctx, sqlcgen.HealthFinancePolicyGetScheduleParams{
		TenantID: s.other, ID: s.schedule,
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("bypass-RLS foreign schedule read: got %v, want no rows", err)
	}
	dbtest.ExpectSQLState(t, s.exec(`INSERT INTO platform.health_finance_policy_schedule_entry
		(tenant_id,schedule_id,ordinal,content_id,effective_from)
		VALUES($1,$2,0,$3,'2026-01-01')`, s.other, s.schedule, s.content),
		dbtest.SQLStateCheckViolation, "cross-tenant schedule blocked by entry-bound trigger")
	dbtest.ExpectSQLState(t, s.exec(`WITH proposal AS (INSERT INTO platform.health_finance_policy_schedule
		(id,tenant_id,entry_count,created_by,membership_id,reason_code)
		VALUES($1,$2,1,$3,$4,'OPERATING_REQUIREMENT') RETURNING id,tenant_id)
		INSERT INTO platform.health_finance_policy_schedule_entry
		(tenant_id,schedule_id,ordinal,content_id,effective_from)
		SELECT tenant_id,id,0,$5,'2026-01-01' FROM proposal`,
		uuid.New(), s.other, s.actor, s.otherMember, s.content),
		dbtest.SQLStateForeignKeyViolation, "cross-tenant content FK")
	dbtest.ExpectSQLState(t, s.exec(`INSERT INTO platform.health_finance_policy_content
		(tenant_id,field_key,scope_type,payer_id,value_integer,created_by,membership_id)
		VALUES($1,'billing.batch_min_invoices','payer',$2,2,$3,$4)`,
		s.tenant, s.h.CreateTenantOrganization(s.other, "foreign payer", "PAYER"), s.actor, s.member),
		dbtest.SQLStateForeignKeyViolation, "cross-tenant payer FK")
}

func TestHealthFinancePolicySchemaSealedSchedulesAndImmutableRows(t *testing.T) {
	s := seedPolicySchema(t)
	publication := uuid.New()
	if err := s.exec(`INSERT INTO platform.health_finance_policy_publication
		(id,tenant_id,schedule_id,published_by,membership_id,reason_code)
		VALUES($1,$2,$3,$4,$5,'OPERATING_REQUIREMENT')`, publication, s.tenant, s.schedule, s.actor, s.member); err != nil {
		t.Fatalf("seed publication: %v", err)
	}
	if err := s.exec(`INSERT INTO platform.health_finance_policy_head(tenant_id,schedule_id)
		VALUES($1,$2)`, s.tenant, s.schedule); err != nil {
		t.Fatalf("seed head: %v", err)
	}
	if err := s.exec(`INSERT INTO platform.health_finance_policy_command_receipt
		(tenant_id,actor_id,membership_id,operation_code,key_hash,request_hash,result_body)
		VALUES($1,$2,$3,'schedule.publish',sha256('key'::bytea),sha256('request'::bytea),'{}'::bytea)`,
		s.tenant, s.actor, s.member); err != nil {
		t.Fatalf("seed receipt: %v", err)
	}
	for _, table := range []string{"content", "schedule", "schedule_entry", "publication", "command_receipt"} {
		t.Run(table, func(t *testing.T) {
			name := "platform.health_finance_policy_" + table
			for _, verb := range []string{"UPDATE " + name + " SET tenant_id=tenant_id", "DELETE FROM " + name} {
				dbtest.ExpectSQLState(t, s.h.AdminExecErr(verb+` WHERE tenant_id=$1`, s.tenant),
					dbtest.SQLStateIntegrityConstraint, verb)
			}
		})
	}
	entry := `INSERT INTO platform.health_finance_policy_schedule_entry
		(tenant_id,schedule_id,ordinal,content_id,effective_from) VALUES($1,$2,$3,$4,'2026-07-01')`
	dbtest.ExpectSQLState(t, s.exec(entry, s.tenant, s.schedule, 0, s.content),
		dbtest.SQLStateUniqueViolation, "replace sealed entry")
	dbtest.ExpectSQLState(t, s.exec(entry, s.tenant, s.schedule, 1, s.content),
		dbtest.SQLStateCheckViolation, "late entry past count")
	dbtest.ExpectSQLState(t, s.exec(entry, s.tenant, s.empty, 0, s.content),
		dbtest.SQLStateCheckViolation, "late entry into empty schedule")
	dbtest.ExpectSQLState(t, s.exec(entry, s.tenant, s.schedule, -1, s.content),
		dbtest.SQLStateCheckViolation, "negative entry ordinal")
	dbtest.ExpectSQLState(t, s.exec(`INSERT INTO platform.health_finance_policy_schedule
		(tenant_id,entry_count,created_by,membership_id,reason_code)
		VALUES($1,1,$2,$3,'OPERATING_REQUIREMENT')`, s.tenant, s.actor, s.member),
		dbtest.SQLStateCheckViolation, "missing entry at deferred commit")
	dbtest.ExpectSQLState(t, s.exec(`UPDATE platform.health_finance_policy_head SET schedule_id=$2
		WHERE tenant_id=$1`, s.tenant, s.empty),
		dbtest.SQLStateForeignKeyViolation, "head needs an approved publication")
	dbtest.ExpectSQLState(t, s.exec(`INSERT INTO platform.health_finance_policy_head(tenant_id,schedule_id)
		VALUES($1,$2)`, s.other, s.schedule),
		dbtest.SQLStateForeignKeyViolation, "head needs a same-tenant publication")
}

func TestHealthFinancePolicySchemaTypedValuesAndActorCorrelation(t *testing.T) {
	s := seedPolicySchema(t)
	const content = `INSERT INTO platform.health_finance_policy_content
		(tenant_id,field_key,scope_type,value_integer,value_boolean,value_money,currency_code,created_by,membership_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`
	cases := []struct {
		name, key, scope                  string
		integer, boolean, money, currency any
	}{
		{"unknown key", "unknown", "tenant", 2, nil, nil, nil},
		{"wrong value type", "billing.invoice_requires_image", "tenant", 1, nil, nil, nil},
		{"two value types", "billing.batch_min_invoices", "tenant", 2, true, nil, nil},
		{"integer lower bound", "billing.batch_min_invoices", "tenant", 0, nil, nil, nil},
		{"integer upper bound", "health.inpatient.future_days", "tenant", 3651, nil, nil, nil},
		{"money lower bound", "billing.allocation_tolerance", "tenant", nil, nil, "-0.000001", "TRY"},
		{"money upper bound", "billing.settlement_checker_threshold", "tenant", nil, nil, "100000000001", "TRY"},
		{"money missing currency", "billing.allocation_tolerance", "tenant", nil, nil, "1.000000", nil},
		{"nonmoney currency", "billing.invoice_requires_image", "tenant", nil, true, nil, "TRY"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dbtest.ExpectSQLState(t, s.exec(content, s.tenant, tc.key, tc.scope, tc.integer,
				tc.boolean, tc.money, tc.currency, s.actor, s.member),
				dbtest.SQLStateCheckViolation, tc.name)
		})
	}
	payer := s.h.CreateTenantOrganization(s.tenant, "policy payer", "PAYER")
	dbtest.ExpectSQLState(t, s.exec(`INSERT INTO platform.health_finance_policy_content
		(tenant_id,field_key,scope_type,payer_id,value_money,currency_code,created_by,membership_id)
		VALUES($1,'billing.settlement_checker_threshold','payer',$2,1,'TRY',$3,$4)`,
		s.tenant, payer, s.actor, s.member),
		dbtest.SQLStateCheckViolation, "unsupported payer scope")
	otherActor := s.h.CreateActor("policy-schema-impostor", "Synthetic")
	dbtest.ExpectSQLState(t, s.exec(content, s.tenant, "billing.batch_min_invoices", "tenant", 3,
		nil, nil, nil, otherActor, s.member), dbtest.SQLStateInsufficientPrivilege, "GUC actor mismatch")
	dbtest.ExpectSQLState(t, s.exec(content, s.tenant, "billing.batch_min_invoices", "tenant", 3,
		nil, nil, nil, s.actor, s.otherMember), dbtest.SQLStateForeignKeyViolation, "foreign membership")
	dbtest.ExpectSQLState(t, s.exec(`INSERT INTO platform.health_finance_policy_schedule
		(tenant_id,entry_count,created_by,membership_id,reason_code)
		VALUES($1,0,$2,$3,'OPERATING_REQUIREMENT')`, s.tenant, otherActor, s.member),
		dbtest.SQLStateInsufficientPrivilege, "schedule actor mismatch")
	dbtest.ExpectSQLState(t, s.exec(`INSERT INTO platform.health_finance_policy_publication
		(tenant_id,schedule_id,published_by,membership_id,reason_code)
		VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT')`,
		s.tenant, s.schedule, otherActor, s.member),
		dbtest.SQLStateInsufficientPrivilege, "publication actor mismatch")
	dbtest.ExpectSQLState(t, s.exec(`INSERT INTO platform.health_finance_policy_command_receipt
		(tenant_id,actor_id,membership_id,operation_code,key_hash,request_hash,result_body)
		VALUES($1,$2,$3,'content.create',sha256('key'::bytea),sha256('request'::bytea),'{}'::bytea)`,
		s.tenant, otherActor, s.member),
		dbtest.SQLStateInsufficientPrivilege, "receipt actor mismatch")
	if err := s.exec(content, s.tenant, "billing.allocation_tolerance", "tenant", nil,
		nil, "0.123456", "TRY", s.actor, s.member); err != nil {
		t.Fatalf("valid exact money content: %v", err)
	}
	var stored string
	ctx, cancel := s.h.Ctx()
	defer cancel()
	if err := s.h.Admin.QueryRow(ctx, `SELECT value_money::text FROM platform.health_finance_policy_content
		WHERE tenant_id=$1 AND field_key='billing.allocation_tolerance'`, s.tenant).Scan(&stored); err != nil || stored != "0.123456" {
		t.Fatalf("exact stored money = %q, err %v", stored, err)
	}
}
