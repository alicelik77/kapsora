package domain

import (
	"testing"
	"time"
)

func TestInclusiveCivilDaysAcrossBoundaries(t *testing.T) {
	for _, tc := range []struct {
		start, end string
		want       int
	}{
		{"2026-11-11", "2026-11-11", 1},
		{"2026-11-11", "2026-11-12", 2},
		{"2026-12-31", "2027-01-01", 2},
		{"2026-02-28", "2026-03-01", 2},
	} {
		got, err := InclusiveCivilDays(tc.start, tc.end)
		if err != nil || got != tc.want {
			t.Fatalf("%s..%s = %d, %v", tc.start, tc.end, got, err)
		}
	}
	if _, err := InclusiveCivilDays("2026-03-02", "2026-03-01"); err == nil {
		t.Fatal("reversed dates accepted")
	}
	if _, err := InclusiveCivilDays("2026-02-30", "2026-03-01"); err == nil {
		t.Fatal("invalid date accepted")
	}
}

func TestStayCivilDaysDoNotUseElapsedHours(t *testing.T) {
	admission := time.Date(2026, 11, 11, 23, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	discharge := time.Date(2026, 11, 12, 1, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	got, err := ValidateStayBillableDates("2026-11-11", "2026-11-12", admission, discharge, "Europe/Istanbul")
	if err != nil || got != 2 {
		t.Fatalf("overnight days = %d, %v", got, err)
	}
	springIn := time.Date(2026, 3, 28, 22, 0, 0, 0, time.UTC)
	springOut := time.Date(2026, 3, 30, 0, 0, 0, 0, time.UTC)
	got, err = ValidateStayBillableDates("2026-03-28", "2026-03-30", springIn, springOut, "Europe/Berlin")
	if err != nil || got != 3 {
		t.Fatalf("DST days = %d, %v", got, err)
	}
}
