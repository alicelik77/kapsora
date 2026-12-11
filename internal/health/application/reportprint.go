package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// PrintReport renders one server-owned report version. The clinical projection and the
// purpose gate are resolved before bytes leave the server; the PRINT access event commits
// in the same read transaction. Financial-only callers cannot request clinical print bytes.
func (s *Service) PrintReport(ctx context.Context, rc identity.RequestContext, id uuid.UUID, req AccessRequest) ([]byte, string, error) {
	var body []byte
	var reference string
	var person uuid.UUID
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.validateAccess(ctx, tx, req); err != nil {
			return err
		}
		// Header, service lines and detail fields must describe one version even
		// while a draft is being edited. Report writers take this same parent lock.
		record, err := s.reports.LockReport(ctx, tx, rc.TenantID, id, healthPermissionScopeFor(rc, PermissionCaseRead))
		if err != nil {
			return err
		}
		person = record.PersonID
		decision, err := decide(rc, record.CaseSensitivity, req, ClinicalResource{PersonID: record.PersonID, ProviderOrganizationID: record.IssuingProviderOrganizationID})
		if err != nil {
			return err
		}
		if decision.projection != ProjectionClinical {
			return ErrClinicalReadRequired
		}
		view, err := s.viewReport(ctx, tx, rc, record, req, audit.AccessPrint, singleRead)
		if err != nil {
			return err
		}
		if view.Projection != ProjectionClinical {
			return ErrClinicalReadRequired
		}
		body, err = RenderReportPDF(view)
		if err != nil {
			return err
		}
		reference = view.Report.Reference
		return nil
	})
	if errors.Is(err, ErrAccessPurposeRequired) {
		if auditErr := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
			return s.recordAccess(ctx, tx, rc, person, domain.AggregateMedicalReport, id, audit.AccessPrint, req, audit.OutcomeDenied)
		}); auditErr != nil {
			s.logger.Error("health: could not record a denied report print", "request_id", httpx.RequestIDFrom(ctx), "error", auditErr)
		}
	}
	return body, reference, err
}
