package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/document/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// NewLegalHoldInput names what is being held and why. At least one target is
// required; a hold may name several targets together.
type NewLegalHoldInput struct {
	ObjectID      *uuid.UUID
	PersonID      *uuid.UUID
	AggregateType string
	AggregateID   *uuid.UUID
	Reason        string
}

// PutLegalHold places a hold and records the actor in the same transaction.
// Tenant person holds cover persisted owner and target relations. Restricted
// organization grants cannot place a whole-person hold from association alone.
func (s *Service) PutLegalHold(ctx context.Context, rc identity.RequestContext,
	in NewLegalHoldInput,
) (LegalHoldRecord, error) {
	scope := legalHoldScopeOf(rc)
	if scope.Denied {
		return LegalHoldRecord{}, identity.ErrPermissionDenied
	}
	if err := domain.ValidateLegalHold(in.Reason, in.AggregateType,
		in.ObjectID != nil, in.PersonID != nil, in.AggregateID != nil); err != nil {
		return LegalHoldRecord{}, err
	}

	var out LegalHoldRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.repo.LockRetentionGraph(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		fresh, err := s.currentContextAfterGraphLock(ctx, tx, rc)
		if err != nil {
			return err
		}
		rc = fresh
		scope = legalHoldScopeOf(rc)
		if scope.Denied {
			return identity.ErrPermissionDenied
		}
		// Object targets use the legal-hold management scope, independently of read
		// permission. An out-of-scope object is hidden as not found before insertion
		// or duplicate-target checks can disclose its existence.
		if in.ObjectID != nil {
			object, err := s.repo.GetObject(ctx, tx, rc.TenantID, *in.ObjectID, scope)
			if err != nil {
				return err
			}
			if object.PurgedAt != nil {
				return ErrObjectNotFound
			}
			pending, err := s.repo.PurgePending(ctx, tx, rc.TenantID, object.ID)
			if err != nil {
				return err
			}
			if pending {
				return ErrObjectNotFound
			}
		}
		allowed, err := s.repo.LegalHoldTargetAllowed(ctx, tx, rc.TenantID,
			in.PersonID, in.AggregateType, in.AggregateID, scope)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrObjectNotFound
		}
		out, err = s.repo.CreateLegalHold(ctx, tx, rc.TenantID, NewLegalHoldRow{
			ObjectID: in.ObjectID, PersonID: in.PersonID,
			AggregateType: optionalPtr(in.AggregateType), AggregateID: in.AggregateID,
			Reason: in.Reason, ActorID: actorPtr(rc.Principal.ActorID),
		})
		if err != nil {
			return err
		}
		pendingIDs, err := s.repo.ListPurgePending(ctx, tx, rc.TenantID)
		if err != nil {
			return err
		}
		if len(pendingIDs) > 1000 {
			// A large failed-deletion backlog must not turn the coverage check
			// into an unbounded scan or let an unchecked hold through.
			return ErrObjectNotFound
		}
		for _, pendingID := range pendingIDs {
			held, err := s.repo.HeldByLegalHold(ctx, tx, rc.TenantID, pendingID)
			if err != nil {
				return err
			}
			if held {
				return ErrObjectNotFound
			}
		}
		// The reason is a person's free text and stays out of the detail; what is
		// recorded is which target was held, which is what a report groups by.
		return s.record(ctx, tx, rc, "document.legal_hold.place", holdResource(out),
			map[string]any{
				"legal_hold_id": out.ID, "object_id": in.ObjectID,
				"person_id": in.PersonID, "aggregate_type": in.AggregateType,
				"aggregate_id": in.AggregateID,
			})
	})
	if err != nil {
		return LegalHoldRecord{}, err
	}
	return out, nil
}

// ReleaseLegalHold lifts a hold, after which retention may act on what it covered again.
// Releasing is recorded with who did it: a hold that could be lifted anonymously would be
// no protection at all.
func (s *Service) ReleaseLegalHold(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID, expected int64,
) (LegalHoldRecord, error) {
	scope := legalHoldScopeOf(rc)
	if scope.Denied {
		return LegalHoldRecord{}, identity.ErrPermissionDenied
	}
	var out LegalHoldRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.repo.LockRetentionGraph(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		fresh, err := s.currentContextAfterGraphLock(ctx, tx, rc)
		if err != nil {
			return err
		}
		rc = fresh
		scope = legalHoldScopeOf(rc)
		if scope.Denied {
			return identity.ErrPermissionDenied
		}
		hold, err := s.repo.GetLegalHold(ctx, tx, rc.TenantID, id)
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
		if hold.ReleasedAt != nil {
			return ErrHoldReleased
		}
		if expected > 0 && hold.RowVersion != expected {
			return ErrVersionMismatch
		}
		at := s.now()
		released, err := s.repo.ReleaseLegalHold(ctx, tx, rc.TenantID, id,
			actorPtr(rc.Principal.ActorID), at, hold.RowVersion)
		if err != nil {
			return err
		}
		if !released {
			return ErrVersionMismatch
		}
		hold.ReleasedAt = &at
		hold.ReleasedBy = actorPtr(rc.Principal.ActorID)
		hold.RowVersion++
		out = hold
		return s.record(ctx, tx, rc, "document.legal_hold.release", holdResource(hold),
			map[string]any{
				"legal_hold_id": hold.ID, "object_id": hold.ObjectID,
				"person_id": hold.PersonID, "aggregate_id": hold.AggregateID,
			})
	})
	if err != nil {
		return LegalHoldRecord{}, err
	}
	return out, nil
}

// holdResource is the id the audit row points at: the document when the hold names one,
// otherwise the hold itself, so a resource is never empty.
func holdResource(hold LegalHoldRecord) uuid.UUID {
	if hold.ObjectID != nil {
		return *hold.ObjectID
	}
	return hold.ID
}
