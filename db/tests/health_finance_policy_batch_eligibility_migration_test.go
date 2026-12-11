package dbtests

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestBatchEligibilityScheduleSealAndRestrictedSource(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("BATCH_ELIGIBILITY_SEAL")
	other := h.CreateTenant("BATCH_ELIGIBILITY_OTHER")
	actor := h.CreateActor("batch-eligibility-seal", "Synthetic")
	member := h.CreateMembership(tenant, actor)
	ctx := context.Background()
	create := func(id uuid.UUID, seal bool) error {
		tx, e := h.Admin.Begin(ctx)
		if e != nil {
			return e
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, e = tx.Exec(ctx, `SELECT set_config('app.actor_id',$1,true)`, actor.String()); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_schedule
		 (id,tenant_id,author_id,membership_id,reason_code,rule_count) VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT',0)`, id, tenant, actor, member); e != nil {
			return e
		}
		if seal {
			if _, e = tx.Exec(ctx, `UPDATE platform.health_finance_policy_batch_eligibility_schedule SET sealed=true WHERE tenant_id=$1 AND id=$2`, tenant, id); e != nil {
				return e
			}
		}
		return tx.Commit(ctx)
	}
	if e := create(uuid.New(), false); dbtest.SQLState(e) != "23514" {
		t.Fatalf("unsealed commit: %v", e)
	}
	id := uuid.New()
	if e := create(id, true); e != nil {
		t.Fatalf("sealed commit: %v", e)
	}
	childSchedule, childRule := uuid.New(), uuid.New()
	tx, e := h.Admin.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `SELECT set_config('app.actor_id',$1,true)`, actor.String()); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_schedule
	 (id,tenant_id,author_id,membership_id,reason_code,rule_count) VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT',1)`, childSchedule, tenant, actor, member); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_rule
	 (id,tenant_id,schedule_id,ordinal,effective_from,grouping,exception_count)
	 VALUES($1,$2,$3,0,'2026-01-01','NONE',0)`, childRule, tenant, childSchedule); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `UPDATE platform.health_finance_policy_batch_eligibility_schedule SET sealed=true WHERE id=$1`, childSchedule); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	if e := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_rule
		 (tenant_id,schedule_id,ordinal,effective_from,grouping,exception_count)
		 VALUES($1,$2,0,'2026-01-01','NONE',0)`, tenant, id)
		return e
	}); dbtest.SQLState(e) != "23514" {
		t.Fatalf("post-commit child insert: %v", e)
	}
	for _, sql := range []string{
		`UPDATE platform.health_finance_policy_batch_eligibility_rule SET grouping='HEALTH_CASE_TYPE' WHERE tenant_id=$1 AND id=$2`,
		`DELETE FROM platform.health_finance_policy_batch_eligibility_rule WHERE tenant_id=$1 AND id=$2`,
	} {
		if e := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, sql, tenant, childRule); return e }); dbtest.SQLState(e) != "23514" && dbtest.SQLState(e) != "23000" {
			t.Fatalf("post-commit child change: %v", e)
		}
	}
	for _, sql := range []string{
		`UPDATE platform.health_finance_policy_batch_eligibility_schedule SET sealed=false WHERE tenant_id=$1 AND id=$2`,
		`DELETE FROM platform.health_finance_policy_batch_eligibility_schedule WHERE tenant_id=$1 AND id=$2`,
	} {
		if e := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, sql, tenant, id); return e }); dbtest.SQLState(e) != "23514" {
			t.Fatalf("sealed parent mutation: %v", e)
		}
	}
	var seen int
	if e := h.AppTx(other, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_batch_eligibility_schedule WHERE id=$1`, id).Scan(&seen)
	}); e != nil || seen != 0 {
		t.Fatalf("cross-tenant schedule visible: %d %v", seen, e)
	}
	if e := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_batch_eligibility_source`).Scan(&seen)
	}); dbtest.SQLState(e) != "42501" {
		t.Fatalf("restricted source SELECT granted to app: %v", e)
	}
}

