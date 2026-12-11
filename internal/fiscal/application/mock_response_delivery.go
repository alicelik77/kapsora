package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/gateway"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
	"github.com/celikbros/kapsora/internal/platform/outbox"
)

var ErrMockResponseDelivery = errors.New("synthetic response delivery unavailable")
var ErrMockResponseBackoff = errors.New("synthetic response delivery retry not eligible")

type responseDispatchSnapshot struct {
	response MockResponse
	payload  []byte
	digest   [32]byte
}

func (s *MockResponseService) dispatchSnapshot(ctx context.Context, tenant, id uuid.UUID) (responseDispatchSnapshot, error) {
	var snap responseDispatchSnapshot
	rc := identity.RequestContext{TenantID: tenant}
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		r, e := s.load(ctx, tx, tenant, id, false)
		if e != nil {
			return e
		}
		if r.Status != "APPROVED" && r.Status != "ACKNOWLEDGED" {
			return ErrMockResponseConflict
		}
		var payload, digest []byte
		if e = tx.QueryRow(ctx, `SELECT approved_payload,approved_sha256 FROM fiscal.mock_response WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&payload, &digest); e != nil {
			return e
		}
		if len(payload) == 0 || len(digest) != 32 || sha256.Sum256(payload) != [32]byte(digest) {
			return ErrMockResponseConflict
		}
		copy(snap.digest[:], digest)
		snap.payload = payload
		snap.response = r
		return nil
	})
	return snap, err
}

func (s *MockResponseService) reconcile(ctx context.Context, tenant uuid.UUID, snap responseDispatchSnapshot, receipt gateway.ResponseReceipt) error {
	if receipt.Provenance != "SYNTHETIC" || receipt.DeliveryKey != snap.response.DeliveryKey || receipt.PayloadSHA256 != snap.digest {
		return ErrMockResponseConflict
	}
	rc := identity.RequestContext{TenantID: tenant}
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		if e := documentgraph.Lock(ctx, tx, tenant); e != nil {
			return e
		}
		current, e := s.load(ctx, tx, tenant, snap.response.ID, true)
		if e != nil {
			return e
		}
		if current.Status == "ACKNOWLEDGED" {
			if current.ReceiptID != nil && *current.ReceiptID == receipt.ID {
				return nil
			}
			return ErrMockResponseConflict
		}
		if current.Status != "APPROVED" || current.DeliveryKey != receipt.DeliveryKey || current.ApprovedSHA256 != snap.response.ApprovedSHA256 {
			return ErrMockResponseConflict
		}
		_, e = tx.Exec(ctx, `UPDATE fiscal.mock_response_delivery SET receipt_id=$3,acknowledged_at=$4,next_eligible_at=NULL,safe_error_code=NULL WHERE tenant_id=$1 AND response_id=$2 AND receipt_id IS NULL`, tenant, current.ID, receipt.ID, receipt.RecordedAt)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE fiscal.mock_response SET status='ACKNOWLEDGED',row_version=row_version+1,updated_at=$3 WHERE tenant_id=$1 AND id=$2 AND status='APPROVED'`, tenant, current.ID, s.now())
		if e != nil {
			return e
		}
		actor := current.CheckerID
		if actor == nil {
			return ErrMockResponseConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_event(tenant_id,response_id,action,prior_status,new_status,content_revision,actor_id,occurred_at,receipt_id) VALUES($1,$2,'ACKNOWLEDGE','APPROVED','ACKNOWLEDGED',$3,$4,$5,$6) ON CONFLICT DO NOTHING`, tenant, current.ID, current.ContentRevision, *actor, s.now(), receipt.ID)
		if e != nil {
			return e
		}
		if s.sla != nil {
			return s.sla.closeTx(ctx, tx, tenant, current.InboxID, "ACKNOWLEDGED")
		}
		return nil
	})
}
func (s *MockResponseService) deliveryFailed(ctx context.Context, tenant uuid.UUID, snap responseDispatchSnapshot, code string) error {
	rc := identity.RequestContext{TenantID: tenant}
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.load(ctx, tx, tenant, snap.response.ID, true)
		if e != nil {
			return e
		}
		if current.Status != "APPROVED" {
			return nil
		}
		if current.AttemptCount >= 10 {
			return ErrMockResponseBackoff
		}
		attempt := current.AttemptCount + 1
		seconds := 1 << min(attempt, 8)
		if seconds > 300 {
			seconds = 300
		}
		next := s.now().Add(time.Duration(seconds) * time.Second)
		_, e = tx.Exec(ctx, `UPDATE fiscal.mock_response_delivery SET attempt_count=$3,next_eligible_at=$4,safe_error_code=$5 WHERE tenant_id=$1 AND response_id=$2`, tenant, current.ID, attempt, next, code)
		if e != nil {
			return e
		}
		actor := current.CheckerID
		if actor == nil {
			return ErrMockResponseConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_event(tenant_id,response_id,action,prior_status,new_status,content_revision,actor_id,occurred_at,safe_code) VALUES($1,$2,'DELIVERY_RETRY','APPROVED','APPROVED',$3,$4,$5,$6)`, tenant, current.ID, current.ContentRevision, *actor, s.now(), code)
		return e
	})
}
func (s *MockResponseService) sendNew(ctx context.Context, tenant uuid.UUID, snap responseDispatchSnapshot) (gateway.ResponseReceipt, error) {
	var receipt gateway.ResponseReceipt
	if s.authority == nil {
		return receipt, ErrForbidden
	}
	rc := identity.RequestContext{TenantID: tenant}
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		if e := documentgraph.Lock(ctx, tx, tenant); e != nil {
			return e
		}
		if e := s.runtime(); e != nil {
			return e
		}
		current, e := s.load(ctx, tx, tenant, snap.response.ID, true)
		if e != nil {
			return e
		}
		if current.Status != "APPROVED" || current.DeliveryKey != snap.response.DeliveryKey || current.ApprovedSHA256 != snap.response.ApprovedSHA256 {
			return ErrMockResponseConflict
		}
		if e = responseMailboxEnabled(ctx, tx, tenant, current); e != nil {
			return e
		}
		if s.sla != nil {
			if e = s.sla.checkTx(ctx, tx, tenant, current.InboxID); e != nil {
				return e
			}
		}
		if current.AttemptCount >= 10 || current.NextEligibleAt != nil && s.now().Before(*current.NextEligibleAt) {
			return ErrMockResponseBackoff
		}
		if current.SubmitterID == nil || current.CheckerID == nil {
			return ErrMockResponseConflict
		}
		for _, actor := range []struct {
			id         uuid.UUID
			permission string
		}{{current.CreatorID, PermissionMockResponsePrepare}, {*current.SubmitterID, PermissionMockResponsePrepare}, {*current.CheckerID, PermissionMockResponseApprove}} {
			fresh, e := s.authority.ResolveResponseActorTx(ctx, tx, tenant, actor.id)
			if e != nil {
				if errors.Is(e, identity.ErrPermissionDenied) || errors.Is(e, ErrForbidden) {
					return ErrForbidden
				}
				return e
			}
			if fresh.TenantID != tenant || fresh.Principal.ActorID != actor.id || !responseAuthorized(fresh, current.ProviderOrganizationID, actor.permission) {
				return ErrForbidden
			}
			if e = s.source(ctx, tx, fresh, current); e != nil {
				return e
			}
		}
		var sendErr error
		receipt, sendErr = s.port.SendResponseTx(ctx, tx, gateway.ResponseRequest{TenantID: tenant, ResponseID: snap.response.ID, DeliveryKey: snap.response.DeliveryKey, Payload: snap.payload, SHA256: snap.digest})
		return sendErr
	})
	return receipt, err
}

