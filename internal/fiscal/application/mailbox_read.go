package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

type MailboxDetail struct {
	Mailbox   Mailbox
	Entries   []MailboxEntry
	ActiveRun *MailboxRun
}
type MailboxEvent struct {
	ID                               uuid.UUID
	EntryID, EnvelopeID, RunID       *uuid.UUID
	Action                           string
	PriorState, NewState, FixtureSet string
	FixtureVersion                   int
	SHA256                           string
	AttemptNo                        *int
	ActorID                          uuid.UUID
	ObservedAt                       time.Time
	SyntheticReceivedAt              *time.Time
}
type MailboxEventPage struct {
	Items      []MailboxEvent
	NextCursor *string
}
type mockHistoryCursor struct {
	Version         int `json:"v"`
	Tenant, Mailbox uuid.UUID
	MailboxVersion  int64
	Limit           int
	ObservedAt      time.Time
	ID              uuid.UUID
}

func (m *MailboxService) visibleEntries(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, box Mailbox) ([]MailboxEntry, error) {
	rows, err := tx.Query(ctx, `SELECT id,mailbox_id,envelope_id,document_id,expected_ettn,sequence_no,encode(raw_sha256,'hex'),fixture_key,outcome,attempt_count,coalesce(safe_error_code,''),synthetic_received_at,next_eligible_at,inbox_id,continuation_after FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 ORDER BY sequence_no`, rc.TenantID, box.ID)
	if err != nil {
		return nil, err
	}
	entries := []MailboxEntry{}
	for rows.Next() {
		var e MailboxEntry
		if err = rows.Scan(&e.ID, &e.MailboxID, &e.EnvelopeID, &e.DocumentID, &e.ETTN, &e.Sequence, &e.SHA256, &e.FixtureKey, &e.Outcome, &e.AttemptCount, &e.SafeErrorCode, &e.SyntheticReceivedAt, &e.NextEligibleAt, &e.InboxID, &e.ContinuationAfter); err != nil {
			break
		}
		entries = append(entries, e)
	}
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, e := range entries {
		if err = m.inbox.sourceAllowed(ctx, tx, rc, e.DocumentID); err != nil {
			return nil, ErrMockMailbox
		}
		var storedHash string
		if err = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, e.DocumentID).Scan(&storedHash); err != nil || storedHash != e.SHA256 {
			return nil, ErrMockMailbox
		}
		if e.InboxID != nil {
			var sourceID uuid.UUID
			err = tx.QueryRow(ctx, `SELECT document_id FROM fiscal.review_inbox WHERE tenant_id=$1 AND id=$2`, rc.TenantID, *e.InboxID).Scan(&sourceID)
			if err != nil {
				return nil, ErrMockMailbox
			}
			if err = m.inbox.sourceAllowed(ctx, tx, rc, sourceID); err != nil {
				return nil, ErrMockMailbox
			}
		}
	}
	return entries, nil
}
func (m *MailboxService) Get(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (MailboxDetail, error) {
	var out MailboxDetail
	err := m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		box, err := m.mailbox(ctx, tx, rc.TenantID, id, false)
		if err != nil {
			return err
		}
		if !mockAuthorized(current, box.ProviderOrganizationID, true) {
			return ErrMockMailbox
		}
		if err = activeProvider(ctx, tx, rc.TenantID, box.ProviderOrganizationID); err != nil {
			return ErrMockMailbox
		}
		entries, err := m.visibleEntries(ctx, tx, current, box)
		if err != nil {
			return err
		}
		out = MailboxDetail{Mailbox: box, Entries: entries}
		run, err := scanMailboxRun(tx.QueryRow(ctx, `SELECT `+runColumns+` FROM fiscal.mock_run WHERE tenant_id=$1 AND mailbox_id=$2 AND status='ACTIVE'`, rc.TenantID, box.ID))
		if err == nil {
			out.ActiveRun = &run
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return nil
	})
	return out, err
}
func (m *MailboxService) History(ctx context.Context, rc identity.RequestContext, boxID uuid.UUID, cursor string, limit int) (MailboxEventPage, error) {
	out := MailboxEventPage{Items: []MailboxEvent{}}
	if limit == 0 {
		limit = 25
	}
	if limit < 1 || limit > 50 {
		return out, ErrInvalid
	}
	err := m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		box, err := m.mailbox(ctx, tx, rc.TenantID, boxID, false)
		if err != nil {
			return err
		}
		if !mockAuthorized(current, box.ProviderOrganizationID, true) {
			return ErrMockMailbox
		}
		if err = activeProvider(ctx, tx, rc.TenantID, box.ProviderOrganizationID); err != nil {
			return ErrMockMailbox
		}
		if _, err = m.visibleEntries(ctx, tx, current, box); err != nil {
			return err
		}
		var afterAt *time.Time
		var afterID *uuid.UUID
		if cursor != "" {
			b, e := m.cursors.DecodeBound(cursor)
			if e != nil {
				return ErrInvalid
			}
			var c mockHistoryCursor
			if e = json.Unmarshal(b, &c); e != nil || c.Version != 1 || c.Tenant != rc.TenantID || c.Mailbox != box.ID || c.Limit != limit || c.ID == uuid.Nil {
				return ErrInvalid
			}
			if c.MailboxVersion != box.RowVersion {
				return ErrMockVersion
			}
			afterAt = &c.ObservedAt
			afterID = &c.ID
		}
		rows, err := tx.Query(ctx, `SELECT id,entry_id,envelope_id,run_id,action,coalesce(prior_state,''),coalesce(new_state,''),fixture_set,fixture_version,coalesce(encode(raw_sha256,'hex'),''),attempt_no,actor_id,observed_at,synthetic_received_at FROM fiscal.mock_event WHERE tenant_id=$1 AND mailbox_id=$2 AND ($3::timestamptz IS NULL OR (observed_at,id)<($3::timestamptz,$4::uuid)) ORDER BY observed_at DESC,id DESC LIMIT $5`, rc.TenantID, box.ID, afterAt, afterID, limit+1)
		if err != nil {
			return err
		}
		for rows.Next() {
			var e MailboxEvent
			if err = rows.Scan(&e.ID, &e.EntryID, &e.EnvelopeID, &e.RunID, &e.Action, &e.PriorState, &e.NewState, &e.FixtureSet, &e.FixtureVersion, &e.SHA256, &e.AttemptNo, &e.ActorID, &e.ObservedAt, &e.SyntheticReceivedAt); err != nil {
				break
			}
			out.Items = append(out.Items, e)
		}
		rows.Close()
		if err != nil {
			return err
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
			last := out.Items[len(out.Items)-1]
			b, _ := json.Marshal(mockHistoryCursor{Version: 1, Tenant: rc.TenantID, Mailbox: box.ID, MailboxVersion: box.RowVersion, Limit: limit, ObservedAt: last.ObservedAt, ID: last.ID})
			v := m.cursors.EncodeBound(b)
			out.NextCursor = &v
		}
		return nil
	})
	return out, err
}
