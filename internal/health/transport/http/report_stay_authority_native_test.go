package healthhttp_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// A correction may move from provider A to B. Reviewing B's selected version
// supersedes A's older approved version atomically without inventing review
// authority over the older report's provider.
func TestReportCrossProviderCorrectionApprovalUsesSelectedVersionReviewScope(t *testing.T) {
	s := newServer(t)
	source := s.approvedReport(t, nil)
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	manager := reviewerContext(s)
	manager.Permissions[application.PermissionReportManage] = struct{}{}
	manager.PermissionScopes[application.PermissionReportManage] = []identity.Scope{org(s.provider), org(s.otherOrg)}
	providerB := s.otherOrg
	correction, err := s.svc.CreateReport(context.Background(), manager, application.NewReportInput{
		SupersedesReportID: &source.Id, IssuingProviderOrganizationID: &providerB,
	})
	if err != nil {
		t.Fatalf("cross-provider correction with manage A+B: %v", err)
	}
	if correction.Report.IssuingProviderOrganizationID == nil ||
		*correction.Report.IssuingProviderOrganizationID != providerB {
		t.Fatalf("correction provider = %v, want B", correction.Report.IssuingProviderOrganizationID)
	}
	s.linkCleanDocument(t, correction.Report.ID, reportType)
	submitted, err := s.svc.SubmitReport(context.Background(), manager, correction.Report.ID,
		correction.Report.RowVersion)
	if err != nil {
		t.Fatalf("submit B correction: %v", err)
	}
	reviewer := reviewerContext(s)
	reviewer.PermissionScopes[application.PermissionReportReview] = []identity.Scope{org(providerB)}
	started, err := s.svc.StartReview(context.Background(), reviewer, correction.Report.ID,
		submitted.Report.RowVersion)
	if err != nil {
		t.Fatalf("reviewer scoped only to B cannot start B review: %v", err)
	}
	comment := reviewComment
	approved, err := s.svc.ApproveReport(context.Background(), reviewer, correction.Report.ID,
		&comment, started.Report.RowVersion)
	if err != nil {
		t.Fatalf("reviewer scoped only to B cannot approve B correction: %v", err)
	}
	if approved.Report.Status != "APPROVED" || s.reportRow(t, source.Id)["status"] != "SUPERSEDED" {
		t.Fatalf("cross-provider chain status: source=%v correction=%s",
			s.reportRow(t, source.Id)["status"], approved.Report.Status)
	}
}