func TestBatchEligibilityProofSealsUnderAppRole(t *testing.T) {
	h := dbtest.New(t)
	s := seedBilling(t, h).seedBatch(t, h)
	member := h.CreateMembership(s.tenant, s.actor)
	ctx := context.Background()
	schedule, pub, activation, decision := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tx, e := h.Admin.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, e = tx.Exec(ctx, `SELECT set_config('app.actor_id',$1,true)`, s.actor.String()); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_schedule
	 (id,tenant_id,author_id,membership_id,reason_code,rule_count)
	 VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT',0)`, schedule, s.tenant, s.actor, member); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `UPDATE platform.health_finance_policy_batch_eligibility_schedule SET sealed=true WHERE id=$1`, schedule); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_publication
	 (id,tenant_id,schedule_id,published_by,membership_id,reason_code)
	 VALUES($1,$2,$3,$4,$5,'OPERATING_REQUIREMENT')`, pub, s.tenant, schedule, s.actor, member); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_head(tenant_id,publication_id) VALUES($1,$2)`, s.tenant, pub); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_activation
	 (id,tenant_id,checked_publication_id,actor_id,membership_id,acknowledgement_code,review_fingerprint,reason_code)
	 VALUES($1,$2,$3,$4,$5,'enforce_batch_period_and_configured_grouping_v1',repeat('a',64),'OPERATING_REQUIREMENT')`, activation, s.tenant, pub, s.actor, member); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	resolver := policypg.NewPublicationRepository(nil, nil)
	first := time.Date(1, time.January, 1, 23, 0, 0, 0, time.FixedZone("west", -5*3600))
	e = h.AppTx(s.tenant, func(ctx context.Context, tx pgx.Tx) error {
		decision, e := resolver.ResolveBatchEligibility(ctx, policyapp.BatchEligibilityRequest{Tx: tx, TenantID: s.tenant, BatchID: s.batch, PeriodFrom: first, PeriodTo: first, DomainCode: "HEALTH"})
		if e != nil {
			t.Fatalf("first resolver: %v", e)
		}
		if !decision.Active || decision.BusinessDate != "0001-01-01" || decision.Origin != "STRICT_DEFAULT" {
			t.Fatalf("year one civil date: %+v", decision)
		}
		_, e = resolver.ResolveBatchEligibility(ctx, policyapp.BatchEligibilityRequest{Tx: tx, TenantID: s.tenant, BatchID: s.batch, PayerID: uuid.New(), PeriodFrom: first, PeriodTo: first, DomainCode: "HEALTH"})
		if !errors.Is(e, policyapp.ErrBatchEligibilityConfiguration) {
			t.Fatalf("invalid payer: %v", e)
		}
		return nil
	})
	if e != nil {
		t.Fatalf("runtime resolver: %v", e)
	}
	e = h.AppTx(s.tenant, func(ctx context.Context, tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_decision
		 (id,tenant_id,batch_id,consumer,batch_row_version,activation_id,publication_id,schedule_id,period_from,period_to,origin,grouping,member_count,source_count,proof_hash)
		 VALUES($1,$2,$3,'membership.put',1,$4,$5,$6,'2026-03-01','2026-03-31','STRICT_DEFAULT','NONE',0,0,repeat('b',64))`, decision, s.tenant, s.batch, activation, pub, schedule); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `UPDATE platform.health_finance_policy_batch_eligibility_decision SET sealed=true WHERE tenant_id=$1 AND id=$2`, s.tenant, decision)
		return e
	})
	if e != nil {
		t.Fatalf("app-role sealed proof commit with source SELECT revoked: %v", e)
	}
	e = h.AppTx(s.tenant, func(ctx context.Context, tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `INSERT INTO platform.health_finance_policy_batch_eligibility_member
		 (tenant_id,decision_id,invoice_id,invoice_row_version,invoice_date) VALUES($1,$2,$3,1,'2026-03-17')`, s.tenant, decision, s.firstID)
		return e
	})
	if dbtest.SQLState(e) != "23514" {
		t.Fatalf("post-commit proof append: %v", e)
	}
}
