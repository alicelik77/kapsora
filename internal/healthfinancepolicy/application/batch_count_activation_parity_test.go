package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func countBlocked(out BatchCountActivationPreview, code string) bool {
	for _, b := range out.Blockers {
		if b == code {
			return true
		}
	}
	return false
}

func TestBatchCountProofBothKeysEveryBoundaryAndPayer(t *testing.T) {
	tenant, head, payer := uuid.New(), uuid.New(), uuid.New()
	in := BatchCountActivationPreviewInput{ExpectedHeadID: head}
	schedule := paritySchedule(tenant, head,
		parityRecord(tenant, domain.BatchMinInvoices, "", "1", "0001-01-01", "2026-01-01", uuid.Nil),
		parityRecord(tenant, domain.BatchMinInvoices, "", "1", "2026-01-01", "", uuid.Nil),
		parityRecord(tenant, domain.BatchMaxInvoices, "", "500", "2025-01-01", "2027-01-01", payer),
	)
	out, e := ProveBatchCountActivation(tenant, in, schedule, nil)
	if e != nil || !out.Ready || !out.CountPredicateParityProven || out.CoverageDatePartitions != 4 || out.CoveragePayerContexts != 2 || *out.LegacyMinimum != 1 || *out.LegacyMaximum != 500 {
		t.Fatalf("all partitions and both contexts: %+v %v", out, e)
	}
	schedule.Records[2].Value = "499"
	out, e = ProveBatchCountActivation(tenant, in, schedule, nil)
	if e != nil || out.Ready || !countBlocked(out, "value_mismatch") || out.ReviewFingerprint != "" {
		t.Fatalf("payer mismatch: %+v %v", out, e)
	}
	schedule.Records[2].Value = "500"
	schedule.Records[0].From = "2025-01-01"
	out, e = ProveBatchCountActivation(tenant, in, schedule, []ActivationBillingRow{parityRow(tenant, domain.BatchMinInvoices, `"2"`, "2")})
	if e != nil || out.Ready || !countBlocked(out, "value_mismatch") {
		t.Fatalf("leading default gap: %+v %v", out, e)
	}
}

func TestBatchCountProofSourcesParserGroupAndFingerprint(t *testing.T) {
	tenant, head := uuid.New(), uuid.New()
	in := BatchCountActivationPreviewInput{ExpectedHeadID: head}
	schedule := paritySchedule(tenant, head)
	baseline, e := ProveBatchCountActivation(tenant, in, schedule, nil)
	if e != nil || !baseline.Ready || baseline.MinimumSource.Status != Absent || baseline.MaximumSource.Status != Absent {
		t.Fatalf("defaults: %+v %v", baseline, e)
	}
	row := parityRow(tenant, domain.BatchMinInvoices, `1`, "1")
	present, e := ProveBatchCountActivation(tenant, in, schedule, []ActivationBillingRow{row})
	if e != nil || !present.Ready || present.ReviewFingerprint == baseline.ReviewFingerprint {
		t.Fatalf("presence identity: %+v %v", present, e)
	}
	row.RowVersion++
	changed, e := ProveBatchCountActivation(tenant, in, schedule, []ActivationBillingRow{row})
	if e != nil || changed.ReviewFingerprint == present.ReviewFingerprint {
		t.Fatalf("version identity: %+v %v", changed, e)
	}
	for _, tc := range []struct {
		name    string
		row     ActivationBillingRow
		blocker string
	}{
		{"invalid minimum", parityRow(tenant, domain.BatchMinInvoices, `"oops"`, "oops"), "legacy_source_unprovable"},
		{"unsupported maximum", parityRow(tenant, domain.BatchMaxInvoices, `{"x":1}`, ""), "legacy_source_unprovable"},
		{"parser disagreement", parityRow(tenant, domain.BatchMinInvoices, `1`, "2"), "legacy_source_unprovable"},
		{"pair fallback", parityRow(tenant, domain.BatchMinInvoices, `501`, "501"), "legacy_source_unprovable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, e := ProveBatchCountActivation(tenant, in, schedule, []ActivationBillingRow{tc.row})
			if e != nil || out.Ready || !countBlocked(out, tc.blocker) || out.ReviewFingerprint != "" {
				t.Fatalf("unsafe: %+v %v", out, e)
			}
		})
	}
	other := parityRow(tenant, domain.BatchDecisionThreshold, `null`, "")
	other.Scalar = nil
	out, e := ProveBatchCountActivation(tenant, in, schedule, []ActivationBillingRow{other})
	if e != nil || out.Ready || !countBlocked(out, "legacy_group_unreadable") {
		t.Fatalf("unrelated null: %+v %v", out, e)
	}
	other = parityRow(tenant, domain.BatchDecisionThreshold, `"redacted"`, "redacted")
	other.IsSensitive = true
	out, e = ProveBatchCountActivation(tenant, in, schedule, []ActivationBillingRow{other})
	if e != nil || out.Ready || !countBlocked(out, "legacy_group_unreadable") {
		t.Fatalf("unrelated sensitive: %+v %v", out, e)
	}
	other = parityRow(tenant, domain.BatchDecisionThreshold, `"bad"`, "bad")
	out, e = ProveBatchCountActivation(tenant, in, schedule, []ActivationBillingRow{other})
	if e != nil || !out.Ready {
		t.Fatalf("ordinary fallback: %+v %v", out, e)
	}
}

func TestBatchCountProofRejectsInvalidInheritedPairAndComplexity(t *testing.T) {
	tenant, head := uuid.New(), uuid.New()
	in := BatchCountActivationPreviewInput{ExpectedHeadID: head}
	schedule := paritySchedule(tenant, head, parityRecord(tenant, domain.BatchMinInvoices, "", "501", "2026-01-01", "", uuid.Nil))
	out, e := ProveBatchCountActivation(tenant, in, schedule, nil)
	if e != nil || out.Ready || !countBlocked(out, "schedule_invalid") {
		t.Fatalf("inherited pair: %+v %v", out, e)
	}
	records := make([]domain.Record, 1001)
	for i := range records {
		records[i] = parityRecord(tenant, domain.BatchMinInvoices, "", "1", "0001-01-01", "", uuid.Nil)
	}
	out, e = ProveBatchCountActivation(tenant, in, paritySchedule(tenant, head, records...), nil)
	if e != nil || out.Ready || !countBlocked(out, "coverage_too_complex") {
		t.Fatalf("complexity: %+v %v", out, e)
	}
}
