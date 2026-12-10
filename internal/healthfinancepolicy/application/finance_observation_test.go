package application_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func TestFinanceShadowDaysUsesNoCurrencyAndKeepsLegacyValuePrivate(t *testing.T) {
	tenant := uuid.New()
	entry, err := application.InventoryFinanceField(tenant, domain.ReimbursementDuplicateWindowDays, "", nil)
	if err != nil || entry.LegacyResult != "180" {
		t.Fatalf("days inventory %+v %v", entry, err)
	}
	field, _ := domain.Lookup(domain.ReimbursementDuplicateWindowDays)
	value, err := domain.ParseValue(field, "90", "")
	if err != nil {
		t.Fatal(err)
	}
	in := application.FinanceObservation{TenantID: tenant, ResourceID: uuid.New(), Consumer: "reimbursement.submit",
		FieldKey: domain.ReimbursementDuplicateWindowDays, Now: time.Date(2026, 3, 20, 9, 0, 0, 0, time.UTC), ActualValue: "180"}
	compared, err := application.CompareFinance(in, "Europe/Istanbul", uuid.New(), domain.Decision{Key: in.FieldKey, Value: value}, entry)
	if err != nil || compared.Status != "compared" || compared.BusinessDate != "2026-03-20" || compared.Field.Equal {
		t.Fatalf("comparison %+v %v", compared, err)
	}
	detail := compared.AuditDetail()
	if _, exists := detail["policy_shadow_actual_value"]; exists {
		t.Fatalf("legacy value leaked: %v", detail)
	}
	if detail["policy_shadow_finance_field_equal"] != false {
		t.Fatalf("missing inequality: %v", detail)
	}
	entry.Redacted = true
	compared.Field.Inventory = entry
	detail = compared.AuditDetail()
	if _, exists := detail["policy_shadow_finance_field_equal"]; exists {
		t.Fatalf("sensitive equality leaked: %v", detail)
	}
}

func TestFinanceShadowRejectsWrongConsumerFieldPair(t *testing.T) {
	in := application.FinanceObservation{Consumer: "settlement.approve", FieldKey: domain.ReimbursementDuplicateWindowDays, Currency: "TRY", Amount: "1"}
	if application.FinanceObservationValid(in) {
		t.Fatal("accepted mismatched consumer and field")
	}
}
