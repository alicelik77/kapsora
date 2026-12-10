package application

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	benefit "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// BatchObservation carries the values actually used by one legacy command. Tx
// belongs to the caller and is already bound to TenantID.
type BatchObservation struct {
	Tx                                   pgx.Tx
	TenantID, BatchID, PayerID           uuid.UUID
	Consumer                             string
	PeriodFrom, Now                      time.Time
	Currency                             string
	InvoiceCount                         int
	Amount                               string
	ActualMinInvoices, ActualMaxInvoices int
	ActualDecisionThreshold              string
	CountPolicyActive                    bool
	ThresholdPolicyActive                bool
}

type BatchObserver interface {
	ObserveBatch(context.Context, BatchObservation) (BatchComparison, error)
}

// BatchComparison is allowlisted evidence about the three batch fields and two
// narrow predicates. It does not establish authorization or command parity.
type BatchComparison struct {
	Request                                          BatchObservation
	Status, Code                                     string
	RevisionID                                       uuid.UUID
	TenantZone, CountDay, CommandDay                 string
	Minimum, Maximum, Threshold                      ComparedField
	FieldsEqual                                      bool
	ActualCountAccepted, PolicyCountAccepted         bool
	ActualThresholdExceeded, PolicyThresholdExceeded bool
}

// CompareBatch is pure after the tenant zone, captured revision, decisions and
// legacy inventory have been supplied. Submit decisions are min/max/threshold;
// decide resolves the threshold alone.
func CompareBatch(in BatchObservation, zone string, revision uuid.UUID, decisions []domain.Decision, inventory []InventoryEntry) (BatchComparison, error) {
	out := BatchComparison{Request: in, Status: "unavailable", Code: "shadow_context_invalid"}
	if in.TenantID == uuid.Nil || in.BatchID == uuid.Nil || in.Now.IsZero() || revision == uuid.Nil ||
		in.Consumer != "batch.submit" && in.Consumer != "batch.decide" ||
		in.CountPolicyActive && in.Consumer != "batch.submit" ||
		in.CountPolicyActive && in.ThresholdPolicyActive {
		return out, domain.ErrConfiguration
	}
	loc, ok := batchLocation(zone)
	if !ok {
		out.Code = "shadow_zone_invalid"
		return out, domain.ErrConfiguration
	}
	command := in.Now.In(loc)
	if !supportedCivil(command) || !supportedCivil(in.Now.UTC()) ||
		in.Consumer == "batch.submit" && !in.CountPolicyActive && (in.PeriodFrom.IsZero() || !supportedCivil(in.PeriodFrom)) {
		out.Code = "shadow_date_unsupported"
		return out, domain.ErrConfiguration
	}
	amount, err := benefit.ParseQuantity(in.Amount)
	if err != nil || amount.IsNegative() {
		return out, domain.ErrConfiguration
	}
	var actualThreshold benefit.Quantity
	if !in.ThresholdPolicyActive {
		actualThreshold, err = benefit.ParseQuantity(in.ActualDecisionThreshold)
		if err != nil || actualThreshold.IsNegative() {
			return out, domain.ErrConfiguration
		}
	}
	if in.Consumer == "batch.submit" && !in.CountPolicyActive {
		expected := 3
		if in.ThresholdPolicyActive {
			expected = 2
		}
		if len(decisions) != expected || len(inventory) != expected || in.InvoiceCount < 0 ||
			decisions[0].Key != domain.BatchMinInvoices || decisions[1].Key != domain.BatchMaxInvoices ||
			inventory[0].Key != domain.BatchMinInvoices || inventory[1].Key != domain.BatchMaxInvoices ||
			decisions[0].Value.Kind != domain.Integer || decisions[1].Value.Kind != domain.Integer ||
			decisions[0].Value.Integer > decisions[1].Value.Integer ||
			in.ActualMinInvoices < 0 || in.ActualMaxInvoices < 0 {
			return out, domain.ErrConfiguration
		}
		out.Minimum = ComparedField{Decision: decisions[0], Equal: decisions[0].Value.Integer == in.ActualMinInvoices, Inventory: inventory[0]}
		out.Maximum = ComparedField{Decision: decisions[1], Equal: decisions[1].Value.Integer == in.ActualMaxInvoices, Inventory: inventory[1]}
		out.Minimum.LegacyObservedMatchesActual = batchObservedMatch(inventory[0], strconv.Itoa(in.ActualMinInvoices))
		out.Maximum.LegacyObservedMatchesActual = batchObservedMatch(inventory[1], strconv.Itoa(in.ActualMaxInvoices))
		out.ActualCountAccepted = in.ActualMinInvoices <= in.InvoiceCount && in.InvoiceCount <= in.ActualMaxInvoices
		out.PolicyCountAccepted = decisions[0].Value.Integer <= in.InvoiceCount && in.InvoiceCount <= decisions[1].Value.Integer
		out.CountDay = civilString(in.PeriodFrom)
		if in.ThresholdPolicyActive {
			out.FieldsEqual = out.Minimum.Equal && out.Maximum.Equal
			out.Status, out.Code, out.RevisionID, out.TenantZone, out.CommandDay = "compared", "", revision, zone, civilString(command)
			return out, nil
		}
	}
	thresholdIndex := 0
	if in.Consumer == "batch.submit" && !in.CountPolicyActive {
		thresholdIndex = 2
	}
	if len(decisions) != thresholdIndex+1 || len(inventory) != thresholdIndex+1 ||
		decisions[thresholdIndex].Key != domain.BatchDecisionThreshold ||
		inventory[thresholdIndex].Key != domain.BatchDecisionThreshold ||
		decisions[thresholdIndex].Value.Kind != domain.Money || decisions[thresholdIndex].Value.Currency != in.Currency {
		return out, domain.ErrConfiguration
	}
	out.Threshold = ComparedField{Decision: decisions[thresholdIndex], Equal: decisions[thresholdIndex].Value.Decimal.Cmp(actualThreshold) == 0, Inventory: inventory[thresholdIndex]}
	out.Threshold.LegacyObservedMatchesActual = batchObservedMatch(inventory[thresholdIndex], actualThreshold.String())
	out.ActualThresholdExceeded = amount.Cmp(actualThreshold) > 0
	out.PolicyThresholdExceeded = amount.Cmp(decisions[thresholdIndex].Value.Decimal) > 0
	out.FieldsEqual = out.Threshold.Equal
	if in.Consumer == "batch.submit" && !in.CountPolicyActive {
		out.FieldsEqual = out.FieldsEqual && out.Minimum.Equal && out.Maximum.Equal
	}
	out.Status, out.Code, out.RevisionID, out.TenantZone, out.CommandDay = "compared", "", revision, zone, civilString(command)
	return out, nil
}

