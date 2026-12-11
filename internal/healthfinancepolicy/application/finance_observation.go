package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	benefit "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// FinanceObservation contains only the legacy value and predicate actually used by a
// successful command. The observer never supplies gate authority.
type FinanceObservation struct {
	Tx                   pgx.Tx
	TenantID, ResourceID uuid.UUID
	Consumer             string
	FieldKey             domain.Key
	Currency             string
	Now                  time.Time
	ActualValue          string
	Amount               string
}

type FinanceObserver interface {
	ObserveFinance(context.Context, FinanceObservation) (FinanceComparison, error)
}

type FinanceComparison struct {
	Request                                FinanceObservation
	Status, Code, BusinessDate, TenantZone string
	RevisionID                             uuid.UUID
	Field                                  ComparedField
	ActualPredicate, PolicyPredicate       bool
}

func FinanceObservationValid(in FinanceObservation) bool {
	switch in.Consumer {
	case "settlement.approve":
		return in.FieldKey == domain.SettlementCheckerThreshold && in.Currency != "" && in.Amount != ""
	case "reimbursement.create", "reimbursement.submit":
		return in.FieldKey == domain.ReimbursementDuplicateWindowDays && in.Currency == "" && in.Amount == ""
	default:
		return false
	}
}

func CompareFinance(in FinanceObservation, zone string, revision uuid.UUID, decision domain.Decision, inventory InventoryEntry) (FinanceComparison, error) {
	out := FinanceComparison{Request: in, Status: "unavailable", Code: "shadow_context_invalid"}
	if in.TenantID == uuid.Nil || in.ResourceID == uuid.Nil || in.Now.IsZero() || revision == uuid.Nil || !FinanceObservationValid(in) || decision.Key != in.FieldKey || inventory.Key != in.FieldKey {
		return out, domain.ErrConfiguration
	}
	if !AdmissionZoneSupported(zone) {
		out.Code = "shadow_zone_invalid"
		return out, domain.ErrConfiguration
	}
	day, ok := AdmissionCivilDay(in.Now, zone)
	if !ok {
		out.Code = "shadow_date_unsupported"
		return out, domain.ErrConfiguration
	}
	field, ok := domain.Lookup(in.FieldKey)
	if !ok {
		return out, domain.ErrConfiguration
	}
	actual, err := domain.ParseValue(field, in.ActualValue, in.Currency)
	if err != nil || actual.Kind != decision.Value.Kind {
		return out, domain.ErrConfiguration
	}
	out.Field = ComparedField{Decision: decision, Equal: actual.String() == decision.Value.String(), Inventory: inventory}
	out.Field.LegacyObservedMatchesActual = safeFieldComparison(out.Field) && inventory.LegacyResult == actual.String()
	if in.FieldKey != domain.ReimbursementDuplicateWindowDays {
		amount, err := benefit.ParseQuantity(in.Amount)
		if err != nil || amount.IsNegative() {
			return out, domain.ErrConfiguration
		}
		out.ActualPredicate = amount.Cmp(actual.Decimal) > 0
		out.PolicyPredicate = amount.Cmp(decision.Value.Decimal) > 0
	}
	out.Status, out.Code, out.BusinessDate, out.TenantZone, out.RevisionID = "compared", "", day, zone, revision
	return out, nil
}

func (o FinanceComparison) AuditDetail() map[string]any {
	d := map[string]any{
		"policy_shadow_schema_version": 1, "policy_shadow_mode": "shadow",
		"policy_shadow_consumer": o.Request.Consumer, "policy_shadow_field_set": string(o.Request.FieldKey),
		"policy_shadow_actual_origin": "legacy_runtime", "policy_shadow_inventory_mode": "observed_snapshot",
		"policy_shadow_status": o.Status,
	}
	if o.Code != "" {
		d["policy_shadow_code"] = o.Code
	}
	if o.Status != "compared" {
		return d
	}
	d["policy_shadow_revision_id"] = o.RevisionID
	d["policy_shadow_business_date"] = o.BusinessDate
	d["policy_shadow_tenant_zone"] = o.TenantZone
	d["policy_shadow_currency"] = o.Request.Currency
	admissionFieldDetail(d, "finance_field", o.Field)
	if o.Request.FieldKey != domain.ReimbursementDuplicateWindowDays && safeFieldComparison(o.Field) {
		d["policy_shadow_actual_threshold_exceeded"] = o.ActualPredicate
		d["policy_shadow_policy_threshold_exceeded"] = o.PolicyPredicate
		d["policy_shadow_threshold_exceeded_equal"] = o.ActualPredicate == o.PolicyPredicate
	}
	return d
}
