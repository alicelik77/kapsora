package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/gateway"
	"github.com/celikbros/kapsora/internal/fiscal/intake"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
)

func scanMailboxRun(row interface{ Scan(...any) error }) (MailboxRun, error) {
	var v MailboxRun
	err := row.Scan(&v.ID, &v.MailboxID, &v.MailboxVersion, &v.ActorID, &v.RequestKey, &v.PageSize, &v.StartingSequence, &v.EndingSequence, &v.StartingContinuation, &v.LeaseToken, &v.LeaseExpiresAt, &v.Status, &v.SafeErrorCode, &v.CreatedAt, &v.FinishedAt)
	return v, err
}

const runColumns = `id,mailbox_id,mailbox_version,actor_id,request_key,request_page_size,starting_sequence,ending_sequence,starting_continuation,lease_token,lease_expires_at,status,coalesce(safe_error_code,''),created_at,finished_at`

func (m *MailboxService) claim(ctx context.Context, rc identity.RequestContext, boxID uuid.UUID, expected int64, key string, pageSize int) (Mailbox, MailboxRun, bool, error) {
	var box Mailbox
	var run MailboxRun
	replay := false
	err := m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		box, err = m.mailbox(ctx, tx, rc.TenantID, boxID, true)
		if err != nil {
			return err
		}
		if !mockAuthorized(current, box.ProviderOrganizationID, false) || !box.Enabled {
			return ErrForbidden
		}
		if err = activeProvider(ctx, tx, rc.TenantID, box.ProviderOrganizationID); err != nil {
			return err
		}
		run, err = scanMailboxRun(tx.QueryRow(ctx, `SELECT `+runColumns+` FROM fiscal.mock_run WHERE tenant_id=$1 AND mailbox_id=$2 AND request_key=$3`, rc.TenantID, boxID, key))
		if err == nil {
			if run.ActorID != rc.Principal.ActorID || run.MailboxVersion != expected || run.PageSize != pageSize {
				return ErrMockConflict
			}
			if err = m.checkRunSources(ctx, tx, current, box, run); err != nil {
				return err
			}
			if run.Status == "ACTIVE" {
				return ErrMockBusy
			}
			replay = true
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if box.RowVersion != expected {
			return ErrMockVersion
		}
		var priorID uuid.UUID
		var expires time.Time
		err = tx.QueryRow(ctx, `SELECT id,lease_expires_at FROM fiscal.mock_run WHERE tenant_id=$1 AND mailbox_id=$2 AND status='ACTIVE' FOR UPDATE`, rc.TenantID, boxID).Scan(&priorID, &expires)
		if err == nil {
			if m.now().Before(expires) {
				return ErrMockBusy
			}
			_, err = tx.Exec(ctx, `UPDATE fiscal.mock_run SET status='INTERRUPTED',safe_error_code='LEASE_EXPIRED',finished_at=$3 WHERE tenant_id=$1 AND id=$2 AND status='ACTIVE'`, rc.TenantID, priorID, m.now())
			if err != nil {
				return err
			}
			if err = m.event(ctx, tx, current, box, nil, nil, "LEASE_RECOVER", "ACTIVE", "INTERRUPTED"); err != nil {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var attempts int
		var next *time.Time
		err = tx.QueryRow(ctx, `SELECT attempt_count,next_eligible_at FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 AND sequence_no=$3`, rc.TenantID, boxID, box.CommittedSequence+1).Scan(&attempts, &next)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if attempts >= 5 || next != nil && m.now().Before(*next) {
			return ErrMockBackoff
		}
		run = MailboxRun{ID: uuid.New(), MailboxID: boxID, MailboxVersion: expected, ActorID: rc.Principal.ActorID, RequestKey: key, PageSize: pageSize, StartingSequence: box.CommittedSequence, StartingContinuation: box.CommittedContinuation, LeaseToken: uuid.New(), LeaseExpiresAt: m.now().Add(2 * time.Minute), Status: "ACTIVE", CreatedAt: m.now()}
		_, err = tx.Exec(ctx, `INSERT INTO fiscal.mock_run(id,tenant_id,mailbox_id,mailbox_version,actor_id,request_key,request_page_size,starting_sequence,starting_continuation,lease_token,lease_expires_at,status,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'ACTIVE',$12)`, run.ID, rc.TenantID, boxID, expected, rc.Principal.ActorID, key, pageSize, run.StartingSequence, run.StartingContinuation, run.LeaseToken, run.LeaseExpiresAt, run.CreatedAt)
		if err != nil {
			return err
		}
		return m.event(ctx, tx, current, box, nil, &run, "RUN_CLAIM", "", "ACTIVE")
	})
	return box, run, replay, err
}
func (m *MailboxService) checkRunSources(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, box Mailbox, run MailboxRun) error {
	_ = run
	_, err := m.visibleEntries(ctx, tx, rc, box)
	return err
}
func (m *MailboxService) fail(ctx context.Context, rc identity.RequestContext, box Mailbox, run MailboxRun, code string, transient bool) error {
	return m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		currentBox, err := m.mailbox(ctx, tx, rc.TenantID, box.ID, true)
		if err != nil {
			return err
		}
		if !mockAuthorized(current, currentBox.ProviderOrganizationID, false) {
			return ErrForbidden
		}
		var status string
		err = tx.QueryRow(ctx, `SELECT status FROM fiscal.mock_run WHERE tenant_id=$1 AND id=$2 AND lease_token=$3 FOR UPDATE`, rc.TenantID, run.ID, run.LeaseToken).Scan(&status)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMockLease
			}
			return err
		}
		if status != "ACTIVE" {
			return ErrMockLease
		}
		if transient {
			var entry MailboxEntry
			err = tx.QueryRow(ctx, `SELECT id,envelope_id,document_id,expected_ettn,sequence_no,encode(raw_sha256,'hex'),fixture_key,outcome,attempt_count,synthetic_received_at FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 AND sequence_no=$3 FOR UPDATE`, rc.TenantID, box.ID, currentBox.CommittedSequence+1).Scan(&entry.ID, &entry.EnvelopeID, &entry.DocumentID, &entry.ETTN, &entry.Sequence, &entry.SHA256, &entry.FixtureKey, &entry.Outcome, &entry.AttemptCount, &entry.SyntheticReceivedAt)
			if err == nil {
				old := entry.Outcome
				entry.AttemptCount++
				seconds := 1 << min(entry.AttemptCount, 8)
				if seconds > 300 {
					seconds = 300
				}
				next := m.now().Add(time.Duration(seconds) * time.Second)
				_, err = tx.Exec(ctx, `UPDATE fiscal.mock_entry SET outcome='RETRY_PENDING',attempt_count=$3,next_eligible_at=$4,safe_error_code=$5,observed_at=$6 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, entry.ID, entry.AttemptCount, next, code, m.now())
				if err != nil {
					return err
				}
				if err = m.event(ctx, tx, current, currentBox, &entry, &run, "RETRY_PENDING", old, "RETRY_PENDING"); err != nil {
					return err
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE fiscal.mock_run SET status='FAILED',safe_error_code=$3,finished_at=$4 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, run.ID, code, m.now())
		if err != nil {
			return err
		}
		return m.event(ctx, tx, current, currentBox, nil, &run, "RUN_FAIL", "ACTIVE", "FAILED")
	})
}
func (m *MailboxService) finalizeEntry(ctx context.Context, rc identity.RequestContext, box Mailbox, run MailboxRun, e gateway.Envelope, parsed intake.Invoice, rawBytes int) error {
	return m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		currentBox, err := m.mailbox(ctx, tx, rc.TenantID, box.ID, true)
		if err != nil {
			return err
		}
		if !mockAuthorized(current, currentBox.ProviderOrganizationID, false) {
			return ErrForbidden
		}
		var runStatus string
		var lease time.Time
		err = tx.QueryRow(ctx, `SELECT status,lease_expires_at FROM fiscal.mock_run WHERE tenant_id=$1 AND id=$2 AND lease_token=$3 FOR UPDATE`, rc.TenantID, run.ID, run.LeaseToken).Scan(&runStatus, &lease)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMockLease
			}
			return err
		}
		if runStatus != "ACTIVE" || !m.now().Before(lease) {
			return ErrMockLease
		}
		var entry MailboxEntry
		err = tx.QueryRow(ctx, `SELECT id,envelope_id,document_id,expected_ettn,sequence_no,encode(raw_sha256,'hex'),fixture_key,outcome,attempt_count,synthetic_received_at FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 AND id=$3 FOR UPDATE`, rc.TenantID, box.ID, e.EntryID).Scan(&entry.ID, &entry.EnvelopeID, &entry.DocumentID, &entry.ETTN, &entry.Sequence, &entry.SHA256, &entry.FixtureKey, &entry.Outcome, &entry.AttemptCount, &entry.SyntheticReceivedAt)
		if err != nil {
			return err
		}
		if entry.EnvelopeID != e.EnvelopeID || entry.DocumentID != e.DocumentID || entry.ETTN != e.ETTN || entry.SHA256 != e.SHA256 || entry.Sequence != e.Sequence || e.AdapterKind != "SYNTHETIC" {
			return ErrMockConflict
		}
		if err = m.inbox.sourceAllowed(ctx, tx, current, entry.DocumentID); err != nil {
			return err
		}
		if entry.Outcome == "IMPORTED" || entry.Outcome == "DUPLICATE" || entry.Outcome == "CONFLICT" {
			return nil
		}
		old := entry.Outcome
		item, created, importErr := m.inbox.importParsedTx(ctx, tx, current, entry.DocumentID, currentBox.ProviderOrganizationID, parsed, rawBytes)
		outcome := "IMPORTED"
		code := ""
		var inboxID *uuid.UUID
		switch {
		case importErr == nil:
			inboxID = &item.ID
			if !created {
				outcome = "DUPLICATE"
			}
		case errors.Is(importErr, ErrConflict):
			outcome = "CONFLICT"
			code = "ETTN_HASH_CONFLICT"
		default:
			return importErr
		}
		var target any
		if inboxID != nil {
			target = *inboxID
		}
		command, err := tx.Exec(ctx, `UPDATE fiscal.mock_entry SET outcome=$3,attempt_count=attempt_count+1,next_eligible_at=NULL,safe_error_code=$4,inbox_id=$5,continuation_after=$6,observed_at=$7 WHERE tenant_id=$1 AND id=$2 AND attempt_count<5`, rc.TenantID, entry.ID, outcome, nullableCode(code), target, e.ContinuationAfter, m.now())
		if err != nil {
			return err
		}
		if command.RowsAffected() != 1 {
			return ErrMockBackoff
		}
		entry.AttemptCount++
		entry.Outcome = outcome
		action := outcome
		if outcome == "IMPORTED" {
			action = "IMPORT"
		}
		if err = m.event(ctx, tx, current, currentBox, &entry, &run, action, old, outcome); err != nil {
			return err
		}
		if inboxID != nil && m.sla != nil {
			if err = m.sla.startTx(ctx, tx, current, currentBox, entry, item); err != nil {
				return err
			}
		}
		for {
			var seq int
			var continuation string
			err = tx.QueryRow(ctx, `SELECT sequence_no,continuation_after FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 AND sequence_no=$3 AND outcome IN('IMPORTED','DUPLICATE','CONFLICT')`, rc.TenantID, box.ID, currentBox.CommittedSequence+1).Scan(&seq, &continuation)
			if errors.Is(err, pgx.ErrNoRows) {
				break
			}
			if err != nil {
				return err
			}
			currentBox.CommittedSequence = seq
			currentBox.CommittedContinuation = continuation
		}
		_, err = tx.Exec(ctx, `UPDATE fiscal.mock_mailbox SET committed_sequence=$3,committed_continuation=$4,row_version=row_version+1,updated_at=$5 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, box.ID, currentBox.CommittedSequence, currentBox.CommittedContinuation, m.now())
		return err
	})
}
func nullableCode(code string) any {
	if code == "" {
		return nil
	}
	return code
}
func (m *MailboxService) finish(ctx context.Context, rc identity.RequestContext, box Mailbox, run MailboxRun) (MailboxRun, error) {
	err := m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		currentBox, err := m.mailbox(ctx, tx, rc.TenantID, box.ID, true)
		if err != nil {
			return err
		}
		if !mockAuthorized(current, currentBox.ProviderOrganizationID, false) {
			return ErrForbidden
		}
		var status string
		err = tx.QueryRow(ctx, `SELECT status FROM fiscal.mock_run WHERE tenant_id=$1 AND id=$2 AND lease_token=$3 FOR UPDATE`, rc.TenantID, run.ID, run.LeaseToken).Scan(&status)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMockLease
			}
			return err
		}
		if status != "ACTIVE" {
			return ErrMockLease
		}
		end := currentBox.CommittedSequence
		_, err = tx.Exec(ctx, `UPDATE fiscal.mock_run SET status='COMPLETE',ending_sequence=$3,finished_at=$4 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, run.ID, end, m.now())
		if err != nil {
			return err
		}
		run.Status = "COMPLETE"
		run.EndingSequence = &end
		now := m.now()
		run.FinishedAt = &now
		return m.event(ctx, tx, current, currentBox, nil, &run, "RUN_COMPLETE", "ACTIVE", "COMPLETE")
	})
	return run, err
}

// Poll claims one bounded run, fetches outside database locks, and commits
// each envelope with the review import in one tenant transaction.
func (m *MailboxService) Poll(ctx context.Context, rc identity.RequestContext, boxID uuid.UUID, expected int64, key string, pageSize int) (MailboxRun, error) {
	var zero MailboxRun
	if pageSize == 0 {
		pageSize = 10
	}
	if pageSize < 1 || pageSize > 25 || len(key) < 16 || len(key) > 128 || expected < 1 {
		return zero, ErrInvalid
	}
	box, run, replay, err := m.claim(ctx, rc, boxID, expected, key, pageSize)
	if err != nil {
		return zero, err
	}
	if replay {
		return run, nil
	}
	result, err := m.gateway.FetchInbox(ctx, gateway.FetchRequest{TenantID: rc.TenantID, MailboxID: boxID, FixtureSet: box.FixtureSet, FixtureVersion: box.FixtureVersion, Continuation: run.StartingContinuation, PageSize: pageSize})
	if err != nil {
		transient := errors.Is(err, mock.ErrUnavailable)
		_ = m.fail(ctx, rc, box, run, map[bool]string{true: "TRANSPORT_UNAVAILABLE", false: "TRANSPORT_FAILURE"}[transient], transient)
		return zero, err
	}
	expectedSeq := run.StartingSequence + 1
	for _, e := range result.Envelopes {
		if e.Sequence != expectedSeq || e.ContinuationAfter == "" || e.SHA256 == "" {
			_ = m.fail(ctx, rc, box, run, "TRANSPORT_CONTRACT", false)
			return zero, ErrMockConflict
		}
		expectedSeq++
		raw, openErr := m.inbox.source.FiscalSourceOpenBytes(ctx, rc, e.DocumentID, 2<<20)
		if openErr != nil {
			_ = m.fail(ctx, rc, box, run, "SOURCE_UNAVAILABLE", false)
			return zero, ErrSource
		}
		parsed, parseErr := intake.Parse(raw, intake.Limits{MaxBytes: 2 << 20})
		if parseErr != nil || parsed.RawSHA256 != e.SHA256 || parsed.UUID != e.ETTN.String() {
			_ = m.fail(ctx, rc, box, run, "SOURCE_INTEGRITY", false)
			return zero, ErrSource
		}
		if err = m.finalizeEntry(ctx, rc, box, run, e, parsed, len(raw)); err != nil {
			_ = m.fail(ctx, rc, box, run, "SOURCE_OR_AUTHORITY", false)
			return zero, err
		}
	}
	return m.finish(ctx, rc, box, run)
}
func (m *MailboxService) Retry(ctx context.Context, rc identity.RequestContext, boxID uuid.UUID, expected int64, key string, pageSize int) (MailboxRun, error) {
	return m.Poll(ctx, rc, boxID, expected, key, pageSize)
}
