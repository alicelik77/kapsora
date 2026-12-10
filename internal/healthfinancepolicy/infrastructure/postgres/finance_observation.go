package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

type FinanceObserver struct{}

var _ application.FinanceObserver = FinanceObserver{}

func (FinanceObserver) ObserveFinance(ctx context.Context, in application.FinanceObservation) (application.FinanceComparison, error) {
	out := application.FinanceComparison{Request: in, Status: "unavailable", Code: "shadow_context_invalid"}
	if in.Tx == nil {
		return out, fmt.Errorf("policy finance shadow: tenant transaction required")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if in.TenantID == uuid.Nil || in.ResourceID == uuid.Nil || in.Now.IsZero() || !application.FinanceObservationValid(in) {
		return out, nil
	}
	sp, err := in.Tx.Begin(ctx)
	if err != nil {
		return out, fmt.Errorf("policy finance shadow: savepoint: %w", err)
	}
	observed, observeErr := observeFinance(ctx, sp, in)
	if observeErr != nil {
		if err := sp.Rollback(ctx); err != nil {
			return out, fmt.Errorf("policy finance shadow: rollback savepoint: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if errors.Is(observeErr, context.Canceled) || errors.Is(observeErr, context.DeadlineExceeded) {
			return out, observeErr
		}
		out.Code = "shadow_read_unavailable"
		if errors.Is(observeErr, domain.ErrConfiguration) || errors.Is(observeErr, application.ErrNotFound) {
			out.Code = "shadow_configuration_invalid"
		}
		if observed.Code == "shadow_zone_invalid" || observed.Code == "shadow_date_unsupported" || observed.Code == "shadow_context_invalid" {
			out.Code = observed.Code
		}
		return out, nil
	}
	if err := sp.Commit(ctx); err != nil {
		return out, fmt.Errorf("policy finance shadow: release savepoint: %w", err)
	}
	return observed, nil
}

func observeFinance(ctx context.Context, tx pgx.Tx, in application.FinanceObservation) (application.FinanceComparison, error) {
	out := application.FinanceComparison{Request: in, Status: "unavailable"}
	snapshot, err := sqlcgen.New(tx).HealthFinancePolicyBatchSnapshot(ctx, sqlcgen.HealthFinancePolicyBatchSnapshotParams{TenantID: in.TenantID, PayerID: uuid.Nil})
	if err != nil {
		return out, err
	}
	if !application.AdmissionZoneSupported(snapshot.TenantZone) {
		out.Code = "shadow_zone_invalid"
		return out, domain.ErrConfiguration
	}
	day, ok := application.AdmissionCivilDay(in.Now, snapshot.TenantZone)
	if !ok {
		out.Code = "shadow_date_unsupported"
		return out, domain.ErrConfiguration
	}
	if snapshot.ScheduleID == "" {
		out.Status = "no_published_head"
		return out, nil
	}
	revision, err := uuid.Parse(snapshot.ScheduleID)
	if err != nil || revision == uuid.Nil {
		return out, domain.ErrConfiguration
	}
	var rows []admissionSetting
	if json.Unmarshal([]byte(snapshot.LegacySettings), &rows) != nil {
		return out, domain.ErrConfiguration
	}
	var selected []application.RawSetting
	for _, row := range rows {
		if row.Key == string(in.FieldKey) {
			selected = append(selected, application.RawSetting{TenantID: in.TenantID, Key: row.Key, ValueJSON: row.Raw,
				IsSensitive: row.Sensitive, RowVersion: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
		}
	}
	entry, err := application.InventoryFinanceField(in.TenantID, in.FieldKey, in.Currency, selected)
	if err != nil {
		return out, domain.ErrConfiguration
	}
	view, err := loadObservedSchedule(ctx, tx, in.TenantID, revision)
	if err != nil {
		return out, err
	}
	if !view.Published {
		return out, domain.ErrConfiguration
	}
	validated, err := domain.ValidateSchedule(view.Schedule)
	if err != nil {
		return out, domain.ErrConfiguration
	}
	decisions, err := validated.Resolve(domain.Context{TenantID: in.TenantID, BusinessDate: day, Currency: in.Currency}, in.FieldKey)
	if err != nil || len(decisions) != 1 {
		return out, domain.ErrConfiguration
	}
	return application.CompareFinance(in, snapshot.TenantZone, revision, decisions[0], entry)
}
