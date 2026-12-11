package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// ErrInvoiceConfiguration is a safe, stable failure for an active invoice policy.
// Database failures remain distinct.
var ErrInvoiceConfiguration = errors.New("healthfinancepolicy: invoice configuration invalid")

type InvoiceDecisionRequest struct {
	Tx           pgx.Tx
	TenantID     uuid.UUID
	InvoiceID    uuid.UUID
	BusinessDate string
	Currency     string
	PayerID      uuid.UUID
}

type InvoicePolicyResolver interface {
	ResolveInvoice(context.Context, InvoiceDecisionRequest) (InvoiceDecision, error)
}

type InvoiceFieldSource struct {
	Authority        string
	Origin           string
	ActivationID     uuid.UUID
	ScheduleID       uuid.UUID
	ContentID        uuid.UUID
	Scope            domain.Scope
	EffectiveFrom    string
	EffectiveTo      string
	LegacyStatus     string
	LegacySensitive  bool
	LegacyRowVersion int64
	LegacyCreatedAt  time.Time
	LegacyUpdatedAt  time.Time
}

type InvoiceDecision struct {
	Request       InvoiceDecisionRequest
	Tolerance     string
	RequiresImage bool
	ToleranceFrom InvoiceFieldSource
	ImageFrom     InvoiceFieldSource
}

// AuditDetail contains only applied values and safe source identifiers.
func (d InvoiceDecision) AuditDetail() map[string]any {
	out := map[string]any{
		"policy_decision_schema_version": 1,
		"policy_decision_consumer":       "invoice.submit",
		"policy_decision_business_date":  d.Request.BusinessDate,
		"policy_decision_currency":       d.Request.Currency,
	}
	if !d.ToleranceFrom.LegacySensitive {
		out["policy_decision_tolerance"] = d.Tolerance
	} else {
		out["policy_decision_tolerance_redacted"] = true
	}
	if !d.ImageFrom.LegacySensitive {
		out["policy_decision_requires_image"] = d.RequiresImage
	} else {
		out["policy_decision_requires_image_redacted"] = true
	}
	if d.Request.PayerID != uuid.Nil {
		out["policy_decision_payer_id"] = d.Request.PayerID
	}
	invoiceFieldAudit(out, "tolerance", d.ToleranceFrom)
	invoiceFieldAudit(out, "requires_image", d.ImageFrom)
	return out
}

func invoiceFieldAudit(out map[string]any, name string, source InvoiceFieldSource) {
	base := "policy_decision_" + name + "_"
	out[base+"authority"] = source.Authority
	out[base+"origin"] = source.Origin
	if source.ActivationID != uuid.Nil {
		out[base+"activation_id"] = source.ActivationID
		out[base+"schedule_id"] = source.ScheduleID
		out[base+"scope"] = string(source.Scope)
		if source.ContentID != uuid.Nil {
			out[base+"content_id"] = source.ContentID
		}
		if source.EffectiveFrom != "" {
			out[base+"from"] = source.EffectiveFrom
		}
		if source.EffectiveTo != "" {
			out[base+"to"] = source.EffectiveTo
		}
		return
	}
	out[base+"legacy_status"] = source.LegacyStatus
	if source.LegacyRowVersion > 0 {
		out[base+"legacy_row_version"] = source.LegacyRowVersion
		out[base+"legacy_created_at"] = source.LegacyCreatedAt.UTC().Format(time.RFC3339Nano)
		out[base+"legacy_updated_at"] = source.LegacyUpdatedAt.UTC().Format(time.RFC3339Nano)
	}
}
