package application

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func parityInput(tenant, revision uuid.UUID) ActivationPreviewInput {
	return ActivationPreviewInput{ActivationTuple: ActivationTuple{FieldKey: domain.AllocationTolerance, CurrencySelector: "TRY", CheckingCurrency: "TRY"}, ExpectedHeadID: revision}
}

func paritySchedule(tenant, revision uuid.UUID, records ...domain.Record) domain.Schedule {
	return domain.Schedule{TenantID: tenant, RevisionID: revision, Records: records}
}

func parityRecord(tenant uuid.UUID, key domain.Key, currency, value, from, to string, payer uuid.UUID) domain.Record {
	scope := domain.Tenant
	if payer != uuid.Nil {
		scope = domain.Payer
	}
	return domain.Record{TenantID: tenant, ContentVersionID: uuid.New(), Key: key, Scope: scope, PayerID: payer, Currency: currency, Value: value, From: from, To: to}
}

func parityRow(tenant uuid.UUID, key domain.Key, jsonValue, scalar string) ActivationBillingRow {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return ActivationBillingRow{RawSetting: RawSetting{TenantID: tenant, Key: string(key), ValueJSON: []byte(jsonValue), RowVersion: 2, CreatedAt: now, UpdatedAt: now}, Scalar: &scalar}
}

func hasBlocker(out ActivationPreview, code string) bool {
	for _, x := range out.Blockers {
		if x == code {
			return true
		}
	}
	return false
}

func TestInvoiceActivationProofWholeCivilDomainAndPayerContexts(t *testing.T) {
	tenant, revision, payer := uuid.New(), uuid.New(), uuid.New()
	in := parityInput(tenant, revision)
	row := parityRow(tenant, domain.AllocationTolerance, `"0.020"`, "0.020")
	full := paritySchedule(tenant, revision, parityRecord(tenant, domain.AllocationTolerance, "TRY", "0.02", "0001-01-01", "", uuid.Nil))
	out, err := ProveInvoiceActivation(tenant, in, full, []ActivationBillingRow{row})
	if err != nil || !out.Ready || out.LegacyValue != "0.02" || out.CoverageDatePartitions != 1 || out.CoveragePayerContexts != 1 || len(out.ReviewFingerprint) != 64 {
		t.Fatalf("full baseline: %+v %v", out, err)
	}
	gap := paritySchedule(tenant, revision, parityRecord(tenant, domain.AllocationTolerance, "TRY", "0.02", "2026-01-01", "", uuid.Nil))
	out, err = ProveInvoiceActivation(tenant, in, gap, []ActivationBillingRow{row})
	if err != nil || out.Ready || !hasBlocker(out, "value_mismatch") || out.CoverageDatePartitions != 2 {
		t.Fatalf("leading default gap: %+v %v", out, err)
	}
	payerMismatch := paritySchedule(tenant, revision,
		parityRecord(tenant, domain.AllocationTolerance, "TRY", "0.02", "0001-01-01", "", uuid.Nil),
		parityRecord(tenant, domain.AllocationTolerance, "TRY", "0.03", "2026-01-01", "", payer))
	out, err = ProveInvoiceActivation(tenant, in, payerMismatch, []ActivationBillingRow{row})
	if err != nil || out.Ready || !hasBlocker(out, "value_mismatch") || out.CoveragePayerContexts != 2 {
		t.Fatalf("payer mismatch: %+v %v", out, err)
	}
	otherCurrency := paritySchedule(tenant, revision,
		parityRecord(tenant, domain.AllocationTolerance, "TRY", "0.02", "0001-01-01", "", uuid.Nil),
		parityRecord(tenant, domain.AllocationTolerance, "EUR", "0.99", "2026-01-01", "", uuid.Nil))
	out, err = ProveInvoiceActivation(tenant, in, otherCurrency, []ActivationBillingRow{row})
	if err != nil || !out.Ready || out.CoverageDatePartitions != 1 {
		t.Fatalf("other currency is not TRY scope: %+v %v", out, err)
	}
}

func TestInvoiceActivationProofDefaultsBlockersAndFingerprint(t *testing.T) {
	tenant, revision := uuid.New(), uuid.New()
	in := parityInput(tenant, revision)
	empty := paritySchedule(tenant, revision)
	out, err := ProveInvoiceActivation(tenant, in, empty, nil)
	if err != nil || !out.Ready || out.LegacyValue != "0.01" || out.LegacySource.Status != Absent {
		t.Fatalf("absent source default: %+v %v", out, err)
	}
	firstFingerprint := out.ReviewFingerprint
	row := parityRow(tenant, domain.AllocationTolerance, `"0.01"`, "0.01")
	out, err = ProveInvoiceActivation(tenant, in, empty, []ActivationBillingRow{row})
	if err != nil || !out.Ready || out.ReviewFingerprint == firstFingerprint {
		t.Fatalf("source presence fingerprint: %+v %v", out, err)
	}
	row.RowVersion++
	changed, err := ProveInvoiceActivation(tenant, in, empty, []ActivationBillingRow{row})
	if err != nil || changed.ReviewFingerprint == out.ReviewFingerprint {
		t.Fatalf("source version fingerprint: %+v %v", changed, err)
	}
	row = parityRow(tenant, domain.AllocationTolerance, `"invalid"`, "invalid")
	out, err = ProveInvoiceActivation(tenant, in, empty, []ActivationBillingRow{row})
	if err != nil || out.Ready || out.LegacyValue != "" || out.ReviewFingerprint != "" || !hasBlocker(out, "legacy_source_unprovable") {
		t.Fatalf("invalid source: %+v %v", out, err)
	}
	row = parityRow(tenant, domain.BatchMaxInvoices, `null`, "")
	row.Scalar = nil
	out, err = ProveInvoiceActivation(tenant, in, empty, []ActivationBillingRow{row})
	if err != nil || out.Ready || !hasBlocker(out, "legacy_group_unreadable") {
		t.Fatalf("group null: %+v %v", out, err)
	}
	row = parityRow(tenant, domain.BatchMaxInvoices, `"secret"`, "secret")
	row.IsSensitive = true
	out, err = ProveInvoiceActivation(tenant, in, empty, []ActivationBillingRow{row})
	if err != nil || out.Ready || out.LegacyValue != "" || !hasBlocker(out, "legacy_group_unreadable") {
		t.Fatalf("group sensitive: %+v %v", out, err)
	}
}

func TestInvoiceActivationProofExcessiveComplexityAndCivilYearZero(t *testing.T) {
	tenant, revision := uuid.New(), uuid.New()
	records := make([]domain.Record, 1001)
	for i := range records {
		records[i] = parityRecord(tenant, domain.AllocationTolerance, "TRY", "0.01", "0001-01-01", "", uuid.Nil)
	}
	out, err := ProveInvoiceActivation(tenant, parityInput(tenant, revision), paritySchedule(tenant, revision, records...), nil)
	if err != nil || out.Ready || !hasBlocker(out, "coverage_too_complex") {
		t.Fatalf("complexity: %+v %v", out, err)
	}
	invalid := paritySchedule(tenant, revision, parityRecord(tenant, domain.AllocationTolerance, "TRY", "0.01", "0000-01-01", "", uuid.Nil))
	out, err = ProveInvoiceActivation(tenant, parityInput(tenant, revision), invalid, nil)
	if err != nil || out.Ready || !hasBlocker(out, "schedule_invalid") || strings.Contains(strings.Join(out.Blockers, ","), "value_mismatch") {
		t.Fatalf("year zero: %+v %v", out, err)
	}
}
