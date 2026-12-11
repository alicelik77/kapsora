package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/settings"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

type invoiceActivation struct {
	ID               uuid.UUID `json:"id"`
	FieldKey         string    `json:"field_key"`
	CurrencySelector string    `json:"currency_selector"`
}

type invoiceSetting struct {
	Key       string          `json:"key"`
	Scalar    *string         `json:"scalar"`
	Raw       json.RawMessage `json:"raw"`
	Sensitive bool            `json:"sensitive"`
	Version   int64           `json:"version"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type InvoicePolicyResolver struct{}

var _ application.InvoicePolicyResolver = InvoicePolicyResolver{}

func (InvoicePolicyResolver) ResolveInvoice(ctx context.Context, in application.InvoiceDecisionRequest) (application.InvoiceDecision, error) {
	if in.Tx == nil || in.TenantID == uuid.Nil || in.InvoiceID == uuid.Nil {
		return application.InvoiceDecision{}, application.ErrInvoiceConfiguration
	}
	snapshot, err := sqlcgen.New(in.Tx).HealthFinancePolicyInvoiceSnapshot(ctx, in.TenantID)
	if err != nil {
		return application.InvoiceDecision{}, fmt.Errorf("invoice policy snapshot: %w", err)
	}
	var activations []invoiceActivation
	var rows []invoiceSetting
	if json.Unmarshal([]byte(snapshot.Activations), &activations) != nil || json.Unmarshal([]byte(snapshot.LegacySettings), &rows) != nil {
		return application.InvoiceDecision{}, application.ErrInvoiceConfiguration
	}
	toleranceID, imageID := uuid.Nil, uuid.Nil
	for _, a := range activations {
		switch {
		case a.FieldKey == string(domain.AllocationTolerance) && a.CurrencySelector == in.Currency:
			toleranceID = a.ID
		case a.FieldKey == string(domain.InvoiceRequiresImage) && a.CurrencySelector == "":
			imageID = a.ID
		}
	}
	d := application.InvoiceDecision{Request: in}
	if toleranceID == uuid.Nil || imageID == uuid.Nil {
		legacy, sources, err := exactInvoiceLegacy(in.TenantID, in.Currency, rows)
		if err != nil {
			return d, err
		}
		if toleranceID == uuid.Nil {
			d.Tolerance, d.ToleranceFrom = legacy.AllocationTolerance, sources[settings.KeyAllocationTolerance]
		}
		if imageID == uuid.Nil {
			d.RequiresImage, d.ImageFrom = legacy.InvoiceRequiresImage, sources[settings.KeyInvoiceRequiresImage]
		}
	}
	if toleranceID == uuid.Nil && imageID == uuid.Nil {
		return d, nil
	}
	if snapshot.ScheduleID == "" {
		return d, application.ErrInvoiceConfiguration
	}
	head, err := uuid.Parse(snapshot.ScheduleID)
	if err != nil || head == uuid.Nil {
		return d, application.ErrInvoiceConfiguration
	}
	if in.PayerID != uuid.Nil {
		ok, err := sqlcgen.New(in.Tx).HealthFinancePolicyCheckPayer(ctx, sqlcgen.HealthFinancePolicyCheckPayerParams{TenantID: in.TenantID, PayerID: in.PayerID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return d, fmt.Errorf("invoice policy payer: %w", err)
		}
		if errors.Is(err, pgx.ErrNoRows) || ok == nil || !*ok {
			return d, application.ErrInvoiceConfiguration
		}
	}
	view, err := loadObservedSchedule(ctx, in.Tx, in.TenantID, head)
	if err != nil {
		if errors.Is(err, application.ErrNotFound) || errors.Is(err, domain.ErrConfiguration) {
			return d, application.ErrInvoiceConfiguration
		}
		return d, fmt.Errorf("invoice policy schedule: %w", err)
	}
	if !view.Published {
		return d, application.ErrInvoiceConfiguration
	}
	keys := []domain.Key{}
	if toleranceID != uuid.Nil {
		keys = append(keys, domain.AllocationTolerance)
	}
	if imageID != uuid.Nil {
		keys = append(keys, domain.InvoiceRequiresImage)
	}
	decisions, err := application.Preview(view.Schedule, domain.Context{
		TenantID: in.TenantID, PayerID: in.PayerID, BusinessDate: in.BusinessDate, Currency: in.Currency,
	}, keys...)
	if err != nil {
		return d, application.ErrInvoiceConfiguration
	}
	for _, decision := range decisions {
		var source application.InvoiceFieldSource
		activationID := imageID
		if decision.Key == domain.AllocationTolerance {
			activationID = toleranceID
		}
		source = application.InvoiceFieldSource{
			Authority: "policy", Origin: decision.Provenance.Origin,
			ActivationID: activationID, ScheduleID: head,
			ContentID:     decision.Provenance.ContentVersionID,
			Scope:         decision.Provenance.Scope,
			EffectiveFrom: decision.Provenance.EffectiveFrom,
			EffectiveTo:   decision.Provenance.EffectiveTo,
		}
		if decision.Key == domain.AllocationTolerance {
			d.Tolerance, d.ToleranceFrom = decision.Value.String(), source
		} else {
			d.RequiresImage, d.ImageFrom = decision.Value.Boolean, source
		}
	}
	return d, nil
}

// exactInvoiceLegacy mirrors settings.Load's grouped SQL-null scan and FromMap
// fallback. Inventory classification is used only for redacted audit metadata.
func exactInvoiceLegacy(tenant uuid.UUID, currency string, rows []invoiceSetting) (settings.Values, map[string]application.InvoiceFieldSource, error) {
	raw := make(map[string]string, len(rows))
	sources := map[string]application.InvoiceFieldSource{
		settings.KeyAllocationTolerance:  {Authority: "legacy", Origin: "application_default", LegacyStatus: "absent"},
		settings.KeyInvoiceRequiresImage: {Authority: "legacy", Origin: "application_default", LegacyStatus: "absent"},
	}
	inventoryRows := make([]application.RawSetting, 0, len(rows))
	for _, row := range rows {
		if row.Scalar == nil {
			return settings.Values{}, nil, fmt.Errorf("billing: read tenant settings: cannot scan NULL into string")
		}
		raw[row.Key] = *row.Scalar
		inventoryRows = append(inventoryRows, application.RawSetting{
			TenantID: tenant, Key: row.Key, ValueJSON: row.Raw,
			IsSensitive: row.Sensitive, RowVersion: row.Version,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
		if _, ok := sources[row.Key]; ok {
			sources[row.Key] = application.InvoiceFieldSource{
				Authority: "legacy", Origin: "legacy_setting", LegacyStatus: "unclassified", LegacySensitive: row.Sensitive,
				LegacyRowVersion: row.Version, LegacyCreatedAt: row.CreatedAt, LegacyUpdatedAt: row.UpdatedAt,
			}
			if row.Sensitive {
				source := sources[row.Key]
				source.Origin = "legacy_sensitive"
				sources[row.Key] = source
			}
		}
	}
	if inventory, err := application.Inventory(tenant, currency, inventoryRows); err == nil {
		for _, entry := range inventory {
			if source, ok := sources[string(entry.Key)]; ok {
				source.LegacyStatus = string(entry.Status)
				if !source.LegacySensitive && (entry.Status == application.InvalidValue || entry.Status == application.UnsupportedRepresentation || !entry.Parity) {
					source.Origin = "legacy_fallback"
				}
				sources[string(entry.Key)] = source
			}
		}
	}
	return settings.FromMap(raw), sources, nil
}
