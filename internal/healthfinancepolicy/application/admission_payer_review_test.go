package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func TestAdmissionPayerReviewBaseActivationBlocksPayerHead(t *testing.T) {
	tenant, head, payer := uuid.New(), uuid.New(), uuid.New()
	schedule := domain.Schedule{TenantID: tenant, RevisionID: head, Records: []domain.Record{
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: domain.BackdateDays, Scope: domain.Tenant, Value: "3", From: "0001-01-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: domain.FutureDays, Scope: domain.Tenant, Value: "30", From: "0001-01-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: domain.BackdateDays, Scope: domain.Payer, PayerID: payer, Value: "0", From: "2026-10-01"},
	}}
	preview, err := ProveAdmissionActivation(tenant, AdmissionActivationPreviewInput{ExpectedHeadID: head}, "Europe/Istanbul", schedule, nil)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Ready || preview.NumericParityProven || preview.ReviewFingerprint != "" ||
		!admissionBlocked(preview, "payer_admission_requires_separate_activation") {
		t.Fatalf("base activation accepted payer head: %+v", preview)
	}
}

func TestAdmissionPayerReviewCapabilityReadinessIsVersionedAndNoParityClaim(t *testing.T) {
	tenant, head := uuid.New(), uuid.New()
	schedule := domain.Schedule{TenantID: tenant, RevisionID: head, Records: []domain.Record{
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: domain.BackdateDays, Scope: domain.Tenant, Value: "3", From: "0001-01-01"},
		{TenantID: tenant, ContentVersionID: uuid.New(), Key: domain.FutureDays, Scope: domain.Tenant, Value: "30", From: "0001-01-01"},
	}}
	in := AdmissionPayerActivationPreviewInput{ExpectedHeadID: head}
	base := AdmissionActivationRecord{ActivationID: uuid.New(), TenantZone: "Europe/Istanbul"}
	preview, err := ProveAdmissionPayerActivation(tenant, in, base, schedule)
	if err != nil || !preview.Ready || preview.OutcomeParityProven || len(preview.ReviewFingerprint) != 64 ||
		preview.ContextVersion != AdmissionPayerContextVersion || preview.CoverageDatePartitions != 1 || preview.CoveragePayerContexts != 1 {
		t.Fatalf("capability proof: %+v %v", preview, err)
	}
	changed := base
	changed.ActivationID = uuid.New()
	other, err := ProveAdmissionPayerActivation(tenant, in, changed, schedule)
	if err != nil || other.ReviewFingerprint == preview.ReviewFingerprint {
		t.Fatalf("base activation not in fingerprint: %+v %v", other, err)
	}
	base.ActivationID = uuid.Nil
	blocked, err := ProveAdmissionPayerActivation(tenant, in, base, schedule)
	if err != nil || blocked.Ready || blocked.ReviewFingerprint != "" || len(blocked.Blockers) == 0 {
		t.Fatalf("missing base activation ready: %+v %v", blocked, err)
	}
}

func TestAdmissionPayerReviewOptionalWriterVersion(t *testing.T) {
	if !ValidAdmissionContextVersion(nil) || AdmissionContextAcknowledged(nil) {
		t.Fatal("omitted version must preserve historical requests without acknowledging payer admission")
	}
	one, zero, two := 1, 0, 2
	if !ValidAdmissionContextVersion(&one) || !AdmissionContextAcknowledged(&one) {
		t.Fatal("supported version rejected")
	}
	for _, bad := range []*int{&zero, &two} {
		if ValidAdmissionContextVersion(bad) || AdmissionContextAcknowledged(bad) {
			t.Fatalf("unsupported version %d accepted", *bad)
		}
	}
}
