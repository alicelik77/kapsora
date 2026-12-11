package domain

import (
	"errors"
	"time"
)

var ErrStayBillingDate = errors.New("health: billable service date is outside the stay")

// InclusiveCivilDays counts named civil dates in a configured IANA zone. It never
// divides elapsed hours, so a short overnight stay and a DST transition are stable.
func InclusiveCivilDays(startDate, endDate string) (int, error) {
	start, err := time.Parse("2006-01-02", startDate)
	if err != nil || start.Format("2006-01-02") != startDate {
		return 0, ErrStayBillingDate
	}
	end, err := time.Parse("2006-01-02", endDate)
	if err != nil || end.Format("2006-01-02") != endDate || end.Before(start) {
		return 0, ErrStayBillingDate
	}
	days := int(end.Sub(start).Hours()/24) + 1
	if days < 1 || days > 36500 {
		return 0, ErrStayBillingDate
	}
	return days, nil
}

func StayCivilDate(at time.Time, zone string) (string, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return "", ErrStayBillingDate
	}
	return at.In(loc).Format("2006-01-02"), nil
}

func ValidateStayBillableDates(startDate, endDate string, admissionAt, dischargeAt time.Time, zone string) (int, error) {
	days, err := InclusiveCivilDays(startDate, endDate)
	if err != nil {
		return 0, err
	}
	admissionDay, err := StayCivilDate(admissionAt, zone)
	if err != nil {
		return 0, err
	}
	dischargeDay, err := StayCivilDate(dischargeAt, zone)
	if err != nil {
		return 0, err
	}
	if startDate < admissionDay || endDate > dischargeDay {
		return 0, ErrStayBillingDate
	}
	return days, nil
}
