package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

type ReceiptOwnership struct {
	ResourceID             uuid.UUID
	RequestID              uuid.UUID
	AuthorizationID        uuid.UUID
	PersonID               uuid.UUID
	ProviderOrganizationID *uuid.UUID
	RequestStatus          string
}

// StoredReceiptAccess resolves an authorization or fulfilment through its parent
// request under exactly the selected command permission on a stored replay.
func (s *Service) StoredReceiptAccess(ctx context.Context, rc identity.RequestContext,
	kind string, id uuid.UUID, permission string, voucherID uuid.UUID,
) (ReceiptOwnership, error) {
	if id == uuid.Nil {
		return ReceiptOwnership{}, ErrAuthorizationNotFound
	}
	scope := scopeOf(rc, permission)
	var out ReceiptOwnership
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var auth AuthorizationRecord
		var err error
		switch kind {
		case "AUTHORIZATION":
			auth, err = s.repo.GetAuthorization(ctx, tx, rc.TenantID, id, scope)
		case "FULFILMENT":
			var fulfilment FulfilmentRecord
			fulfilment, err = s.repo.GetFulfilment(ctx, tx, rc.TenantID, id, scope)
			if err == nil {
				auth, err = s.repo.GetAuthorization(ctx, tx, rc.TenantID,
					fulfilment.AuthorizationID, scope)
			}
		default:
			return ErrAuthorizationNotFound
		}
		if err != nil {
			return err
		}
		request, err := s.repo.GetRequest(ctx, tx, rc.TenantID, auth.RequestID, scope)
		if err != nil {
			return err
		}
		if voucherID != uuid.Nil {
			if kind != "FULFILMENT" {
				return ErrVoucherNotFound
			}
			linked, err := s.repo.VoucherAuthorization(ctx, tx, rc.TenantID, voucherID, id)
			if err != nil || linked != auth.ID {
				return ErrVoucherNotFound
			}
		}
		out = ReceiptOwnership{
			ResourceID: id, RequestID: request.ID, AuthorizationID: auth.ID,
			PersonID: request.PersonID, ProviderOrganizationID: request.ProviderOrganizationID,
			RequestStatus: request.Status,
		}
		return nil
	})
	return out, err
}
