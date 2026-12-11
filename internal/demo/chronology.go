package demo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/db"
)

// ensureWorkItemDates dates the demo world's work items by the records they are about.
//
// Every command above runs on the seed's clock, so a batch says it was sent five weeks ago and a
// report says it was approved the afternoon it was filed. The work items those commands raise
// are written by one shared statement whose clock is the database's own (`now()` in
// CreateWorkItem), so without this step every one of them would say it was raised, taken and
// closed at the moment the seed ran - and an icmal decided in November would show a review item
// due next week.
//
// The item is dated by its record, and only by it: raised when the batch was sent, the report
// submitted or the reconciliation run made; taken when the reviewer first answered the batch or
// reviewed the report; closed when the batch was decided or the report reviewed. The due date is
// the raise moment plus the SLA the item already carries. Nothing else of the item changes, and a
// work item is not an audit or ledger row: the status history (workflow.status_event) is
// append-only and is left exactly as it was written.
//
// A second run finds every item already dated and changes nothing.
func (s *seeder) ensureWorkItemDates(ctx context.Context, sc *scenario) error {
	var changed int64
	err := db.WithTenantTx(ctx, s.pool, db.TenantContext{TenantID: sc.tenant},
		func(ctx context.Context, tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `
				WITH story AS (
				    SELECT i.id, i.sla_minutes_snapshot,
				           CASE i.aggregate_type
				               WHEN 'BATCH' THEN b.submitted_at
				               WHEN 'MEDICAL_REPORT' THEN r.submitted_at
				               WHEN 'RECONCILIATION_RUN' THEN rr.ran_at
				           END AS raised_at,
				           CASE i.aggregate_type
				               WHEN 'BATCH' THEN (SELECT min(bi.decided_at) FROM billing.batch_invoice bi
				                                   WHERE bi.tenant_id = b.tenant_id AND bi.batch_id = b.id)
				               WHEN 'MEDICAL_REPORT' THEN r.reviewed_at
				           END AS taken_at,
				           CASE i.aggregate_type
				               WHEN 'BATCH' THEN b.decided_at
				               WHEN 'MEDICAL_REPORT' THEN r.reviewed_at
				           END AS closed_at,
				           i.assigned_at IS NOT NULL AS assigned, i.completed_at IS NOT NULL AS completed
				      FROM workflow.work_item i
				      LEFT JOIN billing.batch b
				             ON i.aggregate_type = 'BATCH' AND b.tenant_id = i.tenant_id AND b.id = i.aggregate_id
				      LEFT JOIN health.medical_report r
				             ON i.aggregate_type = 'MEDICAL_REPORT' AND r.tenant_id = i.tenant_id
				            AND r.id = i.aggregate_id
				      LEFT JOIN billing.reconciliation_run rr
				             ON i.aggregate_type = 'RECONCILIATION_RUN' AND rr.tenant_id = i.tenant_id
				            AND rr.id = i.aggregate_id
				     WHERE i.tenant_id = $1
				), dated AS (
				    SELECT id, raised_at,
				           CASE WHEN sla_minutes_snapshot IS NULL THEN NULL
				                ELSE raised_at + make_interval(mins => sla_minutes_snapshot) END AS due_at,
				           CASE WHEN assigned THEN greatest(raised_at, COALESCE(taken_at, raised_at)) END
				               AS assigned_at,
				           CASE WHEN completed THEN greatest(raised_at, COALESCE(closed_at, raised_at)) END
				               AS completed_at
				      FROM story
				     WHERE raised_at IS NOT NULL
				)
				UPDATE workflow.work_item i
				   SET created_at = d.raised_at, due_at = d.due_at,
				       assigned_at = d.assigned_at, completed_at = d.completed_at
				  FROM dated d
				 WHERE i.tenant_id = $1 AND i.id = d.id
				   AND (i.created_at, i.due_at, i.assigned_at, i.completed_at)
				       IS DISTINCT FROM (d.raised_at, d.due_at, d.assigned_at, d.completed_at)`,
				sc.tenant)
			if err != nil {
				return err
			}
			changed = tag.RowsAffected()
			return nil
		})
	if err != nil {
		return fmt.Errorf("date the work items by their records: %w", err)
	}
	step("work", "item dates", fmt.Sprintf("%d dated by their records", changed))
	return nil
}
