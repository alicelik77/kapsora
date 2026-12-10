package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

var ErrFinanceConfiguration = errors.New("healthfinancepolicy: finance policy configuration invalid")

// FinanceDecisionRequest carries a command's validated identity and event time.
// The resolver reads activation and the current policy in the caller's transaction.
type FinanceDecisionRequest struct {
	Tx         pgx.Tx
	TenantID   uuid.UUID
	ResourceID uuid.UUID
	PayerID    uuid.UUID
	FieldKey   domain.Key
	Consumer   string
	Currency   string
	Now        time.Time
}

type FinanceDecision struct {
	Active       bool
	Consumer     string
	FieldKey     domain.Key
	Currency     string
	ResourceID   uuid.UUID
	Decision     domain.Decision
	ActivationID uuid.UUID
	RevisionID   uuid.UUID
	BusinessDate string
	TenantZone   string
	PayerID      uuid.UUID
}

// AuditDetail records only the applied typed value and immutable authority.
func (d FinanceDecision) AuditDetail() map[string]any {
	if !d.Active {
		return map[string]any{}
	}
	p := d.Decision.Provenance
	out := map[string]any{
		"policy_decision_finance_schema_version": 1,
		"policy_decision_finance_consumer":       d.Consumer,
		"policy_decision_finance_field_key":      d.FieldKey,
		"policy_decision_finance_authority":      "health_finance_policy",
		"policy_decision_finance_activation_id":  d.ActivationID,
		"policy_decision_finance_schedule_id":    d.RevisionID,
		"policy_decision_finance_business_date":  d.BusinessDate,
		"policy_decision_finance_tenant_zone":    d.TenantZone,
		"policy_decision_finance_value":          d.Decision.Value.String(),
		"policy_decision_finance_origin":         p.Origin,
		"policy_decision_finance_scope":          p.Scope,
	}
	if d.Currency != "" {
		out["policy_decision_finance_currency"] = d.Currency
	}
	if d.ResourceID != uuid.Nil {
		out["policy_decision_finance_resource_id"] = d.ResourceID
	}
	if d.PayerID != uuid.Nil {
		out["policy_decision_finance_payer_id"] = d.PayerID
	}
	if p.ContentVersionID != uuid.Nil {
		out["policy_decision_finance_content_id"] = p.ContentVersionID
	}
	if p.EffectiveFrom != "" {
		out["policy_decision_finance_from"] = p.EffectiveFrom
	}
	if p.EffectiveTo != "" {
		out["policy_decision_finance_to"] = p.EffectiveTo
	}
	return out
}

type FinancePolicyResolver interface {
	ResolveFinance(context.Context, FinanceDecisionRequest) (FinanceDecision, error)
}
