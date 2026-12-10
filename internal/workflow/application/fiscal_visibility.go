package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/workflow/domain"
)

// FiscalVisibility must refresh fiscal grants and source disclosure in this
// transaction. It returns false for hidden or stale aggregate IDs.
type FiscalVisibility interface {
	VisibleFiscalResponseTx(context.Context, pgx.Tx, identity.RequestContext, uuid.UUID) (bool, bool, error)
}

func (s *Service) AttachFiscalVisibility(g FiscalVisibility) { s.fiscalVisibility = g }

func (s *Service) getItemScoped(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID, scope Scope) (ItemRecord, error) {
	item, err := s.repo.GetItem(ctx, tx, rc.TenantID, id, scope)
	if err != nil {
		return item, err
	}
	if item.AggregateType == fiscalAggregateType {
		if s.fiscalVisibility == nil {
			return ItemRecord{}, ErrWorkItemNotFound
		}
		visible, overdue, e := s.fiscalVisibility.VisibleFiscalResponseTx(ctx, tx, rc, item.AggregateID)
		if e != nil {
			return ItemRecord{}, e
		}
		if !visible {
			return ItemRecord{}, ErrWorkItemNotFound
		}
		active := item.Status == domain.StatusOpen || item.Status == domain.StatusClaimed || item.Status == domain.StatusEscalated
		value := active && overdue
		item.SyntheticOverdue = &value
		kind := "SYNTHETIC_MAILBOX"
		item.ClockKind = &kind
	}
	return item, nil
}
