package application

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	healthdomain "github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// AdmissionObservation carries the exact integers used by the legacy gate and its
// captured command instants. Tx is already bound to TenantID by the caller.
type AdmissionObservation struct {
	Tx                 pgx.Tx
	TenantID           uuid.UUID
	StayID             uuid.UUID
	AdmissionAt        time.Time
	Now                time.Time
	ActualBackdateDays int
	ActualFutureDays   int
}

type AdmissionObserver interface {
	ObserveAdmission(context.Context, AdmissionObservation) (AdmissionComparison, error)
}

// AdmissionComparison contains only allowlisted shadow evidence. AuditDetail never
// emits the captured actual legacy integers.
type AdmissionComparison struct {
	Request             AdmissionObservation
	Status              string
	Code                string
	RevisionID          uuid.UUID
	TenantZone          string
	AdmissionDay        string
	CommandDay          string
	LegacyAdmissionDay  string
	LegacyCommandDay    string
	ActualAccepted      bool
	LocalActualAccepted bool
	PolicyAccepted      bool
	Backdate            ComparedField
	Future              ComparedField
	FieldsEqual         bool
	DateOutcomeEqual    bool
	OutcomeEqual        bool
}

// CompareAdmission is pure once a captured zone and both resolved decisions are
// supplied. AdmissionAt and Now remain instants; only their civil days are compared.
func CompareAdmission(in AdmissionObservation, zone string, revision uuid.UUID, decisions []domain.Decision, inventory []InventoryEntry) (AdmissionComparison, error) {
	out := AdmissionComparison{Request: in, Status: "unavailable", Code: "shadow_context_invalid"}
	if in.TenantID == uuid.Nil || in.StayID == uuid.Nil || in.AdmissionAt.IsZero() || in.Now.IsZero() || len(decisions) != 2 || len(inventory) != 2 {
		return out, domain.ErrConfiguration
	}
	loc, ok := admissionLocation(zone)
	if !ok {
		out.Code = "shadow_zone_invalid"
		return out, domain.ErrConfiguration
	}
	admission := in.AdmissionAt.In(loc)
	command := in.Now.In(loc)
	if !supportedCivil(admission) || !supportedCivil(command) || !supportedCivil(in.AdmissionAt.UTC()) || !supportedCivil(in.Now.UTC()) {
		out.Code = "shadow_date_unsupported"
		return out, domain.ErrConfiguration
	}
	if in.ActualBackdateDays < 0 || in.ActualBackdateDays > 3650 || in.ActualFutureDays < 0 || in.ActualFutureDays > 3650 ||
		decisions[0].Key != domain.BackdateDays || decisions[1].Key != domain.FutureDays ||
		decisions[0].Value.Kind != domain.Integer || decisions[1].Value.Kind != domain.Integer ||
		inventory[0].Key != domain.BackdateDays || inventory[1].Key != domain.FutureDays {
		return out, domain.ErrConfiguration
	}
	actual := healthdomain.AdmissionInWindow(in.AdmissionAt, in.Now, in.ActualBackdateDays, in.ActualFutureDays)
	localActual := withinCivil(admission, command, in.ActualBackdateDays, in.ActualFutureDays)
	policy := withinCivil(admission, command, decisions[0].Value.Integer, decisions[1].Value.Integer)
	out.Status, out.Code, out.RevisionID, out.TenantZone = "compared", "", revision, zone
	out.AdmissionDay, out.CommandDay = civilString(admission), civilString(command)
	out.LegacyAdmissionDay, out.LegacyCommandDay = civilString(in.AdmissionAt.UTC()), civilString(in.Now.UTC())
	out.ActualAccepted, out.LocalActualAccepted, out.PolicyAccepted = actual, localActual, policy
	out.Backdate = ComparedField{Decision: decisions[0], Equal: decisions[0].Value.Integer == in.ActualBackdateDays, Inventory: inventory[0]}
	out.Future = ComparedField{Decision: decisions[1], Equal: decisions[1].Value.Integer == in.ActualFutureDays, Inventory: inventory[1]}
	out.Backdate.LegacyObservedMatchesActual = safeObservedMatch(inventory[0], in.ActualBackdateDays)
	out.Future.LegacyObservedMatchesActual = safeObservedMatch(inventory[1], in.ActualFutureDays)
	out.FieldsEqual = out.Backdate.Equal && out.Future.Equal
	out.DateOutcomeEqual = actual == localActual
	out.OutcomeEqual = actual == policy
	return out, nil
}

func safeObservedMatch(e InventoryEntry, actual int) bool {
	return !e.Blocker && !e.Redacted && e.LegacyResult != "" && e.LegacyResult == strconv.Itoa(actual)
}

func supportedCivil(t time.Time) bool { return t.Year() >= 1 && t.Year() <= 9999 }
func civilString(t time.Time) string  { return t.Format("2006-01-02") }

func withinCivil(admission, command time.Time, backdate, future int) bool {
	return healthdomain.AdmissionInCivilWindow(admission, command, backdate, future)
}

