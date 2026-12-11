package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func financeBlocked(out FinanceActivationPreview, code string) bool {
	for _, b := range out.Blockers {
		if b == code {
			return true
		}
	}
	return false
}

func TestFinanceProofBoundariesPayersAndCurrency(t *testing.T) {
	tenant, head, payer := uuid.New(), uuid.New(), uuid.New()
	in := FinanceActivationPreviewInput{FinanceActivationTuple: FinanceActivationTuple{FieldKey: domain.BatchDecisionThreshold, CurrencySelector: "TRY"}, ExpectedHeadID: head}
	schedule := paritySchedule(tenant, head,
		parityRecord(tenant, domain.BatchDecisionThreshold, "TRY", "100000", "2026-01-01", "2027-01-01", uuid.Nil),
		parityRecord(tenant, domain.BatchDecisionThreshold, "TRY", "100000", "2026-06-01", "2026-07-01", payer),
		parityRecord(tenant, domain.BatchDecisionThreshold, "USD", "1", "2026-01-01", "", uuid.Nil),
	)
	out, e := ProveFinanceActivation(tenant, in, schedule, nil)
	if e != nil || !out.Ready || out.CoverageDatePartitions != 5 || out.CoveragePayerContexts != 2 || out.LegacyValue != "100000" {
		t.Fatalf("complete selected partitions: %+v %v", out, e)
	}
	schedule.Records[1].Value = "99999"
	out, e = ProveFinanceActivation(tenant, in, schedule, nil)
	if e != nil || out.Ready || !financeBlocked(out, "value_mismatch") {
		t.Fatalf("payer boundary mismatch: %+v %v", out, e)
	}
	schedule.Records[1].Value = "100000"
	schedule.Records[0].Value = "99999"
	out, e = ProveFinanceActivation(tenant, in, schedule, nil)
	if e != nil || out.Ready || !financeBlocked(out, "value_mismatch") {
		t.Fatalf("tenant mismatch: %+v %v", out, e)
	}
}

func TestFinanceProofDaysAndLegacyLoaderShapes(t *testing.T) {
	tenant, head := uuid.New(), uuid.New()
	in := FinanceActivationPreviewInput{FinanceActivationTuple: FinanceActivationTuple{FieldKey: domain.ReimbursementDuplicateWindowDays}, ExpectedHeadID: head}
	schedule := paritySchedule(tenant, head, parityRecord(tenant, domain.ReimbursementDuplicateWindowDays, "", "180", "2026-01-01", "", uuid.Nil))
	baseline, e := ProveFinanceActivation(tenant, in, schedule, nil)
	if e != nil || !baseline.Ready || baseline.CoveragePayerContexts != 1 || baseline.LegacySource.Status != Absent {
		t.Fatalf("days default without currency: %+v %v", baseline, e)
	}
	selected := parityRow(tenant, domain.ReimbursementDuplicateWindowDays, `"180"`, "180")
	present, e := ProveFinanceActivation(tenant, in, schedule, []ActivationBillingRow{selected})
	if e != nil || !present.Ready || present.LegacySource.Status != ValidLegacy || present.ReviewFingerprint == baseline.ReviewFingerprint {
		t.Fatalf("valid source identity: %+v %v", present, e)
	}
	selected.RowVersion++
	changed, e := ProveFinanceActivation(tenant, in, schedule, []ActivationBillingRow{selected})
	if e != nil || !changed.Ready || changed.ReviewFingerprint == present.ReviewFingerprint {
		t.Fatalf("row version identity: %+v %v", changed, e)
	}
	for _, tc := range []struct {
		name    string
		row     ActivationBillingRow
		blocker string
	}{
		{"invalid selected", parityRow(tenant, domain.ReimbursementDuplicateWindowDays, `"oops"`, "oops"), "legacy_source_unprovable"},
		{"unsupported selected", parityRow(tenant, domain.ReimbursementDuplicateWindowDays, `{"x":1}`, ""), "legacy_source_unprovable"},
		{"parser disagreement", parityRow(tenant, domain.ReimbursementDuplicateWindowDays, `180`, "181"), "legacy_source_unprovable"},
		{"unrelated ordinary fallback", parityRow(tenant, domain.SettlementCheckerThreshold, `"oops"`, "oops"), ""},
		{"unrelated null", parityRow(tenant, domain.SettlementCheckerThreshold, `null`, ""), "legacy_group_unreadable"},
		{"unrelated sensitive", parityRow(tenant, domain.SettlementCheckerThreshold, `"secret"`, "secret"), "legacy_group_unreadable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "unrelated null" {
				tc.row.Scalar = nil
			}
			if tc.name == "unrelated sensitive" {
				tc.row.IsSensitive = true
			}
			out, e := ProveFinanceActivation(tenant, in, schedule, []ActivationBillingRow{tc.row})
			if e != nil || (tc.blocker == "" && !out.Ready) || (tc.blocker != "" && (out.Ready || !financeBlocked(out, tc.blocker) || out.ReviewFingerprint != "")) {
				t.Fatalf("source shape: %+v %v", out, e)
			}
		})
	}
}

func TestFinanceProofAllowlistAndComplexity(t *testing.T) {
	tenant, head := uuid.New(), uuid.New()
	for _, tuple := range []FinanceActivationTuple{{FieldKey: domain.BatchDecisionThreshold}, {FieldKey: domain.ReimbursementDuplicateWindowDays, CurrencySelector: "TRY"}, {FieldKey: domain.InvoiceRequiresImage}, {FieldKey: domain.SettlementCheckerThreshold, CurrencySelector: "try"}} {
		if tuple.Valid() {
			t.Fatalf("unsupported tuple accepted: %+v", tuple)
		}
	}
	in := FinanceActivationPreviewInput{FinanceActivationTuple: FinanceActivationTuple{FieldKey: domain.SettlementCheckerThreshold, CurrencySelector: "TRY"}, ExpectedHeadID: head}
	records := make([]domain.Record, 1001)
	for i := range records {
		records[i] = parityRecord(tenant, domain.SettlementCheckerThreshold, "TRY", "50000", "0001-01-01", "", uuid.Nil)
	}
	out, e := ProveFinanceActivation(tenant, in, paritySchedule(tenant, head, records...), nil)
	if e != nil || out.Ready || !financeBlocked(out, "coverage_too_complex") {
		t.Fatalf("complexity cap: %+v %v", out, e)
	}
}
