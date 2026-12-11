package application

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func admissionProofRow(tenant uuid.UUID, key domain.Key, raw, scalar string) AdmissionActivationRow {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return AdmissionActivationRow{RawSetting: RawSetting{TenantID: tenant, Key: string(key), ValueJSON: []byte(raw), RowVersion: 1, CreatedAt: now, UpdatedAt: now}, Scalar: &scalar}
}

func admissionProofRecord(tenant uuid.UUID, key domain.Key, value, from, to string) domain.Record {
	return domain.Record{TenantID: tenant, ContentVersionID: uuid.New(), Key: key, Scope: domain.Tenant, Value: value, From: from, To: to}
}

func admissionBlocked(out AdmissionActivationPreview, want string) bool {
	for _, b := range out.Blockers {
		if b == want {
			return true
		}
	}
	return false
}

func TestAdmissionActivationProofBothWindowsAndPartitions(t *testing.T) {
	tenant, head := uuid.New(), uuid.New()
	in := AdmissionActivationPreviewInput{ExpectedHeadID: head}
	schedule := domain.Schedule{TenantID: tenant, RevisionID: head, Records: []domain.Record{
		admissionProofRecord(tenant, domain.BackdateDays, "3", "0001-01-01", "2026-01-01"),
		admissionProofRecord(tenant, domain.BackdateDays, "3", "2026-01-01", ""),
		admissionProofRecord(tenant, domain.FutureDays, "30", "0001-01-01", ""),
	}}
	out, e := ProveAdmissionActivation(tenant, in, "Europe/Istanbul", schedule, nil)
	if e != nil || !out.Ready || !out.NumericParityProven || out.OutcomeParityProven || out.CoverageDatePartitions != 2 || len(out.ReviewFingerprint) != 64 {
		t.Fatalf("default proof: %+v %v", out, e)
	}
	baseline := out.ReviewFingerprint
	rows := []AdmissionActivationRow{admissionProofRow(tenant, domain.BackdateDays, `"3"`, "3"), admissionProofRow(tenant, domain.FutureDays, `30`, "30")}
	out, e = ProveAdmissionActivation(tenant, in, "Europe/Istanbul", schedule, rows)
	if e != nil || !out.Ready || out.ReviewFingerprint == baseline {
		t.Fatalf("present source identity: %+v %v", out, e)
	}
	out2, e := ProveAdmissionActivation(tenant, in, "UTC", schedule, rows)
	if e != nil || !out2.Ready || out2.ReviewFingerprint == out.ReviewFingerprint {
		t.Fatalf("zone identity: %+v %v", out2, e)
	}
	schedule.Records[1].Value = "4"
	out, e = ProveAdmissionActivation(tenant, in, "Europe/Istanbul", schedule, rows)
	if e != nil || out.Ready || !admissionBlocked(out, "value_mismatch") {
		t.Fatalf("later partition mismatch: %+v %v", out, e)
	}
}

func TestAdmissionActivationProofRejectsUnsafeSourceAndZone(t *testing.T) {
	tenant, head := uuid.New(), uuid.New()
	in := AdmissionActivationPreviewInput{ExpectedHeadID: head}
	schedule := domain.Schedule{TenantID: tenant, RevisionID: head}
	for _, tc := range []struct {
		name string
		row  AdmissionActivationRow
	}{
		{"null", admissionProofRow(tenant, domain.BackdateDays, `null`, "")},
		{"invalid", admissionProofRow(tenant, domain.BackdateDays, `"bad"`, "bad")},
		{"unsupported", admissionProofRow(tenant, domain.BackdateDays, `{"v":3}`, "")},
		{"scalar mismatch", admissionProofRow(tenant, domain.BackdateDays, `3`, "4")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, e := ProveAdmissionActivation(tenant, in, "UTC", schedule, []AdmissionActivationRow{tc.row})
			if e != nil || out.Ready || out.ReviewFingerprint != "" || !admissionBlocked(out, "legacy_source_unprovable") {
				t.Fatalf("unsafe: %+v %v", out, e)
			}
		})
	}
	row := admissionProofRow(tenant, domain.FutureDays, `30`, "30")
	row.IsSensitive = true
	out, e := ProveAdmissionActivation(tenant, in, "UTC", schedule, []AdmissionActivationRow{row})
	if e != nil || out.Ready || out.ReviewFingerprint != "" {
		t.Fatalf("sensitive: %+v %v", out, e)
	}
	out, e = ProveAdmissionActivation(tenant, in, "Local", schedule, nil)
	if e != nil || out.Ready || out.TenantZone != "" || !admissionBlocked(out, "zone_invalid") {
		t.Fatalf("invalid zone: %+v %v", out, e)
	}
}
