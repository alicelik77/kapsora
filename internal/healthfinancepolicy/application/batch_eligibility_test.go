package application

import (
	"testing"

	"github.com/google/uuid"
)

func TestBatchEligibilityCivilBoundsAndCarryOver(t *testing.T) {
	if !BatchCivilDate("0001-01-01") || !BatchCivilDate("9999-12-31") || BatchCivilDate("0000-01-01") || BatchCivilDate("2026-02-29") {
		t.Fatal("civil date bounds")
	}
	x := BatchCarryOver{ExceptionID: uuid.New(), SourceFrom: "9998-12-31", SourceTo: "9998-12-31", TargetFrom: "9999-12-31", TargetTo: "9999-12-31"}
	r := BatchEligibilityRule{EffectiveFrom: "9999-12-31", Grouping: BatchGroupingNone, CarryOvers: []BatchCarryOver{x}}
	if e := ValidateBatchEligibilityRules([]BatchEligibilityRule{r}); e != nil {
		t.Fatal(e)
	}
	d := BatchEligibilityDecision{Active: true, BusinessDate: "9999-12-31", Grouping: BatchGroupingNone, CarryOvers: r.CarryOvers}
	if v := EvaluateBatchEligibility(d, "9999-12-31", "9999-12-31", "9998-12-31", "", false); !v.Eligible || v.MatchedExceptionID != x.ExceptionID {
		t.Fatalf("carry-over: %+v", v)
	}
	if v := EvaluateBatchEligibility(d, "9999-12-31", "9999-12-31", "9999-12-31", "", false); !v.Eligible || v.MatchedExceptionID != uuid.Nil {
		t.Fatalf("same-day: %+v", v)
	}
	if v := EvaluateBatchEligibility(d, "9999-12-31", "9999-12-31", "9998-12-30", "", false); v.Code != BatchPeriodIneligible {
		t.Fatalf("unlisted earlier date: %+v", v)
	}
}

func TestBatchEligibilityWholeRulePrecedenceAndOverlap(t *testing.T) {
	payer := uuid.New()
	tenant := BatchEligibilityRule{EffectiveFrom: "2026-01-01", Grouping: BatchGroupingHealthCaseType, CarryOvers: []BatchCarryOver{{SourceFrom: "2025-12-01", SourceTo: "2025-12-31", TargetFrom: "2026-01-01", TargetTo: "2026-01-31"}}}
	payerRule := BatchEligibilityRule{PayerID: &payer, EffectiveFrom: "2026-01-15", EffectiveTo: ptr("2026-02-01"), Grouping: BatchGroupingNone}
	rules := []BatchEligibilityRule{tenant, payerRule}
	if e := ValidateBatchEligibilityRules(rules); e != nil {
		t.Fatal(e)
	}
	r, origin, e := SelectBatchEligibilityRule(rules, payer, "2026-01-20")
	if e != nil || origin != "PAYER" || r.Grouping != BatchGroupingNone || len(r.CarryOvers) != 0 {
		t.Fatalf("payer whole rule: %+v %s %v", r, origin, e)
	}
	r, origin, e = SelectBatchEligibilityRule(rules, payer, "2026-02-01")
	if e != nil || origin != "TENANT" || len(r.CarryOvers) != 1 {
		t.Fatalf("tenant fallback: %+v %s %v", r, origin, e)
	}
	bad := tenant
	bad.CarryOvers = append(bad.CarryOvers, BatchCarryOver{SourceFrom: "2025-12-31", SourceTo: "2025-12-31", TargetFrom: "2026-01-31", TargetTo: "2026-02-01"})
	if e = ValidateBatchEligibilityRules([]BatchEligibilityRule{bad}); e == nil {
		t.Fatal("2D overlap accepted")
	}
	bad = tenant
	bad.CarryOvers = append(bad.CarryOvers, BatchCarryOver{SourceFrom: "2025-12-31", SourceTo: "2025-12-31", TargetFrom: "2026-02-01", TargetTo: "2026-02-01"})
	if e = ValidateBatchEligibilityRules([]BatchEligibilityRule{bad}); e != nil {
		t.Fatalf("disjoint target rejected: %v", e)
	}
}

func TestBatchEligibilityExactClassesAndInactive(t *testing.T) {
	d := BatchEligibilityDecision{Active: true, BusinessDate: "2026-03-01", Grouping: BatchGroupingHealthCaseType}
	for _, class := range []string{"OUTPATIENT", "INPATIENT", "CHRONIC", "MATERNITY", "OTHER"} {
		v := EvaluateBatchEligibility(d, "2026-03-01", "2026-03-01", "2026-03-01", class, true)
		if !v.Eligible || v.Class != class {
			t.Fatalf("%s: %+v", class, v)
		}
	}
	if v := EvaluateBatchEligibility(d, "2026-03-01", "2026-03-01", "2026-03-01", "EMERGENCY", true); v.Code != BatchGroupingUnsupported {
		t.Fatalf("encounter type accepted: %+v", v)
	}
	d.Active = false
	if v := EvaluateBatchEligibility(d, "", "", "", "", false); !v.Eligible {
		t.Fatalf("inactive imposed new validation: %+v", v)
	}
	// A non-health resolver clears grouping to NONE; evaluation then performs no classification check.
	d.Active = true
	d.Grouping = BatchGroupingNone
	if v := EvaluateBatchEligibility(d, "2026-03-01", "2026-03-01", "2026-03-01", "", false); !v.Eligible {
		t.Fatalf("non-health classification lookup required: %+v", v)
	}
}

func ptr(v string) *string { return &v }
