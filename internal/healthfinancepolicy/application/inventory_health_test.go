package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func TestInventoryHealthWindowsCurrencyFreeAndGroupedUnknown(t *testing.T) {
	tenant := uuid.New()
	got, err := InventoryHealthWindows(tenant, []RawSetting{{TenantID: tenant, Key: string(domain.BackdateDays), ValueJSON: []byte(`"0003"`)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Normalized != "3" || got[0].LegacyResult != "3" || got[1].Normalized != "30" || got[1].Currency != "" {
		t.Fatalf("health inventory: %+v", got)
	}
	got, err = InventoryHealthWindows(tenant, []RawSetting{{TenantID: tenant, Key: string(domain.BackdateDays), ValueJSON: []byte(`"secret"`), IsSensitive: true}})
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Blocker || !got[1].Blocker || got[0].LegacyResult != "" || got[1].LegacyResult != "" {
		t.Fatalf("grouped hidden source: %+v", got)
	}
	got, err = InventoryHealthWindows(tenant, []RawSetting{{TenantID: tenant, Key: string(domain.FutureDays), ValueJSON: []byte(`null`)}})
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Blocker || !got[1].Blocker {
		t.Fatalf("grouped null source: %+v", got)
	}
	if _, err := InventoryHealthWindows(tenant, []RawSetting{{TenantID: tenant, Key: string(domain.AllocationTolerance), ValueJSON: []byte(`0`)}}); err == nil {
		t.Fatal("unselected field accepted")
	}
}
