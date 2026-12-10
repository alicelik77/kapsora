package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// ErrAdmissionConfiguration is a safe failure for an activated admission policy.
var ErrAdmissionConfiguration = errors.New("healthfinancepolicy: admission configuration invalid")

// AdmissionDecisionRequest is evaluated in the caller's tenant-bound transaction.
type AdmissionDecisionRequest struct {
	Tx          pgx.Tx
	TenantID    uuid.UUID
	AdmissionAt time.Time
	Now         time.Time
	// Called only after a single runtime snapshot has captured the active
	// payer capability. The fourth argument is the command civil day in the
	// captured tenant zone. The health module validates and locks the lineage.
	LoadPayerContext func(context.Context, pgx.Tx, uuid.UUID, string) (AdmissionPayerContext, error)
}

const AdmissionPayerContextVersion = "admission-payer-context-v1"

// AdmissionPayerContext is server-derived evidence from the health case chain.
// Its clinical IDs are retained for a restricted health proof, never broad audit.
type AdmissionPayerContext struct {
	CaseID, EnrollmentID, MembershipID, PersonID, PlanID, ProgramID, PayerID uuid.UUID
	CaseRowVersion, EnrollmentRowVersion, MembershipRowVersion               int64
	PlanRowVersion, ProgramRowVersion, PayerRowVersion                       int64
	ContextVersion                                                           string
}

type AdmissionPolicyResolver interface {
	ResolveAdmission(context.Context, AdmissionDecisionRequest) (AdmissionDecision, error)
}

// AdmissionDecision describes only the active policy decision. When Active is false,
// the caller retains its exact legacy gate and observer behavior.
type AdmissionDecision struct {
	Active            bool
	Accepted          bool
	BackdateDays      int
	FutureDays        int
	ActivationID      uuid.UUID
	PayerActivationID uuid.UUID
	PayerContext      *AdmissionPayerContext
	RevisionID        uuid.UUID
	TenantZone        string
	AdmissionDay      string
	CommandDay        string
	Backdate          domain.Decision
	Future            domain.Decision
}

// AuditDetail records the applied policy and its immutable provenance. It is empty
// for inactive tenants and never contains tenant setting rows or patient data.
func (d AdmissionDecision) AuditDetail() map[string]any {
	if !d.Active {
		return nil
	}
	out := map[string]any{
		"policy_decision_schema_version":      1,
		"policy_decision_consumer":            "inpatient_stay.create",
		"policy_decision_authority":           "policy",
		"policy_decision_date_basis":          AdmissionDateBasis,
		"policy_decision_date_transition_ack": AdmissionDateTransitionAck,
		"policy_decision_activation_id":       d.ActivationID,
		"policy_decision_revision_id":         d.RevisionID,
		"policy_decision_tenant_zone":         d.TenantZone,
		"policy_decision_admission_day":       d.AdmissionDay,
		"policy_decision_command_day":         d.CommandDay,
		"policy_decision_accepted":            d.Accepted,
	}
	if d.PayerActivationID != uuid.Nil && d.PayerContext != nil {
		out["policy_decision_payer_activation_id"] = d.PayerActivationID
		out["policy_decision_payer_id"] = d.PayerContext.PayerID
		out["policy_decision_context_version"] = d.PayerContext.ContextVersion
	}
	admissionFieldAudit(out, "backdate", d.Backdate)
	admissionFieldAudit(out, "future", d.Future)
	return out
}

func admissionFieldAudit(out map[string]any, field string, d domain.Decision) {
	base := "policy_decision_" + field + "_"
	out[base+"days"] = d.Value.Integer
	out[base+"origin"] = d.Provenance.Origin
	out[base+"scope"] = string(d.Provenance.Scope)
	if d.Provenance.ContentVersionID != uuid.Nil {
		out[base+"content_id"] = d.Provenance.ContentVersionID
	}
	if d.Provenance.EffectiveFrom != "" {
		out[base+"from"] = d.Provenance.EffectiveFrom
	}
	if d.Provenance.EffectiveTo != "" {
		out[base+"to"] = d.Provenance.EffectiveTo
	}
}
