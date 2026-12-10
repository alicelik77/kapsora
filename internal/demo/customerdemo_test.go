package demo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestCustomerDemoProfileRequiresExplicitBoundedDemoScope(t *testing.T) {
	p := customerDemoProfile{
		TenantCode: "DEMO_A", ProgramID: uuid.New(), ProgramCode: "PILOT", PlanID: uuid.New(), PlanCode: "PILOT_PLAN",
		ProgramType: "INSURANCE_ASSISTANCE", OriginalProgramName: "Pilot draft", DemoProgramName: "Pilot DEMO",
		OriginalPlanName: "Plan draft", DemoPlanName: "Plan DEMO",
		PayerID: uuid.New(), SponsorID: uuid.New(), ProviderOrganizationCode: "DEMO_HOSPITAL",
		ServiceCode: "PILOT_DEMO_DAY", EntitlementCode: "PILOT_DEMO_DAY", ContractCode: "PILOT_DEMO_CONTRACT",
		ValidFrom: "2026-10-01", ValidTo: "2027-01-31", InitialDays: "20", PriceTRY: "1000",
		Notes: "DEMO / Temsili allowance and tariff",
	}
	read := func() error {
		t.Helper()
		path := filepath.Join(t.TempDir(), "profile.json")
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		_, _, _, err = readCustomerDemoProfile(path)
		return err
	}
	if err := read(); err != nil {
		t.Fatal(err)
	}
	p.TenantCode = "LIVE"
	if err := read(); err == nil {
		t.Fatal("non-demo tenant accepted")
	}
	p.TenantCode = "DEMO_A"
	p.ValidTo = p.ValidFrom
	if err := read(); err == nil {
		t.Fatal("empty validity interval accepted")
	}
	p.ValidTo = "2027-01-31"
	p.PriceTRY = "0"
	if err := read(); err == nil {
		t.Fatal("zero price accepted")
	}
	p.PriceTRY = "1000"
	p.Notes = "external bank right"
	if err := read(); err == nil {
		t.Fatal("unmarked external right accepted")
	}
}
