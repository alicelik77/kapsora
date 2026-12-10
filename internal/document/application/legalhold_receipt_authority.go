package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// StoredReceiptLegalHold resolves the original hold's immutable target from the
// same-tenant row and applies current legal-hold object authority. It does not
// rerun a place or release transition or write a success audit.
func (s *Service) StoredReceiptLegalHold(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID,
) (LegalHoldRecord, error) {
	scope := legalHoldScopeOf(rc)
	if scope.Denied {
		return LegalHoldRecord{}, identity.ErrPermissionDenied
	}
	if id == uuid.Nil {
		return LegalHoldRecord{}, ErrHoldNotFound
	}
	var hold LegalHoldRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		hold, err = s.repo.GetLegalHold(ctx, tx, rc.TenantID, id)
		if err != nil {
			return err
		}
		if hold.ObjectID != nil {
			if _, err := s.repo.GetObject(ctx, tx, rc.TenantID, *hold.ObjectID, scope); err != nil {
				if errors.Is(err, ErrObjectNotFound) {
					return ErrHoldNotFound
				}
				return err
			}
		}
		aggregateType := ""
		if hold.AggregateType != nil {
			aggregateType = *hold.AggregateType
		}
		allowed, err := s.repo.LegalHoldTargetAllowed(ctx, tx, rc.TenantID,
			hold.PersonID, aggregateType, hold.AggregateID, scope)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrHoldNotFound
		}
		return nil
	})
	return hold, err
}
