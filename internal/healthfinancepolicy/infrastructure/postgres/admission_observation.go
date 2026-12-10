package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// AdmissionObserver observes the admission policy inside the already tenant-bound
// command transaction. Its failures cannot change the legacy admission decision.
type AdmissionObserver struct{}

var _ application.AdmissionObserver = AdmissionObserver{}

type admissionSetting struct {
	Key       string          `json:"key"`
	Raw       json.RawMessage `json:"raw"`
	Sensitive bool            `json:"sensitive"`
	Version   int64           `json:"version"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

func (AdmissionObserver) ObserveAdmission(ctx context.Context, in application.AdmissionObservation) (application.AdmissionComparison, error) {
	out := application.AdmissionComparison{Request: in, Status: "unavailable", Code: "shadow_context_invalid"}
	if in.Tx == nil {
		return out, fmt.Errorf("policy admission shadow: tenant transaction required")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if in.TenantID == uuid.Nil || in.StayID == uuid.Nil || in.AdmissionAt.IsZero() || in.Now.IsZero() {
		return out, nil
	}
	sp, err := in.Tx.Begin(ctx)
	if err != nil {
		return out, fmt.Errorf("policy admission shadow: savepoint: %w", err)
	}
	observed, observeErr := observeAdmission(ctx, sp, in)
	if observeErr != nil {
		if rollbackErr := sp.Rollback(ctx); rollbackErr != nil {
			return out, fmt.Errorf("policy admission shadow: rollback savepoint: %w", rollbackErr)
		}
		if err := ctx.Err(); err != nil {
			return out, err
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
		return out, fmt.Errorf("policy admission shadow: release savepoint: %w", err)
	}
	return observed, nil
}

func observeAdmission(ctx context.Context, tx pgx.Tx, in application.AdmissionObservation) (application.AdmissionComparison, error) {
	out := application.AdmissionComparison{Request: in, Status: "unavailable"}
	snapshot, err := sqlcgen.New(tx).HealthFinancePolicyAdmissionSnapshot(ctx, in.TenantID)
	if err != nil {
		return out, err
	}
	// A malformed zone is unavailable even when there is no published head.
	if !application.AdmissionZoneSupported(snapshot.TenantZone) {
		out.Code = "shadow_zone_invalid"
		return out, domain.ErrConfiguration
	}
	if !application.AdmissionDatesSupported(in, snapshot.TenantZone) {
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
	raw := make([]application.RawSetting, 0, len(rows))
	for _, row := range rows {
		raw = append(raw, application.RawSetting{TenantID: in.TenantID, Key: row.Key, ValueJSON: row.Raw,
			IsSensitive: row.Sensitive, RowVersion: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	inventory, err := application.InventoryHealthWindows(in.TenantID, raw)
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
	admissionDay, ok := application.AdmissionCivilDay(in.AdmissionAt, snapshot.TenantZone)
	if !ok {
		out.Code = "shadow_date_unsupported"
		return out, domain.ErrConfiguration
	}
	decisions, err := application.Preview(view.Schedule, domain.Context{TenantID: in.TenantID, BusinessDate: admissionDay}, domain.BackdateDays, domain.FutureDays)
	if err != nil {
		return out, domain.ErrConfiguration
	}
	return application.CompareAdmission(in, snapshot.TenantZone, revision, decisions, inventory)
}
