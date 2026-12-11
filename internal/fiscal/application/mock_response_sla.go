package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
	"github.com/celikbros/kapsora/internal/workflow/application"
)

const MockSLAPolicyVersion = 1
const mockSLADuration = 192 * time.Hour
const mockSLAReminder = 24 * time.Hour

var ErrMockDeadline = errors.New("synthetic fiscal response deadline reached")
var ErrMockClock = errors.New("synthetic fiscal clock conflict")

type MockResponseSLA struct {
	ID            uuid.UUID  `json:"id"`
	InboxID       uuid.UUID  `json:"inboxId"`
	MailboxID     uuid.UUID  `json:"mailboxId"`
	EntryID       uuid.UUID  `json:"entryId"`
	WorkItemID    uuid.UUID  `json:"workItemId"`
	PolicyVersion int        `json:"policyVersion"`
	ReceivedAt    time.Time  `json:"receivedAt"`
	ReminderAt    time.Time  `json:"reminderAt"`
	DueAt         time.Time  `json:"dueAt"`
	RemindedAt    *time.Time `json:"remindedAt,omitempty"`
	OverdueAt     *time.Time `json:"overdueAt,omitempty"`
	ClosedAt      *time.Time `json:"closedAt,omitempty"`
	CloseReason   string     `json:"closeReason,omitempty"`
	RowVersion    int64      `json:"rowVersion"`
}
type MockMailboxClock struct {
	MailboxID   uuid.UUID  `json:"mailboxId"`
	CurrentUTC  time.Time  `json:"currentUtc"`
	EffectiveAt time.Time  `json:"effectiveAt"`
	AdvancedTo  *time.Time `json:"advancedTo,omitempty"`
	RowVersion  int64      `json:"rowVersion"`
}

func (s *MockSLAService) GetClock(ctx context.Context, rc identity.RequestContext, mailboxID uuid.UUID) (MockMailboxClock, error) {
	return s.getClock(ctx, rc, mailboxID, false)
}
func (s *MockSLAService) getClock(ctx context.Context, rc identity.RequestContext, mailboxID uuid.UUID, mutation bool) (MockMailboxClock, error) {
	out := MockMailboxClock{MailboxID: mailboxID}
	if err := s.runtime(); err != nil {
		return out, err
	}
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.inbox.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		var provider uuid.UUID
		err = tx.QueryRow(ctx, `SELECT provider_organization_id FROM fiscal.mock_mailbox WHERE tenant_id=$1 AND id=$2`, rc.TenantID, mailboxID).Scan(&provider)
		if err != nil {
			return ErrMockMailbox
		}
		if !mockAuthorized(current, provider, true) || mutation && !mockAuthorized(current, provider, false) {
			return ErrMockMailbox
		}
		if err = activeProvider(ctx, tx, rc.TenantID, provider); err != nil {
			return err
		}
		if err = s.checkMailboxSourcesTx(ctx, tx, current, mailboxID, false); err != nil {
			return err
		}
		out.CurrentUTC = s.now().UTC()
		var advanced time.Time
		err = tx.QueryRow(ctx, `SELECT advanced_to,row_version FROM fiscal.mock_mailbox_clock WHERE tenant_id=$1 AND mailbox_id=$2`, rc.TenantID, mailboxID).Scan(&advanced, &out.RowVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			out.RowVersion = 0
			out.EffectiveAt = out.CurrentUTC
			return nil
		}
		if err != nil {
			return err
		}
		out.AdvancedTo = &advanced
		out.EffectiveAt = advanced
		return nil
	})
	return out, err
}

// AuthorizeClockReplay rechecks the current actor, mailbox and every enrolled
// source before an idempotency layer returns a stored clock-advance receipt.
func (s *MockSLAService) AuthorizeClockReplay(ctx context.Context, rc identity.RequestContext, mailboxID uuid.UUID) error {
	_, err := s.getClock(ctx, rc, mailboxID, true)
	return err
}

type MockSLAService struct {
	inbox   *Service
	due     application.FiscalDuePort
	enabled func() bool
	now     func() time.Time
}

