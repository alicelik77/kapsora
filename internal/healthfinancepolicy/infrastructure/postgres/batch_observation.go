package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	benefit "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// BatchObserver reads shadow evidence inside an already tenant-bound command
// transaction. It never supplies a value to a legacy batch gate.
type BatchObserver struct{}

var _ application.BatchObserver = BatchObserver{}

func (BatchObserver) ObserveBatch(ctx context.Context, in application.BatchObservation) (application.BatchComparison, error) {
	out := application.BatchComparison{Request: in, Status: "unavailable", Code: "shadow_context_invalid"}
	if in.Tx == nil {
		return out, fmt.Errorf("policy batch shadow: tenant transaction required")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if in.TenantID == uuid.Nil || in.BatchID == uuid.Nil || in.Now.IsZero() ||
		in.Consumer != "batch.submit" && in.Consumer != "batch.decide" ||
		in.CountPolicyActive && in.Consumer != "batch.submit" ||
		in.CountPolicyActive && in.ThresholdPolicyActive ||
		in.ThresholdPolicyActive && in.Consumer != "batch.submit" ||
		in.Consumer == "batch.submit" && !in.CountPolicyActive && in.PeriodFrom.IsZero() {
		return out, nil
	}
	sp, err := in.Tx.Begin(ctx)
	if err != nil {
		return out, fmt.Errorf("policy batch shadow: savepoint: %w", err)
	}
	observed, observeErr := observeBatch(ctx, sp, in)
	if observeErr != nil {
		if rollbackErr := sp.Rollback(ctx); rollbackErr != nil {
			return out, fmt.Errorf("policy batch shadow: rollback savepoint: %w", rollbackErr)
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
		if errors.Is(observeErr, errPayerContext) {
			out.Code = "shadow_payer_invalid"
		}
		if observed.Code == "shadow_zone_invalid" || observed.Code == "shadow_date_unsupported" || observed.Code == "shadow_context_invalid" {
			out.Code = observed.Code
		}
		return out, nil
	}
	if err := sp.Commit(ctx); err != nil {
		return out, fmt.Errorf("policy batch shadow: release savepoint: %w", err)
	}
	return observed, nil
}

func observeBatch(ctx context.Context, tx pgx.Tx, in application.BatchObservation) (application.BatchComparison, error) {
	out := application.BatchComparison{Request: in, Status: "unavailable"}
	snapshot, err := sqlcgen.New(tx).HealthFinancePolicyBatchSnapshot(ctx, sqlcgen.HealthFinancePolicyBatchSnapshotParams{TenantID: in.TenantID, PayerID: in.PayerID})
	if err != nil {
		return out, err
	}
	if !application.AdmissionZoneSupported(snapshot.TenantZone) {
		out.Code = "shadow_zone_invalid"
		return out, domain.ErrConfiguration
	}
	commandDay, ok := application.AdmissionCivilDay(in.Now, snapshot.TenantZone)
	if !ok || in.Now.UTC().Year() < 1 || in.Now.UTC().Year() > 9999 ||
		in.Consumer == "batch.submit" && !in.CountPolicyActive && (in.PeriodFrom.Year() < 1 || in.PeriodFrom.Year() > 9999) {
		out.Code = "shadow_date_unsupported"
		return out, domain.ErrConfiguration
	}
	if !snapshot.PayerValid {
		return out, errPayerContext
	}
	// Context validity does not depend on the existence of a published head.
	if !in.ThresholdPolicyActive {
		thresholdField, _ := domain.Lookup(domain.BatchDecisionThreshold)
		if _, err := domain.ParseValue(thresholdField, thresholdField.Default, in.Currency); err != nil {
			out.Code = "shadow_context_invalid"
			return out, domain.ErrConfiguration
		}
	}
	amount, amountErr := benefit.ParseQuantity(in.Amount)
	thresholdBad := false
	if !in.ThresholdPolicyActive {
		actualThreshold, thresholdErr := benefit.ParseQuantity(in.ActualDecisionThreshold)
		thresholdBad = thresholdErr != nil || actualThreshold.IsNegative()
	}
	if amountErr != nil || amount.IsNegative() || thresholdBad ||
		in.Consumer == "batch.submit" && !in.CountPolicyActive && (in.InvoiceCount < 0 || in.ActualMinInvoices < 0 || in.ActualMaxInvoices < 0) {
		out.Code = "shadow_context_invalid"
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
	raw := make([]application.RawSetting, 0, len(rows))
	for _, row := range rows {
		if in.CountPolicyActive && (row.Key == string(domain.BatchMinInvoices) || row.Key == string(domain.BatchMaxInvoices)) ||
			in.ThresholdPolicyActive && row.Key == string(domain.BatchDecisionThreshold) {
			continue
		}
		raw = append(raw, application.RawSetting{TenantID: in.TenantID, Key: row.Key, ValueJSON: row.Raw,
			IsSensitive: row.Sensitive, RowVersion: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	inventory, err := application.Inventory(in.TenantID, in.Currency, raw)
	if err != nil {
		return out, domain.ErrConfiguration
	}
	byKey := make(map[domain.Key]application.InventoryEntry, len(inventory))
	for _, entry := range inventory {
		byKey[entry.Key] = entry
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
	base := domain.Context{TenantID: in.TenantID, PayerID: in.PayerID, Currency: in.Currency}
	var decisions []domain.Decision
	var selected []application.InventoryEntry
	if in.Consumer == "batch.submit" && !in.CountPolicyActive {
		base.BusinessDate = in.PeriodFrom.Format(time.DateOnly)
		decisions, err = validated.Resolve(base, domain.BatchMinInvoices, domain.BatchMaxInvoices)
		if err != nil {
			return out, domain.ErrConfiguration
		}
		selected = append(selected, byKey[domain.BatchMinInvoices], byKey[domain.BatchMaxInvoices])
	}
	base.BusinessDate = commandDay
	if !in.ThresholdPolicyActive {
		threshold, err := validated.Resolve(base, domain.BatchDecisionThreshold)
		if err != nil {
			return out, domain.ErrConfiguration
		}
		decisions = append(decisions, threshold...)
		selected = append(selected, byKey[domain.BatchDecisionThreshold])
	}
	return application.CompareBatch(in, snapshot.TenantZone, revision, decisions, selected)
}
