package domain

import (
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/settings"
	health "github.com/celikbros/kapsora/internal/health/domain"
)

func ids() (uuid.UUID, uuid.UUID, uuid.UUID) { return uuid.New(), uuid.New(), uuid.New() }

func TestRegistryDefaultsAndBounds(t *testing.T) {
	if len(Registry()) != 10 {
		t.Fatal("registry must contain ten fields")
	}
	for _, f := range Registry() {
		currency := ""
		if f.Kind == Money {
			currency = "TRY"
		}
		if _, err := ParseValue(f, f.Default, currency); err != nil {
			t.Fatalf("%s default: %v", f.Key, err)
		}
		if f.Kind != Boolean {
			if _, err := ParseValue(f, f.Minimum, currency); err != nil {
				t.Fatalf("%s minimum: %v", f.Key, err)
			}
			if _, err := ParseValue(f, f.Maximum, currency); err != nil {
				t.Fatalf("%s maximum: %v", f.Key, err)
			}
		}
	}
	f, _ := Lookup(BackdateDays)
	for _, raw := range []string{"+3", " 3", "3.0", "-1", "3651"} {
		if _, err := ParseValue(f, raw, ""); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	f, _ = Lookup(AllocationTolerance)
	if _, err := ParseValue(f, "0.0000001", "TRY"); err == nil {
		t.Fatal("rounded a seventh decimal")
	}
	if _, err := ParseValue(f, "0.01", "try"); err == nil {
		t.Fatal("accepted invalid currency")
	}
	copy := Registry()
	copy[0].Scopes[0] = Tenant
	f, _ = Lookup(BackdateDays)
	if f.Scopes[0] != Payer {
		t.Fatal("mutable registry")
	}
}

func TestDefaultsMatchCurrentConsumers(t *testing.T) {
	b := settings.Defaults()
	want := map[Key]string{
		BackdateDays: strconv.Itoa(health.DefaultBackdateDays), FutureDays: strconv.Itoa(health.DefaultFutureDays),
		AllocationTolerance: b.AllocationTolerance, InvoiceRequiresImage: strconv.FormatBool(b.InvoiceRequiresImage),
		BatchMinInvoices: strconv.Itoa(b.BatchMinInvoices), BatchMaxInvoices: strconv.Itoa(b.BatchMaxInvoices),
		BatchDecisionThreshold: b.BatchDecisionThreshold, SettlementCheckerThreshold: b.SettlementCheckerThreshold,
		ReimbursementDuplicateWindowDays:  strconv.Itoa(b.ReimbursementWindowDays),
		EligibilityHistoricalLookbackDays: "0",
	}
	for key, expected := range want {
		f, ok := Lookup(key)
		if !ok || f.Default != expected {
			t.Errorf("%s default=%q, want %q", key, f.Default, expected)
		}
	}
}

func TestConfiguredValueEqualDefaultRetainsOrigin(t *testing.T) {
	tenant := uuid.New()
	s := Schedule{TenantID: tenant, RevisionID: uuid.New(), Records: []Record{
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BackdateDays, Scope: Tenant, Value: "0", From: "2026-01-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: InvoiceRequiresImage, Scope: Tenant, Value: "true", From: "2026-01-01"},
	}}
	got, err := s.Resolve(Context{TenantID: tenant, BusinessDate: "2026-02-01"}, BackdateDays, FutureDays, InvoiceRequiresImage)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Value.Integer != 0 || got[0].Provenance.Origin != "configured" || got[0].Provenance.ContentVersionID == uuid.Nil {
		t.Fatal(got[0])
	}
	if got[1].Provenance.Origin != "application_default" || got[1].Provenance.ContentVersionID != uuid.Nil || got[1].Provenance.ScheduleRevisionID != s.RevisionID {
		t.Fatal(got[1])
	}
	if !got[2].Value.Boolean || got[2].Provenance.Origin != "configured" {
		t.Fatal(got[2])
	}
	s.Records[1].Value = "false"
	got, err = s.Resolve(Context{TenantID: tenant, BusinessDate: "2026-02-01"}, InvoiceRequiresImage)
	if err != nil || got[0].Value.Boolean {
		t.Fatalf("configured false: %+v %v", got, err)
	}
}

func TestEligibilityLookbackAbsentConfiguredZeroAndPayerEffectiveDate(t *testing.T) {
	tenant, payer, other := ids()
	s := Schedule{TenantID: tenant, RevisionID: uuid.New()}
	ctx := Context{TenantID: tenant, PayerID: payer, BusinessDate: "2026-11-11"}
	got, err := s.Resolve(ctx, EligibilityHistoricalLookbackDays)
	if err != nil || got[0].Value.Integer != 0 || got[0].Provenance.Origin != "application_default" {
		t.Fatalf("absent: %+v %v", got, err)
	}
	s.Records = []Record{
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: EligibilityHistoricalLookbackDays, Scope: Tenant, Value: "0", From: "2026-01-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: EligibilityHistoricalLookbackDays, Scope: Payer, PayerID: payer, Value: "10", From: "2026-11-01", To: "2026-11-11"},
	}
	for _, tc := range []struct {
		payer uuid.UUID
		day   string
		days  int
		scope Scope
	}{
		{payer, "2026-11-10", 10, Payer},
		{payer, "2026-11-11", 0, Tenant},
		{other, "2026-11-10", 0, Tenant},
	} {
		got, err = s.Resolve(Context{TenantID: tenant, PayerID: tc.payer, BusinessDate: tc.day}, EligibilityHistoricalLookbackDays)
		if err != nil || got[0].Value.Integer != tc.days || got[0].Provenance.Scope != tc.scope || got[0].Provenance.Origin != "configured" {
			t.Fatalf("%+v: %+v %v", tc, got, err)
		}
	}
}

func TestTenantPayerBoundariesAndProvenance(t *testing.T) {
	tenant, payer, other := ids()
	s := Schedule{TenantID: tenant, RevisionID: uuid.New(), Records: []Record{
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "40", From: "2026-01-01", To: "2026-07-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "50", From: "2026-07-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Payer, PayerID: payer, Value: "60", From: "2026-01-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: AllocationTolerance, Scope: Payer, PayerID: payer, Currency: "TRY", Value: "0.010000", From: "2026-01-01"},
	}}
	for _, tc := range []struct {
		payer uuid.UUID
		day   string
		want  int
	}{{uuid.Nil, "2025-12-31", 500}, {other, "2026-06-30", 40}, {other, "2026-07-01", 50}, {payer, "2026-07-01", 60}} {
		got, err := s.Resolve(Context{TenantID: tenant, PayerID: tc.payer, BusinessDate: tc.day}, BatchMaxInvoices)
		if err != nil || got[0].Value.Integer != tc.want {
			t.Fatalf("%+v: %v %v", tc, got, err)
		}
		if got[0].Provenance.ScheduleRevisionID != s.RevisionID {
			t.Fatal("missing schedule revision")
		}
	}
	got, err := s.Resolve(Context{TenantID: tenant, PayerID: payer, BusinessDate: "2026-02-01", Currency: "TRY"}, AllocationTolerance)
	if err != nil || got[0].Value.String() != "0.01" || got[0].Value.Currency != "TRY" || got[0].Provenance.Origin != "configured" {
		t.Fatalf("money: %+v %v", got, err)
	}
	got, err = s.Resolve(Context{TenantID: tenant, PayerID: payer, BusinessDate: "2026-02-01", Currency: "USD"}, AllocationTolerance)
	if err != nil || got[0].Provenance.Origin != "application_default" || got[0].Provenance.ContentVersionID != uuid.Nil {
		t.Fatalf("default: %+v %v", got, err)
	}
	if _, err := s.Resolve(Context{TenantID: other, BusinessDate: "2026-02-01"}, BatchMaxInvoices); err == nil {
		t.Fatal("cross tenant")
	}
}

func TestOverlapsAndInvalidRecords(t *testing.T) {
	tenant, payer, _ := ids()
	base := Record{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "500", From: "2026-01-01", To: "2026-07-01"}
	s := Schedule{TenantID: tenant, RevisionID: uuid.New(), Records: []Record{base}}
	bad := []Record{
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "200", From: "2026-06-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "200", From: "2026-01-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "200", From: "2026-02-30"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "200", From: "2026-07-01", To: "2026-07-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Payer, PayerID: uuid.Nil, Value: "200", From: "2026-07-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: "program", Value: "200", From: "2026-07-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, ServiceID: payer, Value: "200", From: "2026-07-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, CategoryPath: "a.b", Value: "200", From: "2026-07-01"},
		{TenantID: payer, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "200", From: "2026-07-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "6000", From: "2026-07-01"},
	}
	for i, r := range bad {
		test := s
		test.Records = []Record{base, r}
		if err := test.Validate(); err == nil {
			t.Errorf("bad case %d accepted", i)
		}
	}
	s.Records = append(s.Records, Record{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Tenant, Value: "200", From: "2026-07-01"})
	if err := s.Validate(); err != nil {
		t.Fatalf("touching intervals: %v", err)
	}
	if _, err := s.Resolve(Context{TenantID: tenant, BusinessDate: "2026-02-30"}, BatchMaxInvoices); err == nil {
		t.Fatal("invalid business day")
	}
	s.Records[0].To = ""
	if err := s.Validate(); err == nil {
		t.Fatal("open interval overlap")
	}
}

func TestDependentPairAcrossScopeAndBoundary(t *testing.T) {
	tenant, payer, _ := ids()
	s := Schedule{TenantID: tenant, RevisionID: uuid.New(), Records: []Record{
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMinInvoices, Scope: Tenant, Value: "100", From: "2026-01-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMaxInvoices, Scope: Payer, PayerID: payer, Value: "80", From: "2026-03-01"},
	}}
	if err := s.Validate(); err == nil {
		t.Fatal("missed inherited payer conflict")
	}
	s.Records[1].Value = "120"
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Records = append(s.Records, Record{TenantID: tenant, ContentVersionID: uuid.New(), Key: BatchMinInvoices, Scope: Payer, PayerID: payer, Value: "130", From: "2026-04-01"})
	if err := s.Validate(); err == nil {
		t.Fatal("missed later boundary conflict")
	}
}
