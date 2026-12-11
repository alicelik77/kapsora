package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// StoredClaimReceiptResource is the persisted immutable identity used to bind
// successful cached bodies to today's exact command authority.
type StoredClaimReceiptResource struct {
	ClaimID, PersonID, ProviderOrganizationID uuid.UUID
}

func (s *Service) StoredClaimReceiptAccess(ctx context.Context, rc identity.RequestContext,
	claimID uuid.UUID, permission string, adjustmentID uuid.UUID,
) (StoredClaimReceiptResource, error) {
	if s == nil || claimID == uuid.Nil || permission == "" {
		return StoredClaimReceiptResource{}, errors.New("claim: stored-result authority unavailable")
	}
	var out StoredClaimReceiptResource
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		record, err := s.repo.GetClaim(ctx, tx, rc.TenantID, claimID, Scope{})
		if err != nil {
			return err
		}
		if record.ID != claimID || record.PersonID == uuid.Nil ||
			!permitsProvider(rc, permission, record.ProviderOrganizationID) {
			return ErrClaimNotFound
		}
		if adjustmentID != uuid.Nil {
			adjustment, err := s.repo.GetAdjustment(ctx, tx, rc.TenantID, adjustmentID)
			if err != nil || adjustment.ID != adjustmentID || adjustment.ClaimID != claimID {
				return ErrAdjustmentNotFound
			}
		}
		out = StoredClaimReceiptResource{record.ID, record.PersonID, record.ProviderOrganizationID}
		return nil
	})
	return out, err
}
