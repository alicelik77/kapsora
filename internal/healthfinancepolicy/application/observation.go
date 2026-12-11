package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// InvoiceObservation is the context and the actual legacy values used by invoice submission.
// Tx belongs to the caller and is already bound to TenantID.
type InvoiceObservation struct {
	Tx                  pgx.Tx
	TenantID            uuid.UUID
	InvoiceID           uuid.UUID
	BusinessDate        string
	Currency            string
	PayerID             uuid.UUID
	ActualTolerance     string
	ActualRequiresImage bool
}

type InvoiceObserver interface {
	ObserveInvoice(context.Context, InvoiceObservation) (InvoiceComparison, error)
}

type ComparedField struct {
	Decision                    domain.Decision
	Equal                       bool
	Inventory                   InventoryEntry
	LegacyObservedMatchesActual bool
}

// InvoiceComparison holds allowlisted evidence only. An unavailable observation must not
// contain an arbitrary database or parser error.
type InvoiceComparison struct {
	Request       InvoiceObservation
	Status        string
	Code          string
	RevisionID    uuid.UUID
	Tolerance     ComparedField
	RequiresImage ComparedField
	Equal         bool
}

// AuditDetail flattens the comparison because audit.SanitizeDetail drops nested objects.
func (o InvoiceComparison) AuditDetail() map[string]any {
	d := map[string]any{
		"policy_shadow_schema_version":        1,
		"policy_shadow_mode":                  "shadow",
		"policy_shadow_consumer":              "invoice.submit",
		"policy_shadow_business_date":         o.Request.BusinessDate,
		"policy_shadow_currency":              o.Request.Currency,
		"policy_shadow_actual_tolerance":      o.Request.ActualTolerance,
		"policy_shadow_actual_requires_image": o.Request.ActualRequiresImage,
		"policy_shadow_actual_origin":         "legacy_runtime",
		"policy_shadow_inventory_mode":        "observed_snapshot",
		"policy_shadow_status":                o.Status,
	}
	if o.Request.PayerID != uuid.Nil {
		d["policy_shadow_payer_id"] = o.Request.PayerID
	}
	if o.Code != "" {
		d["policy_shadow_code"] = o.Code
	}
	if o.Status != "compared" {
		return d
	}
	d["policy_shadow_revision_id"] = o.RevisionID
	d["policy_shadow_equal"] = o.Equal
	fieldDetail(d, "tolerance", o.Tolerance)
	fieldDetail(d, "requires_image", o.RequiresImage)
	return d
}

func fieldDetail(d map[string]any, prefix string, f ComparedField) {
	base := "policy_shadow_" + prefix + "_"
	d[base+"value"] = f.Decision.Value.String()
	d[base+"origin"] = f.Decision.Provenance.Origin
	d[base+"scope"] = string(f.Decision.Provenance.Scope)
	d[base+"equal"] = f.Equal
	if id := f.Decision.Provenance.ContentVersionID; id != uuid.Nil {
		d[base+"content_id"] = id
	}
	if from := f.Decision.Provenance.EffectiveFrom; from != "" {
		d[base+"from"] = from
	}
	if to := f.Decision.Provenance.EffectiveTo; to != "" {
		d[base+"to"] = to
	}
	d[base+"legacy_status"] = string(f.Inventory.Status)
	d[base+"legacy_blocker"] = f.Inventory.Blocker
	d[base+"legacy_origin"] = f.Inventory.Origin
	d[base+"legacy_observed_matches_actual"] = f.LegacyObservedMatchesActual
	if !f.LegacyObservedMatchesActual {
		d[base+"legacy_code"] = "legacy_changed_or_unavailable"
	}
	if f.Inventory.RowVersion > 0 {
		d[base+"legacy_observed_row_version"] = f.Inventory.RowVersion
	}
	if !f.Inventory.CreatedAt.IsZero() {
		d[base+"legacy_observed_created_at"] = f.Inventory.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z")
	}
	if !f.Inventory.UpdatedAt.IsZero() {
		d[base+"legacy_observed_updated_at"] = f.Inventory.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z")
	}
}