// DispatchMockResponse is the outbox handler's narrow entry point. It first
// reconciles a durable synthetic receipt, including after a lost acknowledgement.
// Only a new send requires current actors, grants, source, and runtime capability.
func (s *MockResponseService) DispatchMockResponse(ctx context.Context, tenant, id uuid.UUID) error {
	snap, e := s.dispatchSnapshot(ctx, tenant, id)
	if e != nil {
		if errors.Is(e, ErrMockResponse) || errors.Is(e, ErrMockResponseConflict) {
			return outbox.Permanent(e)
		}
		return outbox.Transient(e)
	}
	if snap.response.Status == "ACKNOWLEDGED" {
		return nil
	}
	receipt, found, e := s.port.GetResponseReceipt(ctx, tenant, snap.response.DeliveryKey)
	if e != nil {
		return outbox.Transient(ErrMockResponseDelivery)
	}
	if found {
		if e = s.reconcile(ctx, tenant, snap, receipt); e != nil {
			if errors.Is(e, ErrMockResponse) || errors.Is(e, ErrMockResponseConflict) {
				return outbox.Permanent(e)
			}
			return outbox.Transient(e)
		}
		return nil
	}
	if e = s.runtime(); e != nil {
		return outbox.Security(e)
	}
	receipt, e = s.sendNew(ctx, tenant, snap)
	if e != nil {
		if errors.Is(e, ErrMockResponseBackoff) {
			return outbox.RateLimited(e)
		}
		if errors.Is(e, ErrMockResponseConflict) {
			return outbox.Permanent(e)
		}
		if errors.Is(e, ErrForbidden) || errors.Is(e, ErrMockResponse) {
			return outbox.Security(e)
		}
		if persistErr := s.deliveryFailed(ctx, tenant, snap, "TRANSPORT_UNAVAILABLE"); persistErr != nil {
			return outbox.Transient(persistErr)
		}
		return outbox.Transient(ErrMockResponseDelivery)
	}
	if e = s.port.ObserveAcknowledgement(ctx, receipt); e != nil {
		if persistErr := s.deliveryFailed(ctx, tenant, snap, "ACKNOWLEDGEMENT_LOST"); persistErr != nil {
			return outbox.Transient(persistErr)
		}
		return outbox.Transient(ErrMockResponseDelivery)
	}
	if e = s.reconcile(ctx, tenant, snap, receipt); e != nil {
		return outbox.Transient(e)
	}
	return nil
}

