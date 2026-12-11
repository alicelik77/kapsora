package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// StoredCaseReceiptResource is the original resource boundary recovered from
// tenant-scoped rows for a successful stored case-family command response.
type StoredCaseReceiptResource struct {
	CaseID                 uuid.UUID
	PersonID               uuid.UUID
	ProviderOrganizationID *uuid.UUID
}

// StoredCaseReceiptAccess reads the existing case or encounter through current
// health.case.manage provenance. It does not rerun any command precondition or
// lifecycle transition. The lookup also recovers the parent of legacy financial
// receipts that predate stored clinical authority metadata.
func (s *Service) StoredCaseReceiptAccess(ctx context.Context, rc identity.RequestContext,
	kind string, resourceID uuid.UUID,
) (StoredCaseReceiptResource, error) {
	if s == nil {
		return StoredCaseReceiptResource{}, errors.New("health: stored-result service unavailable")
	}
	if resourceID == uuid.Nil {
		return StoredCaseReceiptResource{}, ErrCaseNotFound
	}
	scope := caseScopeFor(rc, PermissionCaseManage)
	var out StoredCaseReceiptResource
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		caseID := resourceID
		switch kind {
		case "CASE":
		case "ENCOUNTER", "DIAGNOSES":
			encounter, err := s.repo.GetEncounter(ctx, tx, rc.TenantID, resourceID, scope)
			if err != nil {
				return err
			}
			caseID = encounter.CaseID
		default:
			return errors.New("health: unsupported stored case resource")
		}
		record, err := s.repo.GetCase(ctx, tx, rc.TenantID, caseID, scope)
		if err != nil {
			return err
		}
		out = StoredCaseReceiptResource{
			CaseID: record.ID, PersonID: record.PersonID,
			ProviderOrganizationID: record.ProviderOrganizationID,
		}
		return nil
	})
	if err != nil {
		return StoredCaseReceiptResource{}, err
	}
	return out, nil
}
