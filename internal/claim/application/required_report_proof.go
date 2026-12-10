package application

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// A reviewer and an invoice must rely on the submitted version's report
// decision, never a fresh requirement that could have changed meanwhile.
func (s *Service) requiredReportProofComplete(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	record ClaimRecord, version VersionRecord, lines []LineRecord) (bool, error) {
	var snapshot claimSnapshot
	if err := json.Unmarshal(version.Snapshot, &snapshot); err != nil {
		return false, nil
	}
	if snapshot.ReportRequirementsChecked {
		return frozenRequiredReportProofComplete(snapshot, lines), nil
	}
	// Historical versions have no new snapshot shape. A requirement activated
	// after their submit cannot retroactively rewrite that frozen decision.
	if version.SubmittedAt == nil {
		return false, nil
	}
	dates, err := s.stayLineServiceDates(ctx, tx, rc, record)
	if err != nil {
		return false, err
	}
	for _, line := range lines {
		asOf := record.ServiceDateFrom
		if d, ok := dates[line.ServiceDefinitionID]; ok {
			asOf = d.from
		}
		required, err := s.reports.RequiredReportAtSubmit(ctx, tx, healthapp.RequiredReportRequest{
			TenantID: rc.TenantID, ProgramID: record.ProgramID, PersonID: record.PersonID,
			ServiceDefinitionID: line.ServiceDefinitionID, ServiceDate: asOf,
			CaseID: record.CaseID, ProviderOrganizationID: &record.ProviderOrganizationID,
			SelectedReportID: line.MedicalReportID}, *version.SubmittedAt)
		if err != nil {
			return false, err
		}
		if required {
			return false, nil
		}
	}
	return true, nil
}

func frozenRequiredReportProofComplete(snapshot claimSnapshot, lines []LineRecord) bool {
	if len(snapshot.ReportRequirementDecisions) != len(lines) {
		return false
	}
	decisions := map[int]bool{}
	for _, d := range snapshot.ReportRequirementDecisions {
		if _, exists := decisions[d.LineNo]; exists {
			return false
		}
		decisions[d.LineNo] = d.Required
	}
	proofs := map[int]snapshotRequiredReport{}
	for _, p := range snapshot.RequiredReports {
		if _, exists := proofs[p.LineNo]; exists {
			return false
		}
		proofs[p.LineNo] = p
	}
	for _, line := range lines {
		required, ok := decisions[line.LineNo]
		if !ok {
			return false
		}
		proof, found := proofs[line.LineNo]
		if required != found {
			return false
		}
		if !required {
			continue
		}
		if line.MedicalReportID == nil || proof.RequirementID == "" || proof.RequirementVersion == "" ||
			proof.RequirementSourceRef == "" || proof.ReportID != line.MedicalReportID.String() ||
			proof.ReportVersionNo < 1 || len(proof.ReportDocumentIDs) == 0 {
			return false
		}
		if _, err := uuid.Parse(proof.RequirementID); err != nil {
			return false
		}
		for _, documentID := range proof.ReportDocumentIDs {
			if _, err := uuid.Parse(documentID); err != nil {
				return false
			}
		}
	}
	return true
}