func admissionLocation(zone string) (*time.Location, bool) {
	if zone == "" || zone == "Local" || zone == "local" || zone == "Etc/Local" {
		return nil, false
	}
	if zone == "UTC" {
		return time.UTC, true
	}
	if len(zone) > 128 || zone[0] == '/' || zone[0] == '.' {
		return nil, false
	}
	for _, r := range zone {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '/' && r != '_' && r != '-' && r != '+' {
			return nil, false
		}
	}
	for _, part := range strings.Split(zone, "/") {
		if part == "" || part == "." || part == ".." {
			return nil, false
		}
	}
	loc, err := time.LoadLocation(zone)
	return loc, err == nil
}

// AdmissionZoneSupported accepts UTC and resolvable IANA zones only.
func AdmissionZoneSupported(zone string) bool { _, ok := admissionLocation(zone); return ok }

// AdmissionCivilDay returns the selected tenant civil day without exposing an
// unsupported zone or year outside the policy resolver's date range.
func AdmissionCivilDay(instant time.Time, zone string) (string, bool) {
	loc, ok := admissionLocation(zone)
	if !ok || instant.IsZero() {
		return "", false
	}
	day := instant.In(loc)
	if !supportedCivil(day) {
		return "", false
	}
	return civilString(day), true
}

// AdmissionDatesSupported keeps unsupported years out of shadow resolution even
// when the captured tenant has no published head.
func AdmissionDatesSupported(in AdmissionObservation, zone string) bool {
	loc, ok := admissionLocation(zone)
	return ok && supportedCivil(in.AdmissionAt.In(loc)) && supportedCivil(in.Now.In(loc)) &&
		supportedCivil(in.AdmissionAt.UTC()) && supportedCivil(in.Now.UTC())
}

// AuditDetail uses only flat, allowlisted technical provenance. Actual legacy
// scalar settings remain in memory even when a later snapshot looks harmless.
func (o AdmissionComparison) AuditDetail() map[string]any {
	d := map[string]any{
		"policy_shadow_schema_version":      1,
		"policy_shadow_consumer":            "inpatient_stay.create",
		"policy_shadow_mode":                "shadow",
		"policy_shadow_actual_origin":       "legacy_runtime",
		"policy_shadow_legacy_date_basis":   "utc_calendar_day",
		"policy_shadow_proposed_date_basis": "tenant_calendar_day",
		"policy_shadow_inventory_mode":      "observed_snapshot",
		"policy_shadow_status":              o.Status,
	}
	if o.Code != "" {
		d["policy_shadow_code"] = o.Code
	}
	if o.Status != "compared" {
		return d
	}
	d["policy_shadow_revision_id"] = o.RevisionID
	d["policy_shadow_tenant_zone"] = o.TenantZone
	d["policy_shadow_admission_day"] = o.AdmissionDay
	d["policy_shadow_command_day"] = o.CommandDay
	d["policy_shadow_legacy_admission_day"] = o.LegacyAdmissionDay
	d["policy_shadow_legacy_command_day"] = o.LegacyCommandDay
	d["policy_shadow_actual_accepted"] = o.ActualAccepted
	d["policy_shadow_local_actual_accepted"] = o.LocalActualAccepted
	d["policy_shadow_policy_accepted"] = o.PolicyAccepted
	if safeFieldComparison(o.Backdate) && safeFieldComparison(o.Future) {
		d["policy_shadow_fields_equal"] = o.FieldsEqual
	}
	d["policy_shadow_date_outcome_equal"] = o.DateOutcomeEqual
	d["policy_shadow_outcome_equal"] = o.OutcomeEqual
	admissionFieldDetail(d, "backdate", o.Backdate)
	admissionFieldDetail(d, "future", o.Future)
	return d
}

func admissionFieldDetail(d map[string]any, prefix string, f ComparedField) {
	base := "policy_shadow_" + prefix + "_"
	d[base+"value"] = f.Decision.Value.String()
	d[base+"origin"] = f.Decision.Provenance.Origin
	d[base+"scope"] = string(f.Decision.Provenance.Scope)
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
	if f.Inventory.RowVersion > 0 {
		d[base+"legacy_observed_row_version"] = f.Inventory.RowVersion
	}
	if !f.Inventory.CreatedAt.IsZero() {
		d[base+"legacy_observed_created_at"] = f.Inventory.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	if !f.Inventory.UpdatedAt.IsZero() {
		d[base+"legacy_observed_updated_at"] = f.Inventory.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	if !safeFieldComparison(f) {
		return
	}
	d[base+"equal"] = f.Equal
	d[base+"legacy_observed_matches_actual"] = f.LegacyObservedMatchesActual
	if !f.LegacyObservedMatchesActual {
		d[base+"legacy_code"] = "legacy_changed_or_unavailable"
	}
}

func safeFieldComparison(f ComparedField) bool {
	return !f.Inventory.Redacted && !f.Inventory.Blocker && (f.Inventory.Status == Absent || f.Inventory.Status == ValidLegacy)
}
