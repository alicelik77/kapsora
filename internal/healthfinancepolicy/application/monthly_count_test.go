package application

import (
	"errors"
	"testing"
)

func monthlyTestDefinition(waive string) MonthlyCountException {
	return MonthlyCountException{DefinitionVersion: MonthlyCountDefinitionVersion, DateBasis: "INVOICE_DATE",
		Cohort: "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY", PopulationGrouping: "NONE",
		Statuses:  []string{"SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED", "REJECTED", "SETTLED"},
		CountMode: "INVOICE_ROWS", PopulationTiming: "COMMAND_SNAPSHOT", SourceRelation: "PREVIOUS_CALENDAR_MONTH",
		MemberMode: "ALL_MEMBERS_SOURCE_MONTH", ThresholdExclusive: 50, Waive: waive}
}

func TestMonthlyCountExclusiveThresholdAndWaivers(t *testing.T) {
	facts := MonthlyCountFacts{PeriodFrom: "2026-04-01", PeriodTo: "2026-04-30", CommandLocalDate: "2026-04-17",
		MemberDates: []string{"2026-03-01"}, PayerKnown: true, DomainCode: "GENERIC"}
	for _, mode := range []struct {
		waive    string
		min, max int
	}{{"MINIMUM", 1, 100}, {"MAXIMUM", 50, 5000}, {"BOTH", 1, 5000}} {
		v := monthlyTestDefinition(mode.waive)
		for _, count := range []int{1, 49} {
			facts.PopulationCount = count
			got, err := EvaluateMonthlyCountException(&v, facts, 50, 100)
			if err != nil || !got.Applied || got.EffectiveMinimum != mode.min || got.EffectiveMaximum != mode.max || got.SourceFrom != "2026-03-01" || got.SourceTo != "2026-03-31" {
				t.Fatalf("%s/%d %+v %v", mode.waive, count, got, err)
			}
		}
		for _, count := range []int{50, 100, 101, 5000, 5001} {
			facts.PopulationCount = count
			got, err := EvaluateMonthlyCountException(&v, facts, 50, 100)
			if err != nil || got.Applied || got.EffectiveMinimum != 50 || got.EffectiveMaximum != 100 || got.Reason != "population_at_or_above_threshold" {
				t.Fatalf("%s/%d %+v %v", mode.waive, count, got, err)
			}
		}
	}
	v := monthlyTestDefinition("BOTH")
	facts.PopulationCount = 0
	facts.MemberDates = nil
	got, err := EvaluateMonthlyCountException(&v, facts, 50, 100)
	if err != nil || got.Applied || got.Reason != "empty_batch" {
		t.Fatalf("zero population %+v %v", got, err)
	}
	facts.MemberDates = []string{"2026-03-01"}
	if _, err = EvaluateMonthlyCountException(&v, facts, 50, 100); !errors.Is(err, ErrMonthlyCountConfiguration) {
		t.Fatalf("inconsistent population %v", err)
	}
	v = monthlyTestDefinition("MAXIMUM")
	v.ThresholdExclusive = 200
	facts.PopulationCount = 101
	facts.MemberDates = make([]string, 101)
	for i := range facts.MemberDates {
		facts.MemberDates[i] = "2026-03-01"
	}
	got, err = EvaluateMonthlyCountException(&v, facts, 50, 100)
	if err != nil || !got.Applied || got.EffectiveMinimum != 50 || got.EffectiveMaximum != 5000 {
		t.Fatalf("max waiver %+v %v", got, err)
	}
}

func TestMonthlyCountCalendarMemberAndConfigurationBoundaries(t *testing.T) {
	v := monthlyTestDefinition("BOTH")
	f := MonthlyCountFacts{PeriodFrom: "2025-01-01", PeriodTo: "2025-01-31", CommandLocalDate: "2025-01-17",
		MemberDates: []string{"2024-12-31"}, PopulationCount: 49, PayerKnown: true, DomainCode: "GENERIC"}
	got, err := EvaluateMonthlyCountException(&v, f, 50, 100)
	if err != nil || !got.Applied || got.SourceFrom != "2024-12-01" || got.SourceTo != "2024-12-31" {
		t.Fatalf("year transition %+v %v", got, err)
	}
	f.PeriodFrom, f.PeriodTo, f.CommandLocalDate = "2024-03-01", "2024-03-31", "2024-03-12"
	f.MemberDates = []string{"2024-02-29"}
	got, err = EvaluateMonthlyCountException(&v, f, 50, 100)
	if err != nil || !got.Applied || got.SourceTo != "2024-02-29" {
		t.Fatalf("leap source %+v %v", got, err)
	}
	f.MemberDates = []string{"2024-02-29", "2024-03-01"}
	got, err = EvaluateMonthlyCountException(&v, f, 50, 100)
	if err != nil || got.Applied || got.Reason != "members_not_all_source_month" {
		t.Fatalf("mixed members %+v %v", got, err)
	}
	f.MemberDates = []string{"2024-02-29"}
	f.CommandLocalDate = "2024-04-01"
	got, err = EvaluateMonthlyCountException(&v, f, 50, 100)
	if err != nil || got.Applied || got.Reason != "command_outside_target_month" {
		t.Fatalf("command month %+v %v", got, err)
	}
	f.PeriodFrom, f.PeriodTo, f.CommandLocalDate = "0001-01-01", "0001-01-31", "0001-01-15"
	got, err = EvaluateMonthlyCountException(&v, f, 50, 100)
	if err != nil || got.Applied || got.Reason != "source_month_unrepresentable" {
		t.Fatalf("year one %+v %v", got, err)
	}
	if _, err = EvaluateMonthlyCountException(&v, f, 101, 100); !errors.Is(err, ErrMonthlyCountConfiguration) {
		t.Fatalf("inverted bounds %v", err)
	}
	bad := v
	bad.Statuses = append(bad.Statuses, "SUBMITTED")
	if err = ValidateMonthlyCountException(bad); err == nil {
		t.Fatal("duplicate status accepted")
	}
	bad = v
	bad.Statuses = []string{"SUBMITTED"}
	if err = ValidateMonthlyCountException(bad); err == nil {
		t.Fatal("ordinary lifecycle omission accepted")
	}
	bad = v
	bad.DefinitionVersion = "future"
	if err = ValidateMonthlyCountException(bad); err == nil {
		t.Fatal("unknown version accepted")
	}
}
