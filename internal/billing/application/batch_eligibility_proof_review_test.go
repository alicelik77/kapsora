package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/platform/db"
)

func TestBatchEligibilityProofRejectsCrossScheduleLinksAsAppRoleReview(t *testing.T) {
	f := newFixture(t)
	batch := f.draftBatch(t)
	claim := f.approvedClaim(t, "ELIGIBILITY-PROOF-FK-CLAIM", "10")
	invoice := f.submittedInvoice(t, "ELIGIBILITY-PROOF-FK-INVOICE", map[uuid.UUID]string{claim: "10"})
	var membership uuid.UUID
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT id FROM iam.tenant_membership WHERE tenant_id=$1 AND actor_id=$2`, f.tenant, f.actor).Scan(&membership); err != nil {
		t.Fatal(err)
	}
	type family struct{ schedule, rule, exception, publication uuid.UUID }
	var a, b family
	activation := uuid.New()
	err := db.WithTenantTx(context.Background(), f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(ctx context.Context, tx pgx.Tx) error {
		insert := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
		makeFamily := func() (family, error) {
			v := family{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
			if err := insert(`INSERT INTO platform.health_finance_policy_batch_eligibility_schedule(id,tenant_id,author_id,membership_id,reason_code,rule_count) VALUES($1,$2,$3,$4,'OPERATING_REQUIREMENT',1)`, v.schedule, f.tenant, f.actor, membership); err != nil {
				return v, err
			}
			if err := insert(`INSERT INTO platform.health_finance_policy_batch_eligibility_rule(id,tenant_id,schedule_id,ordinal,effective_from,grouping,exception_count) VALUES($1,$2,$3,0,'0001-01-01','NONE',1)`, v.rule, f.tenant, v.schedule); err != nil {
				return v, err
			}
			if err := insert(`INSERT INTO platform.health_finance_policy_batch_eligibility_exception(id,tenant_id,rule_id,ordinal,source_from,source_to,target_from,target_to) VALUES($1,$2,$3,0,'2026-02-01','2026-02-28','2026-03-01','2026-03-31')`, v.exception, f.tenant, v.rule); err != nil {
				return v, err
			}
			if err := insert(`UPDATE platform.health_finance_policy_batch_eligibility_schedule SET sealed=true WHERE tenant_id=$1 AND id=$2`, f.tenant, v.schedule); err != nil {
				return v, err
			}
			if err := insert(`INSERT INTO platform.health_finance_policy_batch_eligibility_publication(id,tenant_id,schedule_id,published_by,membership_id,reason_code) VALUES($1,$2,$3,$4,$5,'OPERATING_REQUIREMENT')`, v.publication, f.tenant, v.schedule, f.actor, membership); err != nil {
				return v, err
			}
			return v, nil
		}
		var err error
		a, err = makeFamily()
		if err != nil {
			return err
		}
		b, err = makeFamily()
		if err != nil {
			return err
		}
		return insert(`INSERT INTO platform.health_finance_policy_batch_eligibility_activation(id,tenant_id,checked_publication_id,actor_id,membership_id,acknowledgement_code,review_fingerprint,reason_code) VALUES($1,$2,$3,$4,$5,'enforce_batch_period_and_configured_grouping_v1',$6,'OPERATING_REQUIREMENT')`, activation, f.tenant, a.publication, f.actor, membership, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	})
	if err != nil {
		t.Fatal(err)
	}
	insertDecision := func(tx pgx.Tx, pub, schedule, rule uuid.UUID, memberCount int) (uuid.UUID, error) {
		id := uuid.New()
		_, err := tx.Exec(context.Background(), `INSERT INTO platform.health_finance_policy_batch_eligibility_decision(id,tenant_id,batch_id,consumer,batch_row_version,activation_id,publication_id,schedule_id,rule_id,period_from,period_to,origin,grouping,member_count,source_count,proof_hash) VALUES($1,$2,$3,'membership.put',$4,$5,$6,$7,$8,'2026-03-01','2026-03-31','TENANT','NONE',$9,0,$10)`, id, f.tenant, batch.Batch.ID, batch.Batch.RowVersion, activation, pub, schedule, rule, memberCount, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
		return id, err
	}
	for _, test := range []struct {
		name                string
		pub, schedule, rule uuid.UUID
	}{
		{"publication_schedule", a.publication, b.schedule, b.rule},
		{"rule_schedule", a.publication, a.schedule, b.rule},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := db.WithTenantTx(context.Background(), f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(_ context.Context, tx pgx.Tx) error {
				_, err := insertDecision(tx, test.pub, test.schedule, test.rule, 0)
				return err
			})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
				t.Fatalf("expected composite foreign key rejection, got %v", err)
			}
		})
	}
	t.Run("exception_rule", func(t *testing.T) {
		err := db.WithTenantTx(context.Background(), f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(_ context.Context, tx pgx.Tx) error {
			decision, err := insertDecision(tx, a.publication, a.schedule, a.rule, 1)
			if err != nil {
				return err
			}
			_, err = tx.Exec(context.Background(), `INSERT INTO platform.health_finance_policy_batch_eligibility_member(tenant_id,decision_id,invoice_id,invoice_row_version,invoice_date,exception_id) VALUES($1,$2,$3,$4,'2026-03-17',$5)`, f.tenant, decision, invoice.Invoice.ID, invoice.Invoice.RowVersion, b.exception)
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("expected exception rule rejection, got %v", err)
		}
	})
	t.Run("restricted_source_select", func(t *testing.T) {
		err := db.WithTenantTx(context.Background(), f.h.App, db.TenantContext{TenantID: f.tenant, ActorID: f.actor}, func(ctx context.Context, tx pgx.Tx) error {
			var count int
			return tx.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_batch_eligibility_source WHERE tenant_id=$1`, f.tenant).Scan(&count)
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("expected permission rejection, got %v", err)
		}
	})
}

func TestBatchCandidateCursorRejectsAnotherBatchAndPageSizeReview(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 3; i++ {
		claim := f.approvedClaim(t, "ELIGIBILITY-CURSOR-SCOPE-CLAIM-"+string(rune('A'+i)), "10")
		f.submittedInvoice(t, "ELIGIBILITY-CURSOR-SCOPE-INVOICE-"+string(rune('A'+i)), map[uuid.UUID]string{claim: "10"})
	}
	firstBatch, secondBatch := f.draftBatch(t), f.draftBatch(t)
	page, err := f.invoices.ListBatchInvoiceCandidates(context.Background(), f.providerBatchRC(), firstBatch.Batch.ID, "", 1)
	if err != nil || page.NextCursor == "" {
		t.Fatalf("first page %+v %v", page, err)
	}
	if _, err = f.invoices.ListBatchInvoiceCandidates(context.Background(), f.providerBatchRC(), secondBatch.Batch.ID, page.NextCursor, 1); !errors.Is(err, application.ErrBatchCandidateCursorStale) {
		t.Fatalf("cross-batch cursor: %v", err)
	}
	if _, err = f.invoices.ListBatchInvoiceCandidates(context.Background(), f.providerBatchRC(), firstBatch.Batch.ID, page.NextCursor, 2); !errors.Is(err, application.ErrBatchCandidateCursorStale) {
		t.Fatalf("page-size cursor: %v", err)
	}
}
