package application

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func find(items []InventoryEntry, key domain.Key) InventoryEntry {
	for _, item := range items {
		if item.Key == key {
			return item
		}
	}
	panic("missing inventory key")
}

func TestInventoryLegacyScalarParityAndDefaults(t *testing.T) {
	tenant := uuid.New()
	rows := []RawSetting{
		{TenantID: tenant, Key: string(domain.BackdateDays), ValueJSON: []byte(`"0000000000000000000003"`), RowVersion: 2},
		{TenantID: tenant, Key: string(domain.InvoiceRequiresImage), ValueJSON: []byte(`"0"`)},
		{TenantID: tenant, Key: string(domain.BatchMinInvoices), ValueJSON: []byte(`" +02 "`)},
		{TenantID: tenant, Key: string(domain.BatchMaxInvoices), ValueJSON: []byte(`500`)},
		{TenantID: tenant, Key: string(domain.AllocationTolerance), ValueJSON: []byte(`" 0.010000 "`)},
		{TenantID: tenant, Key: string(domain.BatchDecisionThreshold), ValueJSON: []byte(`100000.000000`)},
	}
	got, err := Inventory(tenant, "TRY", rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []domain.Key{domain.BackdateDays, domain.InvoiceRequiresImage, domain.BatchMinInvoices, domain.BatchMaxInvoices, domain.AllocationTolerance, domain.BatchDecisionThreshold} {
		e := find(got, key)
		if e.Status != ValidLegacy || !e.Parity || e.Blocker {
			t.Errorf("%s: %+v", key, e)
		}
	}
	if e := find(got, domain.BackdateDays); e.Normalized != "3" || e.RowVersion != 2 {
		t.Fatal(e)
	}
	if e := find(got, domain.InvoiceRequiresImage); e.Normalized != "false" {
		t.Fatal(e)
	}
	if e := find(got, domain.BatchMinInvoices); e.Normalized != "2" {
		t.Fatal(e)
	}
	if e := find(got, domain.AllocationTolerance); e.Normalized != "0.01" || e.Currency != "TRY" {
		t.Fatal(e)
	}
	if e := find(got, domain.FutureDays); e.Status != Absent || e.Origin != "application_default" || e.Normalized != "30" || !e.Parity {
		t.Fatal(e)
	}
}

func TestInventoryInvalidUnsupportedSensitiveAndNull(t *testing.T) {
	tenant := uuid.New()
	for _, tc := range []struct {
		raw    string
		status InventoryStatus
		legacy string
	}{
		{`"6000"`, InvalidValue, "500"},
		{`{"value":500}`, UnsupportedRepresentation, "500"},
		{`[500]`, UnsupportedRepresentation, "500"},
		{`null`, InvalidValue, ""},
	} {
		got, err := Inventory(tenant, "TRY", []RawSetting{{TenantID: tenant, Key: string(domain.BatchMaxInvoices), ValueJSON: []byte(tc.raw)}})
		if err != nil {
			t.Fatal(err)
		}
		e := find(got, domain.BatchMaxInvoices)
		if e.Status != tc.status || !e.Blocker || e.LegacyResult != tc.legacy || e.Normalized != "" {
			t.Errorf("%s: %+v", tc.raw, e)
		}
		if tc.raw == `null` && (find(got, domain.AllocationTolerance).Parity || find(got, domain.AllocationTolerance).LegacyResult != "") {
			t.Fatal("null must block billing loader")
		}
	}
	secret := "VERY-SECRET-SETTING-VALUE"
	got, err := Inventory(tenant, "TRY", []RawSetting{{TenantID: tenant, Key: string(domain.InvoiceRequiresImage), ValueJSON: []byte(`"` + secret + `"`), IsSensitive: true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		if strings.Contains(e.Normalized+e.LegacyResult, secret) {
			t.Fatal("sensitive value escaped")
		}
		if strings.HasPrefix(string(e.Key), "billing.") && (!e.Blocker || e.Parity) {
			t.Fatalf("hidden billing value asserted parity: %+v", e)
		}
	}
}

func TestInventoryPairConflictAndInputGuards(t *testing.T) {
	tenant := uuid.New()
	rows := []RawSetting{
		{TenantID: tenant, Key: string(domain.BatchMinInvoices), ValueJSON: []byte(`400`)},
		{TenantID: tenant, Key: string(domain.BatchMaxInvoices), ValueJSON: []byte(`300`)},
	}
	got, err := Inventory(tenant, "TRY", rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []domain.Key{domain.BatchMinInvoices, domain.BatchMaxInvoices} {
		e := find(got, key)
		if e.Status != ValidLegacy || e.Parity || !e.Blocker || e.LegacyResult != "1" && e.LegacyResult != "500" {
			t.Fatal(e)
		}
	}
	if _, err := Inventory(tenant, "", nil); err == nil {
		t.Fatal("missing currency")
	}
	if _, err := Inventory(tenant, "TRY", append(rows, rows[0])); err == nil {
		t.Fatal("duplicate key")
	}
	rows[0].TenantID = uuid.New()
	if _, err := Inventory(tenant, "TRY", rows); err == nil {
		t.Fatal("cross-tenant row")
	}
}

func TestPreviewUsesCore(t *testing.T) {
	tenant := uuid.New()
	schedule := domain.Schedule{TenantID: tenant, RevisionID: uuid.New()}
	got, err := Preview(schedule, domain.Context{TenantID: tenant, BusinessDate: "2026-02-01"}, domain.BackdateDays)
	if err != nil || got[0].Value.Integer != 3 || got[0].Provenance.ScheduleRevisionID != schedule.RevisionID {
		t.Fatalf("%+v %v", got, err)
	}
}
