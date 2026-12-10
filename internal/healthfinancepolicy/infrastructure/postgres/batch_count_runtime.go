package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// BatchCountPolicyResolver evaluates the activated pair in the caller's transaction.
type BatchCountPolicyResolver struct{}

var _ application.BatchCountPolicyResolver = BatchCountPolicyResolver{}

func (BatchCountPolicyResolver) ResolveBatchCounts(ctx context.Context, in application.BatchCountDecisionRequest) (application.BatchCountDecision, error) {
	var out application.BatchCountDecision
	if in.Tx == nil || in.TenantID == uuid.Nil || in.BatchID == uuid.Nil {
		return out, application.ErrBatchCountConfiguration
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	snapshot, err := sqlcgen.New(in.Tx).HealthFinancePolicyBatchCountRuntimeSnapshot(ctx,
		sqlcgen.HealthFinancePolicyBatchCountRuntimeSnapshotParams{TenantID: in.TenantID, PayerID: in.PayerID})
	if err != nil {
		return out, fmt.Errorf("batch count policy snapshot: %w", err)
	}
	if snapshot.ActivationID == "" {
		return out, nil
	}
	activation, err := uuid.Parse(snapshot.ActivationID)
	if err != nil || activation == uuid.Nil {
		return out, application.ErrBatchCountConfiguration
	}
	checked, err := uuid.Parse(snapshot.CheckedScheduleID)
	if err != nil || checked == uuid.Nil || snapshot.ValidatorVersion != application.BatchCountActivationValidatorVersion || !snapshot.PayerValid {
		return out, application.ErrBatchCountConfiguration
	}
	revision, err := uuid.Parse(snapshot.ScheduleID)
	if err != nil || revision == uuid.Nil || in.PeriodFrom.Year() < 1 || in.PeriodFrom.Year() > 9999 {
		return out, application.ErrBatchCountConfiguration
	}
	// The batch period stores a civil date. Its supplied Y/M/D are authoritative;
	// converting the instant through a tenant zone would change that date.
	day := in.PeriodFrom.Format(time.DateOnly)
	view, err := loadObservedSchedule(ctx, in.Tx, in.TenantID, revision)
	if err != nil {
		if errors.Is(err, application.ErrNotFound) || errors.Is(err, domain.ErrConfiguration) {
			return out, application.ErrBatchCountConfiguration
		}
		return out, fmt.Errorf("batch count policy schedule: %w", err)
	}
	if !view.Published {
		return out, application.ErrBatchCountConfiguration
	}
	decisions, err := application.Preview(view.Schedule, domain.Context{
		TenantID: in.TenantID, PayerID: in.PayerID, BusinessDate: day,
	}, domain.BatchMinInvoices, domain.BatchMaxInvoices)
	if err != nil || len(decisions) != 2 || decisions[0].Key != domain.BatchMinInvoices ||
		decisions[1].Key != domain.BatchMaxInvoices || decisions[0].Value.Kind != domain.Integer ||
		decisions[1].Value.Kind != domain.Integer || decisions[0].Value.Integer > decisions[1].Value.Integer {
		return out, application.ErrBatchCountConfiguration
	}
	return application.BatchCountDecision{
		Active: true, Minimum: decisions[0].Value.Integer, Maximum: decisions[1].Value.Integer,
		ActivationID: activation, RevisionID: revision, BusinessDate: day, PayerID: in.PayerID,
		MinimumDecision: decisions[0], MaximumDecision: decisions[1],
	}, nil
}
