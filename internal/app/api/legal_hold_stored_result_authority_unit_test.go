package api

import (
	"testing"
	"time"
)

func TestSamePersistedHoldTimeUsesPGXMicrosecondTick(t *testing.T) {
	response := time.Date(2026, time.October, 16, 8, 9, 10, 123456789, time.UTC)
	persisted := response.Truncate(time.Microsecond)
	if !samePersistedHoldTime(response, persisted) {
		t.Fatal("same PostgreSQL microsecond tick was rejected")
	}
	if samePersistedHoldTime(response, persisted.Add(-time.Microsecond)) ||
		samePersistedHoldTime(response, persisted.Add(time.Microsecond)) {
		t.Fatal("adjacent PostgreSQL microsecond tick was accepted")
	}
}
