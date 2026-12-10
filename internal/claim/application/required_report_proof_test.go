package application

import (
	"testing"

	"github.com/google/uuid"
)

func TestFrozenRequiredReportProofBlocksManualPositiveWithoutExactEvidence(t *testing.T) {
	reportID, requirementID, documentID := uuid.New(), uuid.New(), uuid.New()
	lines := []LineRecord{{LineNo: 1, MedicalReportID: &reportID}}
	snapshot := claimSnapshot{ReportRequirementsChecked: true,
		ReportRequirementDecisions: []snapshotReportRequirementDecision{{LineNo: 1, Required: true}}}
	if frozenRequiredReportProofComplete(snapshot, lines) {
		t.Fatal("missing proof accepted")
	}
	proof := snapshotRequiredReport{LineNo: 1, RequirementID: requirementID.String(),
		RequirementVersion: "v1", RequirementSourceRef: "TEST_POLICY", ReportID: reportID.String(),
		ReportVersionNo: 2, ReportDocumentIDs: []string{documentID.String()}}
	snapshot.RequiredReports = []snapshotRequiredReport{proof}
	if !frozenRequiredReportProofComplete(snapshot, lines) {
		t.Fatal("complete frozen proof refused")
	}
	other := uuid.New()
	snapshot.RequiredReports[0].ReportID = other.String()
	if frozenRequiredReportProofComplete(snapshot, lines) {
		t.Fatal("wrong report accepted")
	}
	snapshot.RequiredReports[0].ReportID = reportID.String()
	snapshot.RequiredReports[0].ReportDocumentIDs = nil
	if frozenRequiredReportProofComplete(snapshot, lines) {
		t.Fatal("missing clean document proof accepted")
	}
	snapshot.RequiredReports[0].ReportDocumentIDs = []string{documentID.String()}
	snapshot.ReportRequirementDecisions = nil
	if frozenRequiredReportProofComplete(snapshot, lines) {
		t.Fatal("missing requirement decision accepted")
	}
}
