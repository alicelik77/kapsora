package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// InvoiceObserver reads policy evidence inside the invoice's tenant transaction. It requires
// no policy administration authority and never supplies a value to the legacy gates.
type InvoiceObserver struct{}

var _ application.InvoiceObserver = InvoiceObserver{}

func (InvoiceObserver) ObserveInvoice(ctx context.Context, in application.InvoiceObservation) (application.InvoiceComparison, error) {
	out := application.InvoiceComparison{Request: in, Status: "unavailable", Code: "shadow_context_invalid"}
	if in.Tx == nil {
		return out, fmt.Errorf("policy shadow: tenant transaction required")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if in.TenantID == uuid.Nil || in.InvoiceID == uuid.Nil {
		return out, nil
	}
	day, dayErr := time.Parse("2006-01-02", in.BusinessDate)
	if dayErr != nil || day.Format("2006-01-02") != in.BusinessDate {
		return out, nil
	}
	if _, err := domain.ParseValue(mustField(domain.AllocationTolerance), in.ActualTolerance, in.Currency); err != nil {
		return out, nil
	}
	sp, err := in.Tx.Begin(ctx)
	if err != nil {
		return out, fmt.Errorf("policy shadow: savepoint: %w", err)
	}
	observed, observeErr := observeInvoice(ctx, sp, in)
	if observeErr != nil {
		if rollbackErr := sp.Rollback(ctx); rollbackErr != nil {
			return out, fmt.Errorf("policy shadow: rollback savepoint: %w", rollbackErr)
		}
		if err := ctx.Err(); err != nil {
			return out, err
		}
		// SQL and configuration failures are deliberately classified without their raw text.
		out.Code = "shadow_read_unavailable"
		if errors.Is(observeErr, domain.ErrConfiguration) || errors.Is(observeErr, application.ErrNotFound) {
			out.Code = "shadow_configuration_invalid"
		}
		if errors.Is(observeErr, errPayerContext) {
			out.Code = "shadow_payer_invalid"
		}
		return out, nil
	}
	if err := sp.Commit(ctx); err != nil {
		return out, fmt.Errorf("policy shadow: release savepoint: %w", err)
	}
	return observed, nil
}

var errPayerContext = errors.New("policy shadow: invalid payer")

func observeInvoice(ctx context.Context, tx pgx.Tx, in application.InvoiceObservation) (application.InvoiceComparison, error) {
	out := application.InvoiceComparison{Request: in, Status: "unavailable"}
	if in.PayerID != uuid.Nil {
		ok, err := sqlcgen.New(tx).HealthFinancePolicyCheckPayer(ctx, sqlcgen.HealthFinancePolicyCheckPayerParams{TenantID: in.TenantID, PayerID: in.PayerID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return out, err
		}
		if errors.Is(err, pgx.ErrNoRows) || ok == nil || !*ok {
			return out, errPayerContext
		}
	}
	current, _, err := head(ctx, tx, in.TenantID)
	if err != nil {
		return out, err
	}
	if current == uuid.Nil {
		out.Status = "no_published_head"
		return out, nil
	}
	view, err := loadObservedSchedule(ctx, tx, in.TenantID, current)
	if err != nil {
		return out, err
	}
	if !view.Published {
		return out, domain.ErrConfiguration
	}
	decisions, err := application.Preview(view.Schedule, domain.Context{TenantID: in.TenantID, PayerID: in.PayerID, BusinessDate: in.BusinessDate, Currency: in.Currency}, domain.AllocationTolerance, domain.InvoiceRequiresImage)
	if err != nil {
		return out, domain.ErrConfiguration
	}
	rows, err := ListLegacySettings(ctx, tx, in.TenantID)
	if err != nil {
		return out, err
	}
	inventory, err := application.Inventory(in.TenantID, in.Currency, rows)
	if err != nil {
		return out, domain.ErrConfiguration
	}
	byKey := make(map[domain.Key]application.InventoryEntry, len(inventory))
	for _, entry := range inventory {
		byKey[entry.Key] = entry
	}
	actualTolerance, _ := domain.ParseValue(mustField(domain.AllocationTolerance), in.ActualTolerance, in.Currency)
	out.Status, out.RevisionID = "compared", current
	out.Tolerance = application.ComparedField{Decision: decisions[0], Equal: decisions[0].Value.String() == actualTolerance.String(), Inventory: byKey[domain.AllocationTolerance]}
	out.RequiresImage = application.ComparedField{Decision: decisions[1], Equal: decisions[1].Value.Boolean == in.ActualRequiresImage, Inventory: byKey[domain.InvoiceRequiresImage]}
	out.Tolerance.LegacyObservedMatchesActual = out.Tolerance.Inventory.LegacyResult != "" && out.Tolerance.Inventory.LegacyResult == actualTolerance.String() && !out.Tolerance.Inventory.Blocker
	out.RequiresImage.LegacyObservedMatchesActual = out.RequiresImage.Inventory.LegacyResult != "" && out.RequiresImage.Inventory.LegacyResult == strconv.FormatBool(in.ActualRequiresImage) && !out.RequiresImage.Inventory.Blocker
	out.Equal = out.Tolerance.Equal && out.RequiresImage.Equal
	return out, nil
}

func mustField(key domain.Key) domain.Field { f, _ := domain.Lookup(key); return f }

// loadObservedSchedule hydrates one captured immutable revision in a bounded number of
// reads. It deliberately avoids the administration parent/payer locks and authority path.
func loadObservedSchedule(ctx context.Context, tx pgx.Tx, tenant, revision uuid.UUID) (application.ScheduleView, error) {
	row, err := sqlcgen.New(tx).HealthFinancePolicyGetSchedule(ctx, sqlcgen.HealthFinancePolicyGetScheduleParams{TenantID: tenant, ID: revision})
	if errors.Is(err, pgx.ErrNoRows) {
		return application.ScheduleView{}, application.ErrNotFound
	}
	if err != nil {
		return application.ScheduleView{}, err
	}
	view := application.ScheduleView{Schedule: domain.Schedule{TenantID: tenant, RevisionID: revision}, Published: row.Published}
	rows, err := sqlcgen.New(tx).HealthFinancePolicyObserveEntries(ctx, sqlcgen.HealthFinancePolicyObserveEntriesParams{TenantID: tenant, ScheduleID: revision})
	if err != nil {
		return view, err
	}
	for i, entry := range rows {
		if int(entry.Ordinal) != i {
			return view, domain.ErrConfiguration
		}
		rec := domain.Record{TenantID: tenant, ContentVersionID: entry.ContentID, Key: domain.Key(entry.FieldKey), Scope: domain.Scope(entry.ScopeType), PayerID: entry.PayerID.UUID, From: entry.EffectiveFrom, To: entry.EffectiveTo, Value: entry.ValueText}
		if entry.CurrencyCode != nil {
			rec.Currency = *entry.CurrencyCode
		}
		view.Schedule.Records = append(view.Schedule.Records, rec)
	}
	if len(rows) != int(row.EntryCount) {
		return view, domain.ErrConfiguration
	}
	return view, nil
}
