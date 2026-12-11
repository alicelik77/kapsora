package identity

import (
	"testing"
	"time"
)

func TestTenantLocationReadsTheTenantZoneAndFallsBackToUTC(t *testing.T) {
	at := time.Date(2026, time.December, 10, 21, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		zone, wantDay string
	}{
		{"Europe/Istanbul", "2026-12-11"},
		{"UTC", "2026-12-10"},
		{"", "2026-12-10"},
		{"Not/AZone", "2026-12-10"},
	} {
		loc := RequestContext{TimeZone: tc.zone}.TenantLocation()
		if got := at.In(loc).Format(time.DateOnly); got != tc.wantDay {
			t.Errorf("zone %q: day = %s, want %s", tc.zone, got, tc.wantDay)
		}
	}
}
