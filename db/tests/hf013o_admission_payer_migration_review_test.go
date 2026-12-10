package dbtests

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

// SQLSTATE is stable across PostgreSQL server locales; error text is not.
func isPayerProofPermissionDenied(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42501"
}

func TestAdmissionPayerReviewMigration69To70PreservesStateAndRestrictsProof(t *testing.T) {
	h := dbtest.NewAtVersion(t, 69)
	ctx := context.Background()
	tenant := h.CreateTenant("HF_013O_UPGRADE")
	actor := h.CreateActor("hf013o-upgrade-"+uuid.NewString(), "Migration reviewer")
	member := h.CreateMembership(tenant, actor)
	content, schedule, activation := uuid.New(), uuid.New(), uuid.New()
	tx, err := h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT set_config('app.actor_id',$1,true)`, actor.String()); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_content
		(id,tenant_id,field_key,scope_type,value_integer,created_by,membership_id)
		VALUES($1,$2,'health.inpatient.backdate_days','tenant',3,$3,$4)`, content, tenant, actor, member); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_schedule
		(id,tenant_id,entry_count,created_by,membership_id,reason_code)
		VALUES($1,$2,1,$3,$4,'OPERATING_REQUIREMENT')`, schedule, tenant, actor, member); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_schedule_entry
		(tenant_id,schedule_id,ordinal,content_id,effective_from)
		VALUES($1,$2,0,$3,'0001-01-01')`, tenant, schedule, content); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_publication
		(tenant_id,schedule_id,published_by,membership_id,reason_code)
		VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT')`, tenant, schedule, actor, member); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_head(tenant_id,schedule_id) VALUES($1,$2)`, tenant, schedule); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_admission_activation
		(id,tenant_id,checked_schedule_id,tenant_zone,date_basis,date_transition_ack,
		 actor_id,membership_id,reason_code,validator_version,
		 backdate_source_status,backdate_normalized_value,
		 future_source_status,future_normalized_value,coverage_date_partitions,review_fingerprint)
		VALUES($1,$2,$3,'UTC','tenant_calendar_day','utc_to_tenant_calendar_day_v1',
		 $4,$5,'OPERATING_REQUIREMENT','admission-parity-v1','absent',3,
		 'absent',30,1,repeat('a',64))`, activation, tenant, schedule, actor, member); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_command_receipt
		(tenant_id,actor_id,membership_id,operation_code,key_hash,request_hash,result_body)
		VALUES($1,$2,$3,'finance_field.activate',sha256('old-key'::bytea),sha256('old-request'::bytea),'{"ActivationID":"00000000-0000-0000-0000-000000000000"}'::bytea)`, tenant, actor, member); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	const snapshot = `SELECT jsonb_build_object(
		'content',(SELECT to_jsonb(c) FROM platform.health_finance_policy_content c WHERE c.id=$1),
		'head',(SELECT to_jsonb(h) FROM platform.health_finance_policy_head h WHERE h.tenant_id=$2),
		'activation',(SELECT to_jsonb(a) FROM platform.health_finance_policy_admission_activation a WHERE a.id=$3),
		'receipt',(SELECT to_jsonb(r) FROM platform.health_finance_policy_command_receipt r
		 WHERE r.tenant_id=$2 AND r.operation_code='finance_field.activate'))::text`
	var before, after string
	if err = h.Admin.QueryRow(ctx, snapshot, content, tenant, activation).Scan(&before); err != nil {
		t.Fatal(err)
	}
	status, err := dbmigrate.UpTo(h.AdminURL, 70)
	if err != nil || status.Dirty || status.Version != 70 {
		t.Fatalf("upgrade: %+v %v", status, err)
	}
	if err = h.Admin.QueryRow(ctx, snapshot, content, tenant, activation).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("migration changed existing content, head, base activation, or receipt")
	}
	var payerActivations int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_admission_payer_activation`).Scan(&payerActivations); err != nil || payerActivations != 0 {
		t.Fatalf("migration activated payer capability: %d %v", payerActivations, err)
	}
	var secured int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM pg_class WHERE oid=ANY(ARRAY[
		'platform.health_finance_policy_admission_payer_activation'::regclass,
		'health.stay_admission_payer_context_proof'::regclass]) AND relrowsecurity AND relforcerowsecurity`).Scan(&secured); err != nil || secured != 2 {
		t.Fatalf("new tables without forced RLS: %d %v", secured, err)
	}
	var canReadProof, canInsertProof bool
	if err = h.Admin.QueryRow(ctx, `SELECT
		has_table_privilege('kapsora_app','health.stay_admission_payer_context_proof','SELECT'),
		has_table_privilege('kapsora_app','health.stay_admission_payer_context_proof','INSERT')`).Scan(&canReadProof, &canInsertProof); err != nil || canReadProof || !canInsertProof {
		t.Fatalf("proof grants read=%t insert=%t err=%v", canReadProof, canInsertProof, err)
	}
	var decisionRead, memberRead, witnessRead, exceptionUpdate, exceptionDelete bool
	if err = h.Admin.QueryRow(ctx, `SELECT
		has_table_privilege('kapsora_app','platform.health_finance_policy_monthly_count_decision','SELECT'),
		has_table_privilege('kapsora_app','platform.health_finance_policy_monthly_count_member','SELECT'),
		has_table_privilege('kapsora_app','platform.health_finance_policy_monthly_count_witness','SELECT'),
		has_table_privilege('kapsora_app','platform.health_finance_policy_monthly_count_exception','UPDATE'),
		has_table_privilege('kapsora_app','platform.health_finance_policy_monthly_count_exception','DELETE')`).
		Scan(&decisionRead, &memberRead, &witnessRead, &exceptionUpdate, &exceptionDelete); err != nil ||
		decisionRead || memberRead || witnessRead || exceptionUpdate || exceptionDelete {
		t.Fatalf("migration restored monthly-count grants: decision=%t member=%t witness=%t exception-update=%t exception-delete=%t err=%v",
			decisionRead, memberRead, witnessRead, exceptionUpdate, exceptionDelete, err)
	}
	if err = h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		var count int
		return tx.QueryRow(ctx, `SELECT count(*) FROM health.stay_admission_payer_context_proof`).Scan(&count)
	}); !isPayerProofPermissionDenied(err) {
		t.Fatalf("app role read private lineage proof: %v", err)
	}
	_, err = h.Admin.Exec(ctx, `UPDATE platform.health_finance_policy_admission_activation SET reason_code='CORRECT_CONFIGURATION' WHERE id=$1`, activation)
	if err == nil {
		t.Fatal("base activation lost append-only protection")
	}
	payer := h.CreateTenantOrganization(tenant, "Review payer", "PAYER")
	payerContent, payerSchedule := uuid.New(), uuid.New()
	appWrite := func(fn func(context.Context, pgx.Tx) error) error {
		return db.WithTenantTx(ctx, h.App, db.TenantContext{TenantID: tenant, ActorID: actor}, fn)
	}
	if err = appWrite(func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_content
			(id,tenant_id,field_key,scope_type,payer_id,value_integer,created_by,membership_id)
			VALUES($1,$2,'health.inpatient.backdate_days','payer',$3,0,$4,$5)`, payerContent, tenant, payer, actor, member); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_schedule
			(id,tenant_id,expected_head_id,entry_count,created_by,membership_id,reason_code)
			VALUES($1,$2,$3,1,$4,$5,'OPERATING_REQUIREMENT')`, payerSchedule, tenant, schedule, actor, member); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_schedule_entry
			(tenant_id,schedule_id,ordinal,content_id,effective_from)
			VALUES($1,$2,0,$3,'2026-01-01')`, tenant, payerSchedule, payerContent)
		return err
	}); err != nil {
		t.Fatalf("app role could not draft payer admission schedule: %v", err)
	}
	if err = appWrite(func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_publication
			(tenant_id,schedule_id,previous_schedule_id,published_by,membership_id,reason_code)
			VALUES($1,$2,$3,$4,$5,'OPERATING_REQUIREMENT')`, tenant, payerSchedule, schedule, actor, member)
		return err
	}); err == nil {
		t.Fatal("direct app-role SQL published payer admission before capability")
	}
	capability := uuid.New()
	capTx, err := h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = capTx.Rollback(ctx) }()
	if _, err = capTx.Exec(ctx, `SELECT set_config('app.actor_id',$1,true)`, actor.String()); err != nil {
		t.Fatal(err)
	}
	if _, err = capTx.Exec(ctx, `INSERT INTO platform.health_finance_policy_admission_payer_activation
		(id,tenant_id,base_activation_id,checked_schedule_id,tenant_zone,context_version,
		 actor_id,membership_id,reason_code,validator_version,coverage_date_partitions,
		 coverage_payer_contexts,review_fingerprint)
		VALUES($1,$2,$3,$4,'UTC','admission-payer-context-v1',$5,$6,
		 'OPERATING_REQUIREMENT','admission-payer-activation-v1',1,1,repeat('b',64))`,
		capability, tenant, activation, schedule, actor, member); err != nil {
		t.Fatal(err)
	}
	if err = capTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = appWrite(func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_publication
			(tenant_id,schedule_id,previous_schedule_id,published_by,membership_id,reason_code)
			VALUES($1,$2,$3,$4,$5,'OPERATING_REQUIREMENT')`, tenant, payerSchedule, schedule, actor, member); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE platform.health_finance_policy_head SET schedule_id=$1 WHERE tenant_id=$2`, payerSchedule, tenant)
		return err
	}); err != nil {
		t.Fatalf("app role could not publish payer admission after capability: %v", err)
	}
	other := h.CreateTenant("HF_013O_UPGRADE_OTHER")
	var canExecuteScopeOracle bool
	if err = h.Admin.QueryRow(ctx, `SELECT has_function_privilege('kapsora_app',
		'platform.health_finance_schedule_has_payer_admission(uuid,uuid)','EXECUTE')`).Scan(&canExecuteScopeOracle); err != nil || canExecuteScopeOracle {
		t.Fatalf("application role can invoke security-definer schedule predicate: %t %v", canExecuteScopeOracle, err)
	}
	if err = h.AppTx(other, func(ctx context.Context, tx pgx.Tx) error {
		var hasPayer bool
		return tx.QueryRow(ctx, `SELECT platform.health_finance_schedule_has_payer_admission($1,$2)`, tenant, payerSchedule).Scan(&hasPayer)
	}); !isPayerProofPermissionDenied(err) {
		t.Fatalf("cross-tenant function oracle callable: %v", err)
	}
	for _, tc := range []struct {
		tenant uuid.UUID
		want   int
	}{{tenant, 1}, {other, 0}} {
		var count int
		err = h.AppTx(tc.tenant, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_admission_payer_activation`).Scan(&count)
		})
		if err != nil || count != tc.want {
			t.Fatalf("tenant %s saw %d capabilities, want %d: %v", tc.tenant, count, tc.want, err)
		}
	}
	if _, err = h.Admin.Exec(ctx, `UPDATE platform.health_finance_policy_admission_payer_activation
		SET reason_code='CORRECT_CONFIGURATION' WHERE id=$1`, capability); err == nil {
		t.Fatal("payer capability allowed UPDATE")
	}
	if _, err = h.Admin.Exec(ctx, `DELETE FROM platform.health_finance_policy_admission_payer_activation WHERE id=$1`, capability); err == nil {
		t.Fatal("payer capability allowed DELETE")
	}
}
