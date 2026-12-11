package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/health/domain"
)

// The issue date is a calendar day and is compared with the calendar day of Now in Now's own
// zone. At 21:30 UTC on 10 December it is already 11 December in Istanbul.
func TestReportIssueDateIsComparedWithTodayOfTheGivenZone(t *testing.T) {
	istanbul, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, time.December, 10, 21, 30, 0, 0, time.UTC)
	day := func(d int) *time.Time {
		v := time.Date(2026, time.December, d, 0, 0, 0, 0, time.UTC)
		return &v
	}
	validTo := time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC)
	issuedRefused := func(issued *time.Time, now time.Time) bool {
		err := domain.ValidateNewReport(domain.NewReport{
			ReportType: "PHYSIOTHERAPY", IssuedAt: issued, ValidFrom: issued, ValidTo: &validTo, Now: now,
		})
		if err == nil {
			return false
		}
		var ve *domain.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, f := range ve.Fields {
			if f.Field == "issuedAt" {
				return f.Code == "RANGE"
			}
		}
		t.Fatalf("refused for another field: %v", err)
		return false
	}
	if issuedRefused(day(11), at.In(istanbul)) {
		t.Error("Istanbul: 2026-12-11 refused at 00:30 Istanbul time")
	}
	if !issuedRefused(day(12), at.In(istanbul)) {
		t.Error("Istanbul: 2026-12-12 accepted at 00:30 Istanbul time")
	}
	if !issuedRefused(day(11), at.In(time.UTC)) {
		t.Error("UTC: 2026-12-11 accepted at 21:30 UTC on 2026-12-10")
	}
	if issuedRefused(day(10), at.In(time.UTC)) {
		t.Error("UTC: 2026-12-10 refused on 2026-12-10")
	}
}
