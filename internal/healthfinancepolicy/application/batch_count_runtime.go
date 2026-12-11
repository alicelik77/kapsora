package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// ErrBatchCountConfiguration is a safe failure for an activated count policy.
var ErrBatchCountConfiguration = errors.New("healthfinancepolicy: batch count configuration invalid")

type BatchCountDecisionRequest struct {
	Tx                         pgx.Tx
	TenantID, BatchID, PayerID uuid.UUID
	PeriodFrom                 time.Time
}

type BatchCountPolicyResolver interface {
	ResolveBatchCounts(context.Context, BatchCountDecisionRequest) (BatchCountDecision, error)
}

type BatchCountDecision struct {
	Active                           bool
	Minimum, Maximum                 int
	ActivationID, RevisionID         uuid.UUID
	BusinessDate                     string
	PayerID                          uuid.UUID
	MinimumDecision, MaximumDecision domain.Decision
}

// AuditDetail describes the actual count authority, independently of threshold shadow evidence.
func (d BatchCountDecision) AuditDetail() map[string]any {
	if !d.Active {
		return nil
	}
	out := map[string]any{
		"policy_decision_batch_count_authority":     "policy",
		"policy_decision_batch_count_activation_id": d.ActivationID,
		"policy_decision_batch_count_revision_id":   d.RevisionID,
		"policy_decision_batch_count_business_date": d.BusinessDate,
		"policy_decision_batch_count_minimum":       d.Minimum,
		"policy_decision_batch_count_maximum":       d.Maximum,
	}
	if d.PayerID != uuid.Nil {
		out["policy_decision_batch_count_payer_id"] = d.PayerID
	}
	batchCountFieldAudit(out, "minimum", d.MinimumDecision)
	batchCountFieldAudit(out, "maximum", d.MaximumDecision)
	return out
}

func batchCountFieldAudit(out map[string]any, field string, decision domain.Decision) {
	base := "policy_decision_batch_count_" + field + "_"
	out[base+"origin"] = decision.Provenance.Origin
	out[base+"scope"] = string(decision.Provenance.Scope)
	if decision.Provenance.ContentVersionID != uuid.Nil {
		out[base+"content_id"] = decision.Provenance.ContentVersionID
	}
	if decision.Provenance.EffectiveFrom != "" {
		out[base+"from"] = decision.Provenance.EffectiveFrom
	}
	if decision.Provenance.EffectiveTo != "" {
		out[base+"to"] = decision.Provenance.EffectiveTo
	}
}
