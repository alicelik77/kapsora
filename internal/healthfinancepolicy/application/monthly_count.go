package application

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

const (
	MonthlyCountDefinitionVersion = "monthly-invoice-count-v1"
	MonthlyCountAcknowledgement   = "enforce_monthly_batch_count_exception_v1"
	MonthlyCountEvaluatorVersion  = "monthly-invoice-count-evaluator-v1"
)

var ErrMonthlyCountConfiguration = errors.New("healthfinancepolicy: monthly count configuration")

// MonthlyCountException is a deliberately closed condition, not an expression language.
// Every dimension must be selected by the publisher; no bank-specific defaults exist.
type MonthlyCountException struct {
	DefinitionVersion  string   `json:"definitionVersion"`
	DateBasis          string   `json:"dateBasis"`
	Cohort             string   `json:"cohort"`
	PopulationGrouping string   `json:"populationGrouping"`
	Statuses           []string `json:"statuses"`
	CountMode          string   `json:"countMode"`
	PopulationTiming   string   `json:"populationTiming"`
	SourceRelation     string   `json:"sourceRelation"`
	MemberMode         string   `json:"memberMode"`
	ThresholdExclusive int      `json:"thresholdExclusive"`
	Waive              string   `json:"waive"`
}

var monthlyStatuses = map[string]bool{
	"DRAFT": true, "SUBMITTED": true, "IN_BATCH": true, "RETURNED": true,
	"APPROVED": true, "PARTIALLY_APPROVED": true, "REJECTED": true,
	"SETTLED": true, "CANCELLED": true,
}

var requiredMonthlyStatuses = []string{
	"SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED", "REJECTED", "SETTLED",
}

func ValidateMonthlyCountException(v MonthlyCountException) error {
	if v.DefinitionVersion != MonthlyCountDefinitionVersion ||
		(v.DateBasis != "INVOICE_DATE" && v.DateBasis != "CREATED_LOCAL_DATE") ||
		(v.Cohort != "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY" && v.Cohort != "PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS") ||
		(v.PopulationGrouping != "NONE" && v.PopulationGrouping != "HEALTH_CASE_TYPE") ||
		v.CountMode != "INVOICE_ROWS" || v.PopulationTiming != "COMMAND_SNAPSHOT" ||
		v.SourceRelation != "PREVIOUS_CALENDAR_MONTH" || v.MemberMode != "ALL_MEMBERS_SOURCE_MONTH" ||
		v.ThresholdExclusive < 1 || v.ThresholdExclusive > 5000 ||
		(v.Waive != "MINIMUM" && v.Waive != "MAXIMUM" && v.Waive != "BOTH") {
		return ErrInvalid
	}
	seen := make(map[string]bool, len(v.Statuses))
	for _, status := range v.Statuses {
		if !monthlyStatuses[status] || seen[status] {
			return fmt.Errorf("statuses: %w", ErrInvalid)
		}
		seen[status] = true
	}
	for _, status := range requiredMonthlyStatuses {
		if !seen[status] {
			return fmt.Errorf("statuses: missing %s: %w", status, ErrInvalid)
		}
	}
	return nil
}

func CanonicalMonthlyCountException(v MonthlyCountException) MonthlyCountException {
	v.Statuses = append([]string(nil), v.Statuses...)
	sort.Strings(v.Statuses)
	return v
}

type MonthlyCountFacts struct {
	PeriodFrom, PeriodTo, CommandLocalDate string
	MemberDates                            []string
	MemberClass                            string
	PopulationCount                        int
	PayerKnown                             bool
	DomainCode                             string
}

type MonthlyCountEvaluation struct {
	Applied          bool   `json:"applied"`
	Reason           string `json:"reason"`
	SourceFrom       string `json:"sourceFrom"`
	SourceTo         string `json:"sourceTo"`
	OriginalMinimum  int    `json:"originalMinimum"`
	OriginalMaximum  int    `json:"originalMaximum"`
	EffectiveMinimum int    `json:"effectiveMinimum"`
	EffectiveMaximum int    `json:"effectiveMaximum"`
	PopulationCount  int    `json:"populationCount"`
}

func EvaluateMonthlyCountException(v *MonthlyCountException, facts MonthlyCountFacts, minimum, maximum int) (MonthlyCountEvaluation, error) {
	out := MonthlyCountEvaluation{Reason: "not_configured", OriginalMinimum: minimum, OriginalMaximum: maximum,
		EffectiveMinimum: minimum, EffectiveMaximum: maximum, PopulationCount: facts.PopulationCount}
	if v == nil {
		return out, nil
	}
	if err := ValidateMonthlyCountException(*v); err != nil {
		return out, ErrMonthlyCountConfiguration
	}
	if !BatchCivilDate(facts.PeriodFrom) || !BatchCivilDate(facts.PeriodTo) || !BatchCivilDate(facts.CommandLocalDate) || facts.PeriodFrom > facts.PeriodTo || facts.PopulationCount < 0 {
		return out, ErrMonthlyCountConfiguration
	}
	if minimum < 1 || maximum > 5000 || minimum > maximum {
		return out, ErrMonthlyCountConfiguration
	}
	start, _ := time.Parse(time.DateOnly, facts.PeriodFrom)
	end, _ := time.Parse(time.DateOnly, facts.PeriodTo)
	if start.Year() != end.Year() || start.Month() != end.Month() {
		out.Reason = "target_spans_months"
		return out, nil
	}
	if facts.CommandLocalDate[:7] != facts.PeriodFrom[:7] {
		out.Reason = "command_outside_target_month"
		return out, nil
	}
	if start.Year() == 1 && start.Month() == time.January {
		out.Reason = "source_month_unrepresentable"
		return out, nil
	}
	sourceEnd := start.AddDate(0, 0, -start.Day())
	sourceStart := time.Date(sourceEnd.Year(), sourceEnd.Month(), 1, 0, 0, 0, 0, time.UTC)
	out.SourceFrom, out.SourceTo = sourceStart.Format(time.DateOnly), sourceEnd.Format(time.DateOnly)
	if !facts.PayerKnown {
		return out, ErrMonthlyCountConfiguration
	}
	if v.PopulationGrouping == "HEALTH_CASE_TYPE" && (facts.DomainCode != "HEALTH" || !validBatchCaseType(facts.MemberClass)) {
		return out, ErrMonthlyCountConfiguration
	}
	if len(facts.MemberDates) == 0 {
		out.Reason = "empty_batch"
		return out, nil
	}
	for _, d := range facts.MemberDates {
		if !BatchCivilDate(d) || d < out.SourceFrom || d > out.SourceTo {
			out.Reason = "members_not_all_source_month"
			return out, nil
		}
	}
	if facts.PopulationCount < len(facts.MemberDates) {
		return out, ErrMonthlyCountConfiguration
	}
	if facts.PopulationCount >= v.ThresholdExclusive {
		out.Reason = "population_at_or_above_threshold"
		return out, nil
	}
	out.Applied = true
	out.Reason = "source_month_below_threshold"
	if v.Waive == "MINIMUM" || v.Waive == "BOTH" {
		out.EffectiveMinimum = 1
	}
	if v.Waive == "MAXIMUM" || v.Waive == "BOTH" {
		out.EffectiveMaximum = 5000
	}
	return out, nil
}
