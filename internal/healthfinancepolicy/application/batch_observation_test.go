package application

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func TestCompareBatchActiveSubmitThresholdOnly(t *testing.T) {
	in := batchTestInput()
	decisions, inventory := batchTestResolved(t, in, "UTC")
	in.CountPolicyActive = true
	in.ActualMinInvoices, in.ActualMaxInvoices = 0, 0
	got, err := CompareBatch(in, "UTC", uuid.New(), decisions[2:], inventory[2:])
	if err != nil {
		t.Fatal(err)
	}
	detail := got.AuditDetail()
	if detail["policy_shadow_consumer"] != "batch.submit" || detail["policy_shadow_field_set"] != "batch_decision_threshold" ||
		detail["policy_shadow_threshold_field_equal"] != true || detail["policy_shadow_actual_origin"] != "legacy_runtime" {
		t.Fatalf("threshold shadow: %v", detail)
	}
	for key := range detail {
		if strings.Contains(key, "count") || strings.Contains(key, "min_invoices") || strings.Contains(key, "max_invoices") || key == "policy_shadow_fields_equal" {
			t.Fatalf("count/aggregate claim %s in %v", key, detail)
		}
	}
	in.Consumer = "batch.decide"
	if _, err := CompareBatch(in, "UTC", uuid.New(), decisions[2:], inventory[2:]); err == nil {
		t.Fatal("active count mode accepted for decide")
	}
}

func batchTestInput() BatchObservation {
	return BatchObservation{TenantID: uuid.New(), BatchID: uuid.New(), Consumer: "batch.submit",
		PeriodFrom: time.Date(2026, 3, 1, 0, 0, 0, 0, time.FixedZone("source", -6*3600)),
		Now:        time.Date(2026, 3, 18, 22, 30, 0, 0, time.UTC), Currency: "TRY",
		InvoiceCount: 1, Amount: "100000", ActualMinInvoices: 1, ActualMaxInvoices: 500,
		ActualDecisionThreshold: "100000"}
}

func batchTestResolved(t *testing.T, in BatchObservation, zone string) ([]domain.Decision, []InventoryEntry) {
	t.Helper()
	revision := uuid.New()
	s := domain.Schedule{TenantID: in.TenantID, RevisionID: revision}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	base := domain.Context{TenantID: in.TenantID, Currency: in.Currency}
	var decisions []domain.Decision
	if in.Consumer == "batch.submit" {
		base.BusinessDate = in.PeriodFrom.Format(time.DateOnly)
		pair, err := s.Resolve(base, domain.BatchMinInvoices, domain.BatchMaxInvoices)
		if err != nil {
			t.Fatal(err)
		}
		decisions = append(decisions, pair...)
	}
	base.BusinessDate = in.Now.In(loc).Format(time.DateOnly)
	threshold, err := s.Resolve(base, domain.BatchDecisionThreshold)
	if err != nil {
		t.Fatal(err)
	}
	decisions = append(decisions, threshold...)
	all, err := Inventory(in.TenantID, in.Currency, nil)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[domain.Key]InventoryEntry{}
	for _, entry := range all {
		byKey[entry.Key] = entry
	}
	var inventory []InventoryEntry
	for _, decision := range decisions {
		inventory = append(inventory, byKey[decision.Key])
	}
	return decisions, inventory
}

func TestCompareBatchCivilDatesAndPredicates(t *testing.T) {
	in := batchTestInput()
	decisions, inventory := batchTestResolved(t, in, "Asia/Tokyo")
	for _, tc := range []struct {
		count                   int
		amount                  string
		countAccepted, exceeded bool
	}{
		{1, "99999.999", true, false}, {500, "100000", true, false},
		{0, "100000.001", false, true}, {501, "100001", false, true},
	} {
		in.InvoiceCount, in.Amount = tc.count, tc.amount
		got, err := CompareBatch(in, "Asia/Tokyo", uuid.New(), decisions, inventory)
		if err != nil {
			t.Fatal(err)
		}
		if got.CountDay != "2026-03-01" || got.CommandDay != "2026-03-19" ||
			got.PolicyCountAccepted != tc.countAccepted || got.PolicyThresholdExceeded != tc.exceeded {
			t.Fatalf("comparison %+v", got)
		}
	}
}

