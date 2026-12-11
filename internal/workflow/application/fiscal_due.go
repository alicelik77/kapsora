package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FiscalDuePort is the narrow transactional boundary used only by the synthetic
// fiscal rehearsal. It never derives a due date from the queue's mutable SLA.
type FiscalDuePort interface {
	EnsureFiscalQueueTx(context.Context, pgx.Tx, uuid.UUID) (uuid.UUID, error)
	RaiseFiscalDueTx(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, time.Time) (uuid.UUID, error)
	CloseFiscalDueTx(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string, time.Time) error
}

type FiscalDueRepository struct{}

const fiscalQueueCode = "FISCAL_MOCK_RESPONSE_V1"
const fiscalAggregateType = "FISCAL_MOCK_RESPONSE"

func (FiscalDueRepository) EnsureFiscalQueueTx(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO workflow.work_queue(tenant_id,code,name,domain_code,assignment_policy,sla_minutes,active)
 VALUES($1,$2,'Synthetic fiscal response','OTHER','MANUAL',NULL,true)
 ON CONFLICT(tenant_id,code) DO NOTHING
 RETURNING id`, tenant, fiscalQueueCode).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM workflow.work_queue WHERE tenant_id=$1 AND code=$2`, tenant, fiscalQueueCode).Scan(&id)
	}
	if err != nil {
		return uuid.Nil, err
	}
	var valid bool
	err = tx.QueryRow(ctx, `SELECT domain_code='OTHER' AND assignment_policy='MANUAL' AND sla_minutes IS NULL
 AND escalation_queue_id IS NULL AND active AND name='Synthetic fiscal response' AND required_permission='worklist.read'
 FROM workflow.work_queue WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&valid)
	if err != nil {
		return uuid.Nil, err
	}
	if !valid {
		return uuid.Nil, errors.New("workflow: conflicting fiscal simulator queue")
	}
	return id, nil
}

func (p FiscalDueRepository) RaiseFiscalDueTx(ctx context.Context, tx pgx.Tx, tenant, inbox uuid.UUID, due time.Time) (uuid.UUID, error) {
	queue, err := p.EnsureFiscalQueueTx(ctx, tx, tenant)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO workflow.work_item(tenant_id,queue_id,aggregate_type,aggregate_id,title,priority,due_at,sla_minutes_snapshot)
 VALUES($1,$2,$3,$4,'Synthetic fiscal response due',100,$5,11520)
 ON CONFLICT(tenant_id,aggregate_type,aggregate_id) WHERE aggregate_type='FISCAL_MOCK_RESPONSE'
 DO NOTHING RETURNING id`, tenant, queue, fiscalAggregateType, inbox, due).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		var existingDue time.Time
		var existingQueue uuid.UUID
		var minutes int
		var valid bool
		err = tx.QueryRow(ctx, `SELECT id,due_at,queue_id,sla_minutes_snapshot,title='Synthetic fiscal response due' AND status='OPEN' AND assignee_actor_id IS NULL AND escalated_at IS NULL FROM workflow.work_item WHERE tenant_id=$1 AND aggregate_type=$2 AND aggregate_id=$3 FOR UPDATE`, tenant, fiscalAggregateType, inbox).Scan(&id, &existingDue, &existingQueue, &minutes, &valid)
		if err == nil && (!existingDue.Equal(due) || existingQueue != queue || minutes != 11520 || !valid) {
			return uuid.Nil, errors.New("workflow: conflicting fiscal due time")
		}
	}
	return id, err
}

func (FiscalDueRepository) CloseFiscalDueTx(ctx context.Context, tx pgx.Tx, tenant, inbox uuid.UUID, reason string, at time.Time) error {
	if reason != "ACKNOWLEDGED" && reason != "CANCELLED" {
		return errors.New("workflow: invalid fiscal closure")
	}
	var id uuid.UUID
	var previous string
	var priorOutcome *string
	err := tx.QueryRow(ctx, `SELECT id,status,outcome_code FROM workflow.work_item WHERE tenant_id=$1 AND aggregate_type='FISCAL_MOCK_RESPONSE' AND aggregate_id=$2 FOR UPDATE`, tenant, inbox).Scan(&id, &previous, &priorOutcome)
	if err != nil {
		return err
	}
	if previous == "COMPLETED" || previous == "CANCELLED" {
		if previous == "COMPLETED" && reason == "ACKNOWLEDGED" && priorOutcome != nil && *priorOutcome == "SYNTHETIC_RESPONSE_ACKNOWLEDGED" || previous == "CANCELLED" && reason == "CANCELLED" {
			return nil
		}
		return errors.New("workflow: conflicting fiscal closure")
	}
	status := "CANCELLED"
	var completedAt any
	var outcome any
	if reason == "ACKNOWLEDGED" {
		status = "COMPLETED"
		completedAt = at
		outcome = "SYNTHETIC_RESPONSE_ACKNOWLEDGED"
	}
	_, err = tx.Exec(ctx, `UPDATE workflow.work_item SET status=$3,completed_at=$4,outcome_code=$5,row_version=row_version+1,updated_at=$6 WHERE tenant_id=$1 AND id=$2`, tenant, id, status, completedAt, outcome, at)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO workflow.status_event(tenant_id,aggregate_type,aggregate_id,from_status,to_status,transition_code,metadata_json) VALUES($1,'WORK_ITEM',$2,$3,$4,$5,'{}'::jsonb)`, tenant, id, previous, status, "FISCAL_MOCK_RESPONSE_"+reason)
	return err
}