func batchLocation(zone string) (*time.Location, bool) { return admissionLocation(zone) }

func batchObservedMatch(entry InventoryEntry, actual string) bool {
	return safeFieldComparison(ComparedField{Inventory: entry}) && entry.LegacyResult != "" && entry.LegacyResult == actual
}

func (o BatchComparison) AuditDetail() map[string]any {
	consumer := o.Request.Consumer
	if consumer != "batch.submit" && consumer != "batch.decide" {
		consumer = "invalid"
	}
	d := map[string]any{
		"policy_shadow_schema_version": 1,
		"policy_shadow_mode":           "shadow",
		"policy_shadow_consumer":       consumer,
		"policy_shadow_actual_origin":  "legacy_runtime",
		"policy_shadow_inventory_mode": "observed_snapshot",
		"policy_shadow_status":         o.Status,
	}
	if o.Request.CountPolicyActive {
		d["policy_shadow_field_set"] = "batch_decision_threshold"
	} else if o.Request.ThresholdPolicyActive {
		d["policy_shadow_field_set"] = "batch_min_max_invoices"
	}
	if o.Code != "" {
		d["policy_shadow_code"] = o.Code
	}
	if o.Status != "compared" {
		return d
	}
	d["policy_shadow_revision_id"] = o.RevisionID
	d["policy_shadow_tenant_zone"] = o.TenantZone
	d["policy_shadow_command_day"] = o.CommandDay
	d["policy_shadow_currency"] = o.Request.Currency
	if o.Request.PayerID != uuid.Nil {
		d["policy_shadow_payer_id"] = o.Request.PayerID
	}
	if o.Request.Consumer == "batch.submit" && !o.Request.CountPolicyActive {
		d["policy_shadow_count_day"] = o.CountDay
		d["policy_shadow_invoice_count"] = o.Request.InvoiceCount
		admissionFieldDetail(d, "batch_min_invoices", o.Minimum)
		admissionFieldDetail(d, "batch_max_invoices", o.Maximum)
		d["policy_shadow_policy_count_accepted"] = o.PolicyCountAccepted
		if safeFieldComparison(o.Minimum) && safeFieldComparison(o.Maximum) {
			d["policy_shadow_actual_count_accepted"] = o.ActualCountAccepted
			d["policy_shadow_count_acceptance_equal"] = o.ActualCountAccepted == o.PolicyCountAccepted
		}
	}
	if !o.Request.ThresholdPolicyActive {
		admissionFieldDetail(d, "batch_decision_threshold", o.Threshold)
		d["policy_shadow_policy_threshold_exceeded"] = o.PolicyThresholdExceeded
		if safeFieldComparison(o.Threshold) {
			d["policy_shadow_actual_threshold_exceeded"] = o.ActualThresholdExceeded
			d["policy_shadow_threshold_exceeded_equal"] = o.ActualThresholdExceeded == o.PolicyThresholdExceeded
		}
		if safeFieldComparison(o.Threshold) && !o.Request.CountPolicyActive && (o.Request.Consumer == "batch.decide" ||
			safeFieldComparison(o.Minimum) && safeFieldComparison(o.Maximum)) {
			d["policy_shadow_fields_equal"] = o.FieldsEqual
		}
		if safeFieldComparison(o.Threshold) && o.Request.CountPolicyActive {
			d["policy_shadow_threshold_field_equal"] = o.Threshold.Equal
		}
	} else if safeFieldComparison(o.Minimum) && safeFieldComparison(o.Maximum) {
		d["policy_shadow_fields_equal"] = o.FieldsEqual
	}
	return d
}