func TestCompareBatchDecideOmitsCountEvidenceAndActualSettings(t *testing.T) {
	in := batchTestInput()
	in.Consumer, in.Amount = "batch.decide", "99999"
	decisions, inventory := batchTestResolved(t, in, "UTC")
	got, err := CompareBatch(in, "UTC", uuid.New(), decisions, inventory)
	if err != nil {
		t.Fatal(err)
	}
	detail := got.AuditDetail()
	for _, key := range []string{"policy_shadow_count_day", "policy_shadow_policy_count_accepted", "policy_shadow_batch_min_invoices_value", "policy_shadow_batch_max_invoices_value", "policy_shadow_actual_min_invoices", "policy_shadow_actual_decision_threshold"} {
		if _, exists := detail[key]; exists {
			t.Fatalf("decide or actual setting leaked %s", key)
		}
	}
	if detail["policy_shadow_policy_threshold_exceeded"] != false {
		t.Fatal(detail)
	}
}

func TestCompareBatchBlockedInventoryOmitsParity(t *testing.T) {
	in := batchTestInput()
	decisions, inventory := batchTestResolved(t, in, "UTC")
	inventory[1].Blocker, inventory[1].Redacted = true, true
	got, err := CompareBatch(in, "UTC", uuid.New(), decisions, inventory)
	if err != nil {
		t.Fatal(err)
	}
	detail := got.AuditDetail()
	for _, key := range []string{"policy_shadow_fields_equal", "policy_shadow_count_acceptance_equal", "policy_shadow_batch_max_invoices_equal", "policy_shadow_batch_max_invoices_legacy_observed_matches_actual"} {
		if _, exists := detail[key]; exists {
			t.Fatalf("unsafe parity leaked %s", key)
		}
	}
	if detail["policy_shadow_policy_count_accepted"] != true {
		t.Fatal(detail)
	}
}

func TestCompareBatchRejectsInvalidContextAndZone(t *testing.T) {
	in := batchTestInput()
	decisions, inventory := batchTestResolved(t, in, "UTC")
	for _, consumer := range []string{"", "batch.other"} {
		in.Consumer = consumer
		if _, err := CompareBatch(in, "UTC", uuid.New(), decisions, inventory); err == nil {
			t.Fatal("accepted consumer", consumer)
		}
	}
	in.Consumer = "batch.submit"
	got, err := CompareBatch(in, "Local", uuid.New(), decisions, inventory)
	if err == nil || got.Code != "shadow_zone_invalid" {
		t.Fatalf("zone %+v %v", got, err)
	}
	in.PeriodFrom = time.Time{}
	got, err = CompareBatch(in, "UTC", uuid.New(), decisions, inventory)
	if err == nil || got.Code != "shadow_date_unsupported" {
		t.Fatalf("date %+v %v", got, err)
	}
}

func TestCompareBatchUTCOffsetsAndDST(t *testing.T) {
	for _, tc := range []struct {
		zone string
		now  time.Time
		want string
	}{
		{"UTC", time.Date(2026, 3, 18, 22, 30, 0, 0, time.UTC), "2026-03-18"},
		{"Asia/Tokyo", time.Date(2026, 3, 18, 22, 30, 0, 0, time.UTC), "2026-03-19"},
		{"America/Los_Angeles", time.Date(2026, 3, 18, 22, 30, 0, 0, time.UTC), "2026-03-18"},
		{"America/Los_Angeles", time.Date(2026, 3, 9, 6, 30, 0, 0, time.UTC), "2026-03-08"},
		{"America/Los_Angeles", time.Date(2026, 3, 8, 9, 30, 0, 0, time.UTC), "2026-03-08"},
		{"America/Los_Angeles", time.Date(2026, 3, 8, 10, 30, 0, 0, time.UTC), "2026-03-08"},
		{"America/Los_Angeles", time.Date(2026, 3, 9, 7, 30, 0, 0, time.UTC), "2026-03-09"},
	} {
		in := batchTestInput()
		in.Now = tc.now
		decisions, inventory := batchTestResolved(t, in, tc.zone)
		got, err := CompareBatch(in, tc.zone, uuid.New(), decisions, inventory)
		if err != nil || got.CommandDay != tc.want || got.CountDay != "2026-03-01" {
			t.Fatalf("%s %s: %+v %v", tc.zone, tc.now, got, err)
		}
	}
}

func TestBatchInheritedPairValidation(t *testing.T) {
	tenant, revision := uuid.New(), uuid.New()
	s := domain.Schedule{TenantID: tenant, RevisionID: revision, Records: []domain.Record{
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: domain.BatchMinInvoices, Scope: domain.Tenant, Value: "100", From: "2026-03-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: domain.BatchMaxInvoices, Scope: domain.Tenant, Value: "80", From: "2026-03-01"},
	}}
	if _, err := s.Resolve(domain.Context{TenantID: tenant, BusinessDate: "2026-03-17", Currency: "TRY"}, domain.BatchMinInvoices, domain.BatchMaxInvoices); err == nil {
		t.Fatal("accepted impossible inherited pair")
	}
}
