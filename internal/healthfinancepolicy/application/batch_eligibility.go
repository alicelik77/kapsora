package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	BatchEligibilityValidatorVersion = "batch-eligibility-v1"
	BatchEligibilityAcknowledgement  = "enforce_batch_period_and_configured_grouping_v1"
	BatchGroupingNone                = "NONE"
	BatchGroupingHealthCaseType      = "HEALTH_CASE_TYPE"
	BatchPeriodIneligible            = "BATCH_PERIOD_INELIGIBLE"
	BatchGroupingMixed               = "BATCH_GROUPING_MIXED"
	BatchGroupingUnsupported         = "BATCH_GROUPING_UNSUPPORTED"
)

var ErrBatchEligibilityConfiguration = errors.New("healthfinancepolicy: batch eligibility configuration")

// Civil dates are canonical ISO dates. Comparing them lexically avoids timezone
// conversions and the overflow that would occur after 9999-12-31.
func BatchCivilDate(raw string) bool {
	if len(raw) != 10 {
		return false
	}
	d, err := time.Parse("2006-01-02", raw)
	return err == nil && d.Year() >= 1 && d.Year() <= 9999 && d.Format("2006-01-02") == raw
}

type BatchCarryOver struct {
	ExceptionID uuid.UUID `json:"exceptionId"`
	SourceFrom  string    `json:"sourceFrom"`
	SourceTo    string    `json:"sourceTo"`
	TargetFrom  string    `json:"targetFrom"`
	TargetTo    string    `json:"targetTo"`
}

type BatchEligibilityRule struct {
	RuleID                uuid.UUID              `json:"ruleId,omitempty"`
	PayerID               *uuid.UUID             `json:"payerId"`
	EffectiveFrom         string                 `json:"effectiveFrom"`
	EffectiveTo           *string                `json:"effectiveTo"`
	Grouping              string                 `json:"grouping"`
	CarryOvers            []BatchCarryOver       `json:"carryOvers"`
	MonthlyCountException *MonthlyCountException `json:"monthlyCountException,omitempty"`
}

type BatchEligibilityEpoch struct {
	Active        bool       `json:"active"`
	ActivationID  *uuid.UUID `json:"activationId"`
	PublicationID *uuid.UUID `json:"publicationId"`
	ScheduleID    *uuid.UUID `json:"scheduleId"`
}

type BatchEligibilityRequest struct {
	Tx                         pgx.Tx
	TenantID, BatchID, PayerID uuid.UUID
	PeriodFrom, PeriodTo       time.Time
	DomainCode                 string
}

type BatchEligibilityDecision struct {
	Active                                          bool
	ActivationID, PublicationID, ScheduleID, RuleID uuid.UUID
	BusinessDate                                    string
	Origin, Grouping                                string
	CarryOvers                                      []BatchCarryOver
	MonthlyCountException                           *MonthlyCountException
	Epoch                                           BatchEligibilityEpoch
}

type BatchEligibilityResolver interface {
	ResolveBatchEligibility(context.Context, BatchEligibilityRequest) (BatchEligibilityDecision, error)
}

type BatchEligibilityInvoice struct {
	InvoiceID           uuid.UUID
	InvoiceDate         string
	Class               string // internal exact case type; never serialize this in financial API/audit
	ClassificationKnown bool
}

type BatchEligibilityEvaluation struct {
	Eligible           bool
	Code               string
	MatchedExceptionID uuid.UUID
	Class              string // restricted proof only
}

