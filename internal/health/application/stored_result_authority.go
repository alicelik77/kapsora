package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// StoredReportStayResource is the actual tenant-owned row behind a successful
// report or stay receipt. The report's provider may have changed since the
// stored response; the stay provider and both person identities are immutable.
type StoredReportStayResource struct {
	ID                     uuid.UUID
	PersonID               uuid.UUID
	CaseID                 uuid.UUID
	ProviderOrganizationID *uuid.UUID
}

// StoredReportStayReceiptAccess checks current permission provenance for the
// resource and, for reports, for the original provider captured by trusted
// stored-result metadata. It does not repeat command lifecycle or policy work.
func (s *Service) StoredReportStayReceiptAccess(ctx context.Context, rc identity.RequestContext,
	kind string, id uuid.UUID, permission string, originalProvider *uuid.UUID, checkOriginal bool,
) (StoredReportStayResource, error) {
	if s == nil {
		return StoredReportStayResource{}, errors.New("health: stored-result service unavailable")
	}
	if id == uuid.Nil {
		return StoredReportStayResource{}, errors.New("health: stored-result id unavailable")
	}
	var out StoredReportStayResource
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		scope := healthPermissionScopeFor(rc, permission)
		switch kind {
		case "REPORT":
			record, err := s.reports.GetReport(ctx, tx, rc.TenantID, id, Scope{})
			if err != nil {
				return err
			}
			out = StoredReportStayResource{ID: record.ID, PersonID: record.PersonID,
				ProviderOrganizationID: record.IssuingProviderOrganizationID}
		case "STAY":
			record, err := s.stayRepo.GetStay(ctx, tx, rc.TenantID, id, Scope{})
			if err != nil {
				return err
			}
			provider := record.ProviderOrganizationID
			out = StoredReportStayResource{ID: record.ID, PersonID: record.PersonID,
				CaseID: record.CaseID, ProviderOrganizationID: &provider}
		default:
			return errors.New("health: unsupported stored-result kind")
		}
		if err := s.checkProviderWithScope(ctx, tx, rc, out.ProviderOrganizationID, scope); err != nil {
			return err
		}
		if checkOriginal {
			if kind != "REPORT" {
				return errors.New("health: original provider provenance requires report")
			}
			return s.checkProviderWithScope(ctx, tx, rc, originalProvider, scope)
		}
		return nil
	})
	if err != nil {
		return StoredReportStayResource{}, err
	}
	return out, nil
}