func NewMockSLAService(inbox *Service, due application.FiscalDuePort, enabled func() bool, now func() time.Time) (*MockSLAService, error) {
	if inbox == nil || due == nil || enabled == nil {
		return nil, errors.New("synthetic SLA requires inbox, workflow and runtime gate")
	}
	if now == nil {
		now = time.Now
	}
	return &MockSLAService{inbox: inbox, due: due, enabled: enabled, now: now}, nil
}
func (s *MockSLAService) runtime() error {
	if !s.enabled() {
		return ErrMockResponse
	}
	return nil
}
func (s *MockSLAService) clockTx(ctx context.Context, tx pgx.Tx, tenant, mailbox uuid.UUID) (time.Time, error) {
	var advanced time.Time
	err := tx.QueryRow(ctx, `SELECT advanced_to FROM fiscal.mock_mailbox_clock WHERE tenant_id=$1 AND mailbox_id=$2 FOR SHARE`, tenant, mailbox).Scan(&advanced)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, ErrMockClock
	}
	if err != nil {
		return time.Time{}, err
	}
	return advanced, nil
}
func (s *MockSLAService) loadTx(ctx context.Context, tx pgx.Tx, tenant, inbox uuid.UUID, lock bool) (MockResponseSLA, error) {
	q := `SELECT id,inbox_id,mailbox_id,entry_id,work_item_id,policy_version,received_at,reminder_at,due_at,reminded_at,overdue_at,closed_at,coalesce(close_reason,''),row_version FROM fiscal.mock_response_sla WHERE tenant_id=$1 AND inbox_id=$2 AND policy_version=1`
	if lock {
		q += " FOR UPDATE"
	}
	var v MockResponseSLA
	err := tx.QueryRow(ctx, q, tenant, inbox).Scan(&v.ID, &v.InboxID, &v.MailboxID, &v.EntryID, &v.WorkItemID, &v.PolicyVersion, &v.ReceivedAt, &v.ReminderAt, &v.DueAt, &v.RemindedAt, &v.OverdueAt, &v.ClosedAt, &v.CloseReason, &v.RowVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrMockResponseIneligible
	}
	return v, err
}
func (s *MockSLAService) startTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, box Mailbox, entry MailboxEntry, item Item) error {
	if err := s.runtime(); err != nil {
		return err
	}
	if item.ProfileID != "TICARIFATURA" {
		return nil
	}
	fixture, _, err := mock.Lookup(entry.FixtureKey)
	if err != nil || fixture.SHA256 != entry.SHA256 || !fixture.SyntheticReceivedAt.Equal(entry.SyntheticReceivedAt) || fixture.ETTN != item.XMLUUID || box.FixtureSet != mock.FixtureSet || box.FixtureVersion != mock.FixtureVersion {
		return ErrMockConflict
	}
	var prior uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM fiscal.mock_response_sla WHERE tenant_id=$1 AND inbox_id=$2 AND policy_version=1`, rc.TenantID, item.ID).Scan(&prior)
	if err == nil {
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	due := entry.SyntheticReceivedAt.UTC().Add(mockSLADuration)
	_, err = tx.Exec(ctx, `INSERT INTO fiscal.mock_mailbox_clock(tenant_id,mailbox_id,advanced_to,updated_by) VALUES($1,$2,$3,$4) ON CONFLICT(tenant_id,mailbox_id) DO NOTHING`, rc.TenantID, box.ID, entry.SyntheticReceivedAt.UTC(), rc.Principal.ActorID)
	if err != nil {
		return err
	}
	work, err := s.due.RaiseFiscalDueTx(ctx, tx, rc.TenantID, item.ID, due)
	if err != nil {
		return err
	}
	var id uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO fiscal.mock_response_sla(tenant_id,inbox_id,mailbox_id,entry_id,work_item_id,received_at,reminder_at,due_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(tenant_id,inbox_id,policy_version) DO NOTHING RETURNING id`, rc.TenantID, item.ID, box.ID, entry.ID, work, entry.SyntheticReceivedAt.UTC(), due.Add(-mockSLAReminder), due).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_sla_event(tenant_id,sla_id,action,actor_id,occurred_at) VALUES($1,$2,'START',$3,$4)`, rc.TenantID, id, rc.Principal.ActorID, entry.SyntheticReceivedAt.UTC())
	return err
}
func (s *MockSLAService) checkTx(ctx context.Context, tx pgx.Tx, tenant, inbox uuid.UUID) error {
	v, err := s.loadTx(ctx, tx, tenant, inbox, true)
	if err != nil {
		return err
	}
	now, err := s.clockTx(ctx, tx, tenant, v.MailboxID)
	if err != nil {
		return err
	}
	if !now.Before(v.DueAt) {
		return ErrMockDeadline
	}
	return nil
}
func (s *MockSLAService) closeTx(ctx context.Context, tx pgx.Tx, tenant, inbox uuid.UUID, reason string) error {
	v, err := s.loadTx(ctx, tx, tenant, inbox, true)
	if err != nil {
		return err
	}
	if v.ClosedAt != nil {
		return nil
	}
	now, err := s.clockTx(ctx, tx, tenant, v.MailboxID)
	if err != nil {
		return err
	}
	if err = s.due.CloseFiscalDueTx(ctx, tx, tenant, inbox, reason, s.now().UTC()); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE fiscal.mock_response_sla SET closed_at=$3,close_reason=$4,row_version=row_version+1 WHERE tenant_id=$1 AND id=$2 AND closed_at IS NULL`, tenant, v.ID, now, reason)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_sla_event(tenant_id,sla_id,action,occurred_at) VALUES($1,$2,'CLOSE',$3)`, tenant, v.ID, now)
	return err
}

// VisibleFiscalResponseTx is called by workflow before any work-item projection.
// It reuses fiscal's current grant and retained-source boundary in that same tx.
func (s *MockSLAService) VisibleFiscalResponseTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, inboxID uuid.UUID) (bool, bool, error) {
	if err := s.runtime(); err != nil {
		return false, false, nil
	}
	current, err := s.inbox.current(ctx, tx, rc)
	if err != nil {
		return false, false, err
	}
	item, err := s.inbox.get(ctx, tx, current, inboxID, false)
	if err != nil {
		return false, false, nil
	}
	if current.App != identity.AppBackoffice || !allowed(current, PermissionMockManage, item.ProviderOrganizationID) || !allowed(current, PermissionRead, item.ProviderOrganizationID) {
		return false, false, nil
	}
	if err = activeProvider(ctx, tx, rc.TenantID, item.ProviderOrganizationID); err != nil {
		return false, false, nil
	}
	var document uuid.UUID
	var hash string
	var due time.Time
	var mailbox uuid.UUID
	err = tx.QueryRow(ctx, `SELECT e.document_id,encode(e.raw_sha256,'hex'),s.due_at,s.mailbox_id FROM fiscal.mock_response_sla s JOIN fiscal.mock_entry e ON e.tenant_id=s.tenant_id AND e.id=s.entry_id WHERE s.tenant_id=$1 AND s.inbox_id=$2 AND s.policy_version=1`, rc.TenantID, inboxID).Scan(&document, &hash, &due, &mailbox)
	if err != nil || hash != item.RawSHA256 {
		return false, false, nil
	}
	if err = s.inbox.sourceAllowed(ctx, tx, current, document); err != nil {
		return false, false, nil
	}
	var actual string
	err = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, document).Scan(&actual)
	if err != nil || actual != hash {
		return false, false, nil
	}
	now, err := s.clockTx(ctx, tx, rc.TenantID, mailbox)
	if err != nil {
		return false, false, err
	}
	return true, !now.Before(due), nil
}

func (s *MockSLAService) Get(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID) (MockResponseSLA, error) {
	var out MockResponseSLA
	if err := s.runtime(); err != nil {
		return out, err
	}
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		visible, _, e := s.VisibleFiscalResponseTx(ctx, tx, rc, inboxID)
		if e != nil {
			return e
		}
		if !visible {
			return ErrMockResponse
		}
		out, e = s.loadTx(ctx, tx, rc.TenantID, inboxID, false)
		return e
	})
	return out, err
}

// SweepMailbox records each reminder/deadline once at the controlled mailbox time.
// It never decides the commercial response or sends a transport message.
func (s *MockSLAService) SweepMailbox(ctx context.Context, rc identity.RequestContext, mailboxID uuid.UUID) error {
	if err := s.runtime(); err != nil {
		return err
	}
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.inbox.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		return s.sweepMailboxTx(ctx, tx, current, mailboxID)
	})
}

// SweepPending is a bounded scheduler page for one tenant. Its cursor is the
// last examined mailbox ID, including a mailbox whose current actor/source was
// revoked, so a revoked first mailbox cannot starve later work.
func (s *MockSLAService) SweepPending(ctx context.Context, tenant uuid.UUID, authority ResponseActorAuthority, after uuid.UUID, limit int) (uuid.UUID, int, error) {
	if err := s.runtime(); err != nil {
		return uuid.Nil, 0, err
	}
	if authority == nil || tenant == uuid.Nil {
		return uuid.Nil, 0, ErrForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	type candidate struct{ id, actor uuid.UUID }
	var candidates []candidate
	rc := identity.RequestContext{TenantID: tenant}
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `SELECT DISTINCT m.id,m.created_by FROM fiscal.mock_mailbox m JOIN fiscal.mock_response_sla s ON s.tenant_id=m.tenant_id AND s.mailbox_id=m.id JOIN fiscal.mock_mailbox_clock c ON c.tenant_id=m.tenant_id AND c.mailbox_id=m.id WHERE m.tenant_id=$1 AND m.id>$2 AND s.closed_at IS NULL AND (s.reminded_at IS NULL AND s.reminder_at<=c.advanced_to OR s.overdue_at IS NULL AND s.due_at<=c.advanced_to) ORDER BY m.id LIMIT $3`, tenant, after, limit)
		if e != nil {
			return e
		}
		for rows.Next() {
			var c candidate
			if e = rows.Scan(&c.id, &c.actor); e != nil {
				rows.Close()
				return e
			}
			candidates = append(candidates, c)
		}
		e = rows.Err()
		rows.Close()
		return e
	})
	if err != nil {
		return uuid.Nil, 0, err
	}
	var next uuid.UUID
	for _, c := range candidates {
		next = c.id
		err = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
			if e := documentgraph.Lock(ctx, tx, tenant); e != nil {
				return e
			}
			actor, e := authority.ResolveResponseActorTx(ctx, tx, tenant, c.actor)
			if e != nil {
				return e
			}
			if actor.TenantID != tenant || actor.Principal.ActorID != c.actor {
				return identity.ErrPermissionDenied
			}
			return s.sweepMailboxTx(ctx, tx, actor, c.id)
		})
		if errors.Is(err, identity.ErrPermissionDenied) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrMockMailbox) || errors.Is(err, ErrMockResponse) {
			continue
		}
		if err != nil {
			return next, len(candidates), err
		}
	}
	return next, len(candidates), nil
}

func (s *MockSLAService) sweepMailboxTx(ctx context.Context, tx pgx.Tx, current identity.RequestContext, mailboxID uuid.UUID) error {
	rc := current
	var provider uuid.UUID
	var err error
	err = tx.QueryRow(ctx, `SELECT provider_organization_id FROM fiscal.mock_mailbox WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, rc.TenantID, mailboxID).Scan(&provider)
	if err != nil {
		return ErrMockMailbox
	}
	if !mockAuthorized(current, provider, false) || !allowed(current, PermissionRead, provider) {
		return ErrForbidden
	}
	if err = activeProvider(ctx, tx, rc.TenantID, provider); err != nil {
		return err
	}
	now, err := s.clockTx(ctx, tx, rc.TenantID, mailboxID)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT inbox_id FROM fiscal.mock_response_sla WHERE tenant_id=$1 AND mailbox_id=$2 AND closed_at IS NULL AND (reminded_at IS NULL AND reminder_at<=$3 OR overdue_at IS NULL AND due_at<=$3) ORDER BY inbox_id`, rc.TenantID, mailboxID, now)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		visible, _, e := s.VisibleFiscalResponseTx(ctx, tx, current, id)
		if e != nil {
			return e
		}
		if !visible {
			return ErrMockResponse
		}
		v, e := s.loadTx(ctx, tx, rc.TenantID, id, true)
		if e != nil {
			return e
		}
		if v.ClosedAt != nil {
			continue
		}
		if v.RemindedAt == nil && !now.Before(v.ReminderAt) {
			_, e = tx.Exec(ctx, `UPDATE fiscal.mock_response_sla SET reminded_at=$3,row_version=row_version+1 WHERE tenant_id=$1 AND id=$2 AND reminded_at IS NULL`, rc.TenantID, v.ID, now)
			if e != nil {
				return e
			}
			_, e = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_sla_event(tenant_id,sla_id,action,occurred_at,actor_id) VALUES($1,$2,'REMINDER',$3,$4)`, rc.TenantID, v.ID, now, current.Principal.ActorID)
			if e != nil {
				return e
			}
		}
		if v.OverdueAt == nil && !now.Before(v.DueAt) {
			_, e = tx.Exec(ctx, `UPDATE fiscal.mock_response_sla SET overdue_at=$3,row_version=row_version+1 WHERE tenant_id=$1 AND id=$2 AND overdue_at IS NULL`, rc.TenantID, v.ID, now)
			if e != nil {
				return e
			}
			_, e = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_sla_event(tenant_id,sla_id,action,occurred_at,actor_id) VALUES($1,$2,'OVERDUE',$3,$4)`, rc.TenantID, v.ID, now, current.Principal.ActorID)
			if e != nil {
				return e
			}
		}
	}
	return nil
}

// AdvanceClock is an explicit, audited scenario step. It changes only this mailbox.
func (s *MockSLAService) AdvanceClock(ctx context.Context, rc identity.RequestContext, mailbox uuid.UUID, expected int64, to time.Time) (MockMailboxClock, error) {
	if err := s.runtime(); err != nil {
		return MockMailboxClock{}, err
	}
	out := MockMailboxClock{MailboxID: mailbox}
	var advanced time.Time
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.inbox.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		var provider uuid.UUID
		err = tx.QueryRow(ctx, `SELECT provider_organization_id FROM fiscal.mock_mailbox WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, rc.TenantID, mailbox).Scan(&provider)
		if err != nil {
			return ErrMockMailbox
		}
		if !mockAuthorized(current, provider, false) || !allowed(current, PermissionRead, provider) {
			return ErrForbidden
		}
		if err = activeProvider(ctx, tx, rc.TenantID, provider); err != nil {
			return err
		}
		if err = s.checkMailboxSourcesTx(ctx, tx, current, mailbox, true); err != nil {
			return err
		}
		var prior time.Time
		var version int64
		err = tx.QueryRow(ctx, `SELECT advanced_to,row_version FROM fiscal.mock_mailbox_clock WHERE tenant_id=$1 AND mailbox_id=$2 FOR UPDATE`, rc.TenantID, mailbox).Scan(&prior, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMockClock
		} else if err != nil {
			return err
		}
		if version != expected || !to.After(prior) || to.After(prior.Add(30*24*time.Hour)) {
			return ErrMockClock
		}
		err = tx.QueryRow(ctx, `UPDATE fiscal.mock_mailbox_clock SET advanced_to=$3,row_version=row_version+1,updated_at=$4,updated_by=$5 WHERE tenant_id=$1 AND mailbox_id=$2 RETURNING advanced_to`, rc.TenantID, mailbox, to.UTC(), s.now(), rc.Principal.ActorID).Scan(&advanced)
		if err != nil {
			return err
		}
		out.CurrentUTC = s.now().UTC()
		out.EffectiveAt = advanced
		out.AdvancedTo = &advanced
		out.RowVersion = version + 1
		_, err = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_sla_event(tenant_id,sla_id,action,actor_id,occurred_at) SELECT $1,id,'CLOCK_ADVANCE',$3,$4 FROM fiscal.mock_response_sla WHERE tenant_id=$1 AND mailbox_id=$2`, rc.TenantID, mailbox, rc.Principal.ActorID, advanced)
		if err != nil {
			return err
		}
		return s.inbox.record(ctx, tx, current, "fiscal.mock.clock.advance", mailbox, map[string]any{"clock_version": version + 1, "advanced_to": advanced})
	})
	return out, err
}

func (s *MockSLAService) checkMailboxSourcesTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, mailbox uuid.UUID, requireEntry bool) error {
	rows, err := tx.Query(ctx, `SELECT document_id,encode(raw_sha256,'hex') FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 ORDER BY sequence_no`, rc.TenantID, mailbox)
	if err != nil {
		return err
	}
	type binding struct {
		id   uuid.UUID
		hash string
	}
	var entries []binding
	for rows.Next() {
		var b binding
		if err = rows.Scan(&b.id, &b.hash); err != nil {
			rows.Close()
			return err
		}
		entries = append(entries, b)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if requireEntry && len(entries) == 0 {
		return ErrMockMailbox
	}
	for _, b := range entries {
		if err = s.inbox.sourceAllowed(ctx, tx, rc, b.id); err != nil {
			return err
		}
		var actual string
		if err = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, b.id).Scan(&actual); err != nil {
			return err
		}
		if actual != b.hash {
			return ErrMockMailbox
		}
	}
	return nil
}
