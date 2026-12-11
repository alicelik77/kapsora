package domain

import (
	"testing"
	"time"
)

func TestAdmissionInCivilWindowInclusiveAndSupportedBounds(t *testing.T) {
	date := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }
	for _, tc := range []struct {
		name      string
		admission time.Time
		command   time.Time
		back      int
		future    int
		want      bool
	}{
		{"earliest inclusive", date(2026, 3, 7), date(2026, 3, 10), 3, 2, true},
		{"latest inclusive", date(2026, 3, 12), date(2026, 3, 10), 3, 2, true},
		{"before", date(2026, 3, 6), date(2026, 3, 10), 3, 2, false},
		{"after", date(2026, 3, 13), date(2026, 3, 10), 3, 2, false},
		{"lower year saturates", date(1, 1, 1), date(1, 1, 2), 3, 0, true},
		{"first civil day at midnight", time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), date(1, 1, 1), 0, 0, true},
		{"upper year saturates", date(9999, 12, 31), date(9999, 12, 30), 0, 3, true},
		{"unsupported admission", date(10000, 1, 1), date(9999, 12, 30), 0, 3, false},
		{"unsupported command", date(1, 1, 1), date(0, 12, 31), 3, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := AdmissionInCivilWindow(tc.admission, tc.command, tc.back, tc.future); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