// HandleMockResponseApproved accepts only the exact identity-only outbox schema.
// The handler loads approved bytes and current authority from durable state.
func (s *MockResponseService) HandleMockResponseApproved(ctx context.Context, d outbox.Delivery) error {
	if d.Type != MockResponseOutboxType || d.SchemaVersion != 1 || d.AggregateType != "fiscal_mock_response" || d.AggregateID == uuid.Nil || !d.TenantID.Valid || d.TenantID.UUID == uuid.Nil {
		return outbox.Permanent(ErrMockResponseConflict)
	}
	dec := json.NewDecoder(bytes.NewReader(d.Payload))
	first, e := dec.Token()
	if e != nil || first != json.Delim('{') {
		return outbox.Permanent(ErrMockResponseConflict)
	}
	key, e := dec.Token()
	if e != nil || key != "responseId" {
		return outbox.Permanent(ErrMockResponseConflict)
	}
	var id uuid.UUID
	if e = dec.Decode(&id); e != nil || id != d.AggregateID {
		return outbox.Permanent(ErrMockResponseConflict)
	}
	last, e := dec.Token()
	if e != nil || last != json.Delim('}') {
		return outbox.Permanent(ErrMockResponseConflict)
	}
	var extra any
	if e = dec.Decode(&extra); !errors.Is(e, io.EOF) {
		return outbox.Permanent(ErrMockResponseConflict)
	}
	return s.DispatchMockResponse(ctx, d.TenantID.UUID, id)
}