func ValidateBatchEligibilityRules(rules []BatchEligibilityRule) error {
	if len(rules) > 100 {
		return fmt.Errorf("rules: %w", ErrInvalid)
	}
	for i, r := range rules {
		if r.MonthlyCountException != nil {
			if err := ValidateMonthlyCountException(*r.MonthlyCountException); err != nil {
				return fmt.Errorf("rules[%d].monthlyCountException: %w", i, err)
			}
		}
		if !BatchCivilDate(r.EffectiveFrom) || r.EffectiveTo != nil && (!BatchCivilDate(*r.EffectiveTo) || *r.EffectiveTo <= r.EffectiveFrom) {
			return fmt.Errorf("rules[%d].effectiveFrom/effectiveTo: %w", i, ErrInvalid)
		}
		if r.Grouping != BatchGroupingNone && r.Grouping != BatchGroupingHealthCaseType {
			return fmt.Errorf("rules[%d].grouping: %w", i, ErrInvalid)
		}
		if r.PayerID != nil && *r.PayerID == uuid.Nil {
			return fmt.Errorf("rules[%d].payerId: %w", i, ErrInvalid)
		}
		if len(r.CarryOvers) > 100 {
			return fmt.Errorf("rules[%d].carryOvers: %w", i, ErrInvalid)
		}
		for j, x := range r.CarryOvers {
			if !BatchCivilDate(x.SourceFrom) || !BatchCivilDate(x.SourceTo) || !BatchCivilDate(x.TargetFrom) || !BatchCivilDate(x.TargetTo) ||
				x.SourceFrom > x.SourceTo || x.SourceTo >= x.TargetFrom || x.TargetFrom > x.TargetTo ||
				x.TargetTo < r.EffectiveFrom || r.EffectiveTo != nil && x.TargetFrom >= *r.EffectiveTo {
				return fmt.Errorf("rules[%d].carryOvers[%d]: %w", i, j, ErrInvalid)
			}
			for k, y := range r.CarryOvers {
				if k >= j {
					break
				}
				if x.SourceFrom <= y.SourceTo && y.SourceFrom <= x.SourceTo && x.TargetFrom <= y.TargetTo && y.TargetFrom <= x.TargetTo {
					return fmt.Errorf("rules[%d].carryOvers[%d]: overlap: %w", i, j, ErrInvalid)
				}
			}
		}
		for j, other := range rules {
			if j >= i {
				break
			}
			sameScope := r.PayerID == nil && other.PayerID == nil || r.PayerID != nil && other.PayerID != nil && *r.PayerID == *other.PayerID
			if sameScope && (r.EffectiveTo == nil || other.EffectiveFrom < *r.EffectiveTo) && (other.EffectiveTo == nil || r.EffectiveFrom < *other.EffectiveTo) {
				return fmt.Errorf("rules[%d]: effective overlap: %w", i, ErrInvalid)
			}
		}
	}
	return nil
}

func SelectBatchEligibilityRule(rules []BatchEligibilityRule, payer uuid.UUID, day string) (BatchEligibilityRule, string, error) {
	if !BatchCivilDate(day) {
		return BatchEligibilityRule{}, "", ErrBatchEligibilityConfiguration
	}
	if err := ValidateBatchEligibilityRules(rules); err != nil {
		return BatchEligibilityRule{}, "", ErrBatchEligibilityConfiguration
	}
	var tenant *BatchEligibilityRule
	for i := range rules {
		r := &rules[i]
		if day < r.EffectiveFrom || r.EffectiveTo != nil && day >= *r.EffectiveTo {
			continue
		}
		if r.PayerID != nil && *r.PayerID == payer {
			return *r, "PAYER", nil
		}
		if r.PayerID == nil {
			tenant = r
		}
	}
	if tenant != nil {
		return *tenant, "TENANT", nil
	}
	return BatchEligibilityRule{Grouping: BatchGroupingNone, CarryOvers: []BatchCarryOver{}}, "STRICT_DEFAULT", nil
}

func EvaluateBatchEligibility(d BatchEligibilityDecision, periodFrom, periodTo, invoiceDate string, classification string, known bool) BatchEligibilityEvaluation {
	if !d.Active {
		return BatchEligibilityEvaluation{Eligible: true}
	}
	if !BatchCivilDate(periodFrom) || !BatchCivilDate(periodTo) || periodFrom > periodTo || !BatchCivilDate(invoiceDate) || d.BusinessDate != periodFrom {
		return BatchEligibilityEvaluation{Code: BatchPeriodIneligible}
	}
	matched := uuid.Nil
	if invoiceDate < periodFrom || invoiceDate > periodTo {
		for _, x := range d.CarryOvers {
			if x.SourceFrom <= invoiceDate && invoiceDate <= x.SourceTo && x.TargetFrom <= periodFrom && periodFrom <= x.TargetTo {
				matched = x.ExceptionID
				break
			}
		}
		if matched == uuid.Nil {
			return BatchEligibilityEvaluation{Code: BatchPeriodIneligible}
		}
	}
	if d.Grouping == BatchGroupingHealthCaseType {
		if !known || !validBatchCaseType(classification) {
			return BatchEligibilityEvaluation{Code: BatchGroupingUnsupported}
		}
		return BatchEligibilityEvaluation{Eligible: true, MatchedExceptionID: matched, Class: classification}
	}
	return BatchEligibilityEvaluation{Eligible: true, MatchedExceptionID: matched}
}

func validBatchCaseType(v string) bool {
	switch v {
	case "OUTPATIENT", "INPATIENT", "CHRONIC", "MATERNITY", "OTHER":
		return true
	}
	return false
}

func ValidBatchEligibilityDomain(v string) bool {
	switch v {
	case "GENERIC", "HEALTH", "ACCOMMODATION", "ASSISTANCE", "EDUCATION", "SPORT", "TRANSPORT", "CARE", "OTHER":
		return true
	}
	return false
}
