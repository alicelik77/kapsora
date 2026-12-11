package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// ErrReportAttachmentSensitiveDenied is internal to the document adapter. It
// keeps the public response nondisclosing while preserving the report's denied
// access event for a clinical reader missing sensitive scope.
var ErrReportAttachmentSensitiveDenied = errors.New("health: sensitive report attachment withheld")

// LockReportAttachment serializes an attachment mutation with report submission and
// applies the same persisted target manage scope as report draft edits.
func (s *Service) LockReportAttachment(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, reportID uuid.UUID,
) error {
	if s == nil || s.reports == nil || reportID == uuid.Nil {
		return ErrReportNotFound
	}
	report, err := s.reports.LockReport(ctx, tx, rc.TenantID, reportID,
		healthPermissionScopeFor(rc, PermissionReportManage))
	if err != nil {
		return err
	}
	if domain.ReportFrozen(report.Status) {
		return ErrReportImmutable
	}
	return nil
}

// AuthorizeReportAttachmentManage rechecks current target scope for a saved
// successful link receipt. Historical draft status is deliberately not replayed.
func (s *Service) AuthorizeReportAttachmentManage(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, reportID uuid.UUID,
) error {
	if s == nil || s.reports == nil || reportID == uuid.Nil {
		return ErrReportNotFound
	}
	_, err := s.reports.GetReport(ctx, tx, rc.TenantID, reportID,
		healthPermissionScopeFor(rc, PermissionReportManage))
	return err
}

// AuthorizeReportAttachment checks the report's read boundary and its clinical
// projection. The caller supplies the same transaction as the document read, so
// object, target and access event participate in the same transaction.
func (s *Service) AuthorizeReportAttachment(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, reportID uuid.UUID, req AccessRequest, list, record bool,
) error {
	if s == nil || s.reports == nil || reportID == uuid.Nil {
		return ErrReportNotFound
	}
	report, err := s.reports.GetReport(ctx, tx, rc.TenantID, reportID,
		healthPermissionScopeFor(rc, PermissionCaseRead))
	if err != nil {
		return err
	}
	resource := ClinicalResource{
		PersonID: report.PersonID, ProviderOrganizationID: report.IssuingProviderOrganizationID,
	}
	if req.FinancialOnly || !ClinicalGrantFor(rc, PermissionClinicalRead, resource) {
		return ErrClinicalReadRequired
	}
	if report.CaseSensitivity == domain.SensitivitySensitive &&
		!ClinicalGrantFor(rc, PermissionSensitiveRead, resource) {
		return ErrReportAttachmentSensitiveDenied
	}
	if err := s.validateAccess(ctx, tx, req); err != nil {
		return err
	}
	decision, err := decide(rc, report.CaseSensitivity, req, resource)
	if err != nil {
		if list {
			return ErrClinicalReadRequired
		}
		return err
	}
	if decision.projection != ProjectionClinical {
		return ErrClinicalReadRequired
	}
	if !record {
		return nil
	}
	accessType := audit.AccessView
	if list {
		accessType = audit.AccessSearch
	}
	return s.recordAccess(ctx, tx, rc, report.PersonID, domain.AggregateMedicalReport,
		report.ID, accessType, req, audit.OutcomeSuccess)
}

// RecordReportAttachmentDenial persists a sensitive missing-purpose attempt after
// the caller's read transaction has rolled back.
func (s *Service) RecordReportAttachmentDenial(ctx context.Context,
	rc identity.RequestContext, reportID uuid.UUID, req AccessRequest,
) error {
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		report, err := s.reports.GetReport(ctx, tx, rc.TenantID, reportID,
			healthPermissionScopeFor(rc, PermissionCaseRead))
		if err != nil {
			return err
		}
		return s.recordAccess(ctx, tx, rc, report.PersonID, domain.AggregateMedicalReport,
			report.ID, audit.AccessView, req, audit.OutcomeDenied)
	})
}
