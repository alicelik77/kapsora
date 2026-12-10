package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// StoredReceiptAccess checks the command's original and current ownership. A draft
// may change provider, so neither side alone is enough for a saved response.
func (s *Service) StoredReceiptAccess(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID, permission string, originalPerson uuid.UUID, originalProvider *uuid.UUID,
) (RequestRecord, error) {
	scope := scopeOf(rc, permission)
	if id == uuid.Nil || originalPerson == uuid.Nil ||
		!scope.Allows(originalPerson, originalProvider) {
		return RequestRecord{}, ErrRequestNotFound
	}
	var out RequestRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = s.repo.GetRequest(ctx, tx, rc.TenantID, id, scope)
		if err != nil {
			return err
		}
		if out.PersonID != originalPerson {
			return ErrRequestNotFound
		}
		return nil
	})
	return out, err
}
