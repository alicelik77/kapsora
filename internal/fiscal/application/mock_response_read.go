package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

type MockResponseEvent struct {
	ID                                       uuid.UUID
	Action, PriorStatus, NewStatus, SafeCode string
	ContentRevision                          int
	ActorID                                  uuid.UUID
	OccurredAt                               time.Time
	ReceiptID                                *uuid.UUID
}

type MockResponseAvailability struct {
	Eligible   bool
	ReasonCode string
	Response   *MockResponse
}

func (s *MockResponseService) InspectInbox(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID) (MockResponseAvailability, error) {
	var out MockResponseAvailability
	if e := s.runtime(); e != nil {
		return out, e
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		item, e := s.inbox.get(ctx, tx, current, inboxID, false)
		if e != nil {
			return ErrMockResponse
		}
		if current.App != identity.AppBackoffice || !allowed(current, PermissionMockManage, item.ProviderOrganizationID) || !allowed(current, PermissionRead, item.ProviderOrganizationID) {
			return ErrMockResponse
		}
		var id uuid.UUID
		e = tx.QueryRow(ctx, `SELECT id FROM fiscal.mock_response WHERE tenant_id=$1 AND inbox_id=$2`, rc.TenantID, inboxID).Scan(&id)
		if e == nil {
			r, loadErr := s.load(ctx, tx, rc.TenantID, id, false)
			if loadErr != nil {
				return loadErr
			}
			if loadErr = s.source(ctx, tx, current, r); loadErr != nil {
				return loadErr
			}
			out.Eligible = true
			out.Response = &r
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if item.ProfileID != "TICARIFATURA" {
			out.ReasonCode = "BASIC_PROFILE"
			return nil
		}
		_, e = s.eligible(ctx, tx, current, inboxID)
		if errors.Is(e, ErrMockResponseIneligible) {
			out.ReasonCode = "NOT_CATALOGUED"
			return nil
		}
		if e != nil {
			return e
		}
		out.Eligible = true
		return nil
	})
	return out, e
}

func (s *MockResponseService) GetByInbox(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID) (MockResponse, error) {
	var out MockResponse
	if e := s.runtime(); e != nil {
		return out, e
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		var id uuid.UUID
		e = tx.QueryRow(ctx, `SELECT id FROM fiscal.mock_response WHERE tenant_id=$1 AND inbox_id=$2`, rc.TenantID, inboxID).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrMockResponse
		}
		if e != nil {
			return e
		}
		out, e = s.load(ctx, tx, rc.TenantID, id, false)
		if e != nil {
			return e
		}
		if current.App != identity.AppBackoffice || !allowed(current, PermissionMockManage, out.ProviderOrganizationID) || !allowed(current, PermissionRead, out.ProviderOrganizationID) {
			return ErrMockResponse
		}
		return s.source(ctx, tx, current, out)
	})
	return out, e
}

func (s *MockResponseService) History(ctx context.Context, rc identity.RequestContext, id uuid.UUID) ([]MockResponseEvent, error) {
	out := []MockResponseEvent{}
	if e := s.runtime(); e != nil {
		return out, e
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		r, e := s.load(ctx, tx, rc.TenantID, id, false)
		if e != nil {
			return e
		}
		if current.App != identity.AppBackoffice || !allowed(current, PermissionMockManage, r.ProviderOrganizationID) || !allowed(current, PermissionRead, r.ProviderOrganizationID) {
			return ErrMockResponse
		}
		if e = s.source(ctx, tx, current, r); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT id,action,coalesce(prior_status,''),new_status,content_revision,actor_id,occurred_at,coalesce(safe_code,''),receipt_id FROM fiscal.mock_response_event WHERE tenant_id=$1 AND response_id=$2 ORDER BY occurred_at DESC,id DESC LIMIT 50`, rc.TenantID, id)
		if e != nil {
			return e
		}
		for rows.Next() {
			var event MockResponseEvent
			if e = rows.Scan(&event.ID, &event.Action, &event.PriorStatus, &event.NewStatus, &event.ContentRevision, &event.ActorID, &event.OccurredAt, &event.SafeCode, &event.ReceiptID); e != nil {
				break
			}
			out = append(out, event)
		}
		rows.Close()
		if e != nil {
			return e
		}
		return rows.Err()
	})
	return out, e
}

func (s *MockResponseService) CheckStoredResultAccess(ctx context.Context, rc identity.RequestContext, id uuid.UUID, permission string) error {
	if e := s.runtime(); e != nil {
		return e
	}
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		r, e := s.load(ctx, tx, rc.TenantID, id, false)
		if e != nil {
			return e
		}
		if !responseAuthorized(current, r.ProviderOrganizationID, permission) {
			return ErrMockResponse
		}
		return s.source(ctx, tx, current, r)
	})
}

// RetryDelivery is an explicit operator retry after the persisted backoff.
// The send still goes through worker-style current actor and source checks.
func (s *MockResponseService) RetryDelivery(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64) (MockResponse, error) {
	var out MockResponse
	if e := s.runtime(); e != nil {
		return out, e
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		out, e = s.load(ctx, tx, rc.TenantID, id, true)
		if e != nil {
			return e
		}
		if !responseAuthorized(current, out.ProviderOrganizationID, PermissionMockResponseApprove) {
			return ErrForbidden
		}
		if e = s.source(ctx, tx, current, out); e != nil {
			return e
		}
		if out.RowVersion != expected {
			return ErrMockResponseVersion
		}
		if out.Status != "APPROVED" {
			return ErrMockResponseConflict
		}
		if out.AttemptCount >= 10 || out.NextEligibleAt != nil && s.now().Before(*out.NextEligibleAt) {
			return ErrMockResponseBackoff
		}
		return nil
	})
	if e != nil {
		return out, e
	}
	if e = s.DispatchMockResponse(ctx, rc.TenantID, id); e != nil {
		return out, e
	}
	return s.Get(ctx, rc, id)
}
