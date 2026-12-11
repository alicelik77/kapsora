package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/benefit/eligibility"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// EligibilityHistoricalPolicyResolver reads a published schedule in the caller's
// tenant transaction. A missing configured rule preserves the legacy check.
type EligibilityHistoricalPolicyResolver struct{}

var _ eligibility.HistoricalPolicy = EligibilityHistoricalPolicyResolver{}

func (EligibilityHistoricalPolicyResolver) ResolveHistorical(ctx context.Context, tx pgx.Tx, tenant, payer uuid.UUID, serviceAt, now time.Time) (eligibility.HistoricalDecision, error) {
	if tx == nil || tenant == uuid.Nil || serviceAt.IsZero() || now.IsZero() {
		return eligibility.HistoricalDecision{}, domain.ErrConfiguration
	}
	var zone string
	if err := tx.QueryRow(ctx, `SELECT default_time_zone FROM platform.tenant WHERE id=$1`, tenant).Scan(&zone); err != nil {
		return eligibility.HistoricalDecision{}, fmt.Errorf("eligibility policy tenant zone: %w", err)
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return eligibility.HistoricalDecision{}, domain.ErrConfiguration
	}
	// serviceAt is an API date-only value. Its components are already the civil
	// service date; converting the midnight UTC representation would move it
	// backward in western time zones.
	serviceDay, commandDay := eligibilityCivilDays(serviceAt, now, loc)
	revision, _, err := head(ctx, tx, tenant)
	if err != nil {
		return eligibility.HistoricalDecision{}, err
	}
	if revision == uuid.Nil {
		return eligibility.HistoricalDecision{}, nil
	}
	view, err := loadObservedSchedule(ctx, tx, tenant, revision)
	if err != nil || !view.Published {
		if errors.Is(err, application.ErrNotFound) {
			return eligibility.HistoricalDecision{}, domain.ErrConfiguration
		}
		if err != nil {
			return eligibility.HistoricalDecision{}, err
		}
		return eligibility.HistoricalDecision{}, domain.ErrConfiguration
	}
	resolved, err := application.Preview(view.Schedule, domain.Context{TenantID: tenant, PayerID: payer, BusinessDate: serviceDay}, domain.EligibilityHistoricalLookbackDays)
	if err != nil || len(resolved) != 1 || resolved[0].Value.Kind != domain.Integer {
		return eligibility.HistoricalDecision{}, domain.ErrConfiguration
	}
	d := resolved[0]
	if d.Provenance.Origin != "configured" {
		return eligibility.HistoricalDecision{}, nil
	}
	if d.Provenance.Scope == domain.Payer {
		// This is server-derived from the selected enrollment; verify its active
		// tenant relationship before using a payer-scoped rule.
		var valid bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM directory.tenant_organization p
			WHERE p.tenant_id=$1 AND p.id=$2 AND p.relationship_role='PAYER'
			AND p.status='ACTIVE' AND p.valid_period @> $3::date)`, tenant, payer, commandDay).Scan(&valid)
		if err != nil {
			return eligibility.HistoricalDecision{}, fmt.Errorf("eligibility policy payer: %w", err)
		}
		if !valid {
			return eligibility.HistoricalDecision{}, domain.ErrConfiguration
		}
	}
	return eligibility.HistoricalDecision{
		Active: true, Accepted: historicalDateAccepted(serviceDay, commandDay, d.Value.Integer),
		Days: d.Value.Integer, CommandDay: commandDay, ServiceDay: serviceDay, TenantZone: zone,
		ScheduleRevisionID: revision, ContentVersionID: d.Provenance.ContentVersionID,
		Scope: string(d.Provenance.Scope), EffectiveFrom: d.Provenance.EffectiveFrom,
		EffectiveTo: d.Provenance.EffectiveTo,
	}, nil
}

func eligibilityCivilDays(serviceDate, now time.Time, tenantZone *time.Location) (string, string) {
	return serviceDate.Format(time.DateOnly), now.In(tenantZone).Format(time.DateOnly)
}

// historicalDateAccepted compares civil dates, so a 23 or 25 hour DST day
// counts as exactly one day and the lower boundary remains inclusive.
func historicalDateAccepted(serviceDay, commandDay string, days int) bool {
	service, _ := time.Parse(time.DateOnly, serviceDay)
	command, _ := time.Parse(time.DateOnly, commandDay)
	return !service.Before(command.AddDate(0, 0, -days))
}
