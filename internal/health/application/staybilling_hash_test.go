package application

import (
	"testing"

	"github.com/google/uuid"
)

func TestStayBillingHashUsesCanonicalEvidenceValues(t *testing.T) {
	stay, service, profile, auth := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	firstDebit, secondDebit := "1", "1"
	firstAuth, secondAuth := auth, auth
	makeHash := func(debit *string, authorization *uuid.UUID) string {
		return stayBillingHash(stay, service, profile, 2, "INCLUSIVE_CIVIL_DAYS", "Europe/Istanbul",
			"2026-06-07", "2026-06-08", "2", debit, authorization, 7, true)
	}
	a, b := makeHash(&firstDebit, &firstAuth), makeHash(&secondDebit, &secondAuth)
	if a != b {
		t.Fatalf("equal evidence hashes differ: %s %s", a, b)
	}
	changedDebit := "2"
	if a == makeHash(&changedDebit, &auth) {
		t.Fatal("debit did not affect hash")
	}
	otherAuth := uuid.New()
	if a == makeHash(&firstDebit, &otherAuth) {
		t.Fatal("authorization did not affect hash")
	}
}
