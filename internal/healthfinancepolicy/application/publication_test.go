package application

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func TestPublicationCommandValidation(t *testing.T) {
	if _, e := ValidateContent(ContentInput{Key: domain.BatchMinInvoices, Scope: domain.Tenant, Value: "600"}); e != nil {
		t.Fatalf("standalone typed content must allow future paired schedule: %v", e)
	}
	for _, in := range []ContentInput{
		{Key: domain.BackdateDays, Scope: domain.Payer, Value: "3"},
		{Key: domain.ReimbursementDuplicateWindowDays, Scope: domain.Payer, PayerID: uuid.New(), Value: "180"},
		{Key: domain.BackdateDays, Scope: domain.Tenant, Value: "3", Currency: "TRY"},
		{Key: domain.AllocationTolerance, Scope: domain.Tenant, Value: "0.01"},
		{Key: domain.AllocationTolerance, Scope: domain.Tenant, Value: "0.01", Currency: "try"},
	} {
		if _, e := ValidateContent(in); !errors.Is(e, ErrInvalid) {
			t.Fatalf("accepted invalid content %+v: %v", in, e)
		}
	}
	if validDate("0000-01-01") || !validDate("0001-01-01") || validDate("2026-02-30") {
		t.Fatal("civil date guard")
	}
}
