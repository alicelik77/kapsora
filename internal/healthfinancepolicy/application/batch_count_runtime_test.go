package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func TestBatchCountAuditAuthorityAndDefaults(t *testing.T) {
	if got := (BatchCountDecision{}).AuditDetail(); got != nil {
		t.Fatalf("inactive audit = %v", got)
	}
	activation, revision, payer := uuid.New(), uuid.New(), uuid.New()
	d := BatchCountDecision{Active: true, Minimum: 1, Maximum: 500,
		ActivationID: activation, RevisionID: revision, PayerID: payer, BusinessDate: "2026-03-17",
		MinimumDecision: domain.Decision{Provenance: domain.Provenance{Origin: "application_default"}},
		MaximumDecision: domain.Decision{Provenance: domain.Provenance{Origin: "application_default"}},
	}
	got := d.AuditDetail()
	if got["policy_decision_batch_count_activation_id"] != activation ||
		got["policy_decision_batch_count_revision_id"] != revision ||
		got["policy_decision_batch_count_business_date"] != "2026-03-17" ||
		got["policy_decision_batch_count_payer_id"] != payer ||
		got["policy_decision_batch_count_minimum_origin"] != "application_default" ||
		got["policy_decision_batch_count_maximum_origin"] != "application_default" {
		t.Fatalf("active audit = %v", got)
	}
}
