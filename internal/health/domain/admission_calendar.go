package domain

import "time"

// AdmissionInCivilWindow compares the calendar dates already converted into the
// selected tenant zone. It uses date arithmetic rather than elapsed hours, so DST
// transitions do not shorten or extend the permitted window.
func AdmissionInCivilWindow(admission, command time.Time, backdate, future int) bool {
	if admission.Year() < 1 || admission.Year() > 9999 ||
		command.Year() < 1 || command.Year() > 9999 || backdate < 0 || future < 0 ||
		backdate > MaxWindowDays || future > MaxWindowDays {
		return false
	}
	a := time.Date(admission.Year(), admission.Month(), admission.Day(), 0, 0, 0, 0, time.UTC)
	c := time.Date(command.Year(), command.Month(), command.Day(), 0, 0, 0, 0, time.UTC)
	early := c.AddDate(0, 0, -backdate)
	late := c.AddDate(0, 0, future)
	return (early.Year() < 1 || !a.Before(early)) && (late.Year() > 9999 || !a.After(late))
}
