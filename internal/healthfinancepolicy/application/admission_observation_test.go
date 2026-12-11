package application

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func admissionFixture(t *testing.T, admission, now string, zone string, back, future, policyBack, policyFuture int) AdmissionComparison {
	t.Helper()
	a, err := time.Parse(time.RFC3339, admission)
	if err != nil {
		t.Fatal(err)
	}
	n, err := time.Parse(time.RFC3339, now)
	if err != nil {
		t.Fatal(err)
	}
	tenant, revision := uuid.New(), uuid.New()
	decisions := []domain.Decision{
		{Key: domain.BackdateDays, Value: domain.Value{Kind: domain.Integer, Integer: policyBack}, Provenance: domain.Provenance{Origin: "configured", Scope: domain.Tenant}},
		{Key: domain.FutureDays, Value: domain.Value{Kind: domain.Integer, Integer: policyFuture}, Provenance: domain.Provenance{Origin: "configured", Scope: domain.Tenant}},
	}
	inventory := []InventoryEntry{
		{Key: domain.BackdateDays, Status: ValidLegacy, LegacyResult: "3"},
		{Key: domain.FutureDays, Status: ValidLegacy, LegacyResult: "30"},
	}
	got, err := CompareAdmission(AdmissionObservation{TenantID: tenant, StayID: uuid.New(), AdmissionAt: a, Now: n, ActualBackdateDays: back, ActualFutureDays: future}, zone, revision, decisions, inventory)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAdmissionCivilCalendarAndIndependentComparisons(t *testing.T) {
	for _, tc := range []struct {
		name, admission, now, zone                   string
		back, future, policyBack, policyFuture       int
		actual, local, policy, fields, date, outcome bool
	}{
		{"back inclusive UTC", "2026-03-07T23:59:59Z", "2026-03-10T00:00:00Z", "UTC", 3, 30, 3, 30, true, true, true, true, true, true},
		{"back outside UTC", "2026-03-06T23:59:59Z", "2026-03-10T00:00:00Z", "UTC", 3, 30, 3, 30, false, false, false, true, true, true},
		{"future inclusive UTC", "2026-04-09T23:59:59Z", "2026-03-10T00:00:00Z", "UTC", 3, 30, 3, 30, true, true, true, true, true, true},
		{"future outside UTC", "2026-04-10T00:00:00Z", "2026-03-10T00:00:00Z", "UTC", 3, 30, 3, 30, false, false, false, true, true, true},
		{"positive offset date mismatch", "2026-03-06T22:30:00Z", "2026-03-10T00:30:00Z", "Europe/Istanbul", 3, 30, 3, 30, false, true, true, true, false, false},
		{"negative offset date mismatch", "2026-03-07T02:30:00Z", "2026-03-10T23:30:00Z", "America/New_York", 3, 30, 3, 30, true, false, false, true, false, false},
		{"spring calendar day", "2026-03-06T06:00:00Z", "2026-03-09T05:00:00Z", "America/New_York", 3, 0, 3, 0, true, true, true, true, true, true},
		{"fall calendar day", "2026-10-31T04:00:00Z", "2026-11-02T05:00:00Z", "America/New_York", 2, 0, 2, 0, true, true, true, true, true, true},
		{"value changes outcome", "2026-03-08T12:00:00Z", "2026-03-10T12:00:00Z", "UTC", 3, 30, 1, 30, true, true, false, false, true, false},
		{"value mismatch same outcome", "2026-03-10T12:00:00Z", "2026-03-10T12:00:00Z", "UTC", 3, 30, 0, 0, true, true, true, false, true, true},
		{"zero bounds", "2026-03-09T12:00:00Z", "2026-03-10T12:00:00Z", "UTC", 0, 0, 0, 0, false, false, false, true, true, true},
		{"maximum bounds", "2020-01-01T12:00:00Z", "2029-12-29T12:00:00Z", "UTC", 3650, 3650, 3650, 3650, true, true, true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := admissionFixture(t, tc.admission, tc.now, tc.zone, tc.back, tc.future, tc.policyBack, tc.policyFuture)
			if got.ActualAccepted != tc.actual || got.LocalActualAccepted != tc.local || got.PolicyAccepted != tc.policy || got.FieldsEqual != tc.fields || got.DateOutcomeEqual != tc.date || got.OutcomeEqual != tc.outcome {
				t.Fatalf("comparison: actual/local/policy=%v/%v/%v fields/date/outcome=%v/%v/%v", got.ActualAccepted, got.LocalActualAccepted, got.PolicyAccepted, got.FieldsEqual, got.DateOutcomeEqual, got.OutcomeEqual)
			}
		})
	}
}

func TestAdmissionSafeAuditAndUnsupportedContext(t *testing.T) {
	got := admissionFixture(t, "2026-03-07T12:00:00Z", "2026-03-10T12:00:00Z", "UTC", 3, 30, 3, 30)
	got.Backdate.Inventory = InventoryEntry{Key: domain.BackdateDays, Status: UnsupportedRepresentation, Redacted: true, Blocker: true}
	detail := got.AuditDetail()
	if _, ok := detail["policy_shadow_fields_equal"]; ok {
		t.Fatal("unsafe aggregate comparison emitted")
	}
	if _, ok := detail["policy_shadow_backdate_equal"]; ok {
		t.Fatal("unsafe field comparison emitted")
	}
	if len(audit.SanitizeDetail(detail)) != len(detail) {
		t.Fatal("audit sanitizer dropped admission evidence")
	}
	for k := range detail {
		if strings.Contains(k, "actual_backdate") || strings.Contains(k, "actual_future") {
			t.Fatalf("actual scalar leaked through %s", k)
		}
	}
	for _, zone := range []string{"", "Local", "local", "Mars/Nowhere", "+03:00", "Europe/../Istanbul"} {
		if AdmissionZoneSupported(zone) {
			t.Fatalf("accepted unsupported zone %q", zone)
		}
	}
	for _, zone := range []string{"UTC", "Europe/Istanbul", "America/New_York", "CET"} {
		if !AdmissionZoneSupported(zone) {
			t.Fatalf("rejected zone %q", zone)
		}
	}
	if _, ok := AdmissionCivilDay(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), "UTC"); ok {
		t.Fatal("year 10000 accepted")
	}
	if _, ok := AdmissionCivilDay(time.Date(0, 12, 31, 0, 0, 0, 0, time.UTC), "UTC"); ok {
		t.Fatal("year zero accepted")
	}
	if AdmissionDatesSupported(AdmissionObservation{AdmissionAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), Now: time.Now()}, "UTC") {
		t.Fatal("unsupported admission year accepted")
	}
}
