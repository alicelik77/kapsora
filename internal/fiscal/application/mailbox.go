package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/fiscal/gateway"
	"github.com/celikbros/kapsora/internal/fiscal/intake"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

const PermissionMockManage = "fiscal.mock.manage"

var ErrMockMailbox = errors.New("synthetic fiscal mailbox unavailable")
var ErrMockConflict = errors.New("synthetic fiscal mailbox conflict")
var ErrMockVersion = errors.New("synthetic fiscal mailbox version mismatch")
var ErrMockBusy = errors.New("synthetic fiscal mailbox busy")
var ErrMockBackoff = errors.New("synthetic fiscal mailbox retry not eligible")
var ErrMockLease = errors.New("synthetic fiscal mailbox lease lost")

type MailboxService struct {
	inbox   *Service
	gateway gateway.Port
	now     func() time.Time
	cursors *httpx.CursorCodec
	sla     *MockSLAService
}

func (m *MailboxService) AttachMockSLA(sla *MockSLAService) { m.sla = sla }

func NewMailboxService(inbox *Service, port gateway.Port, now func() time.Time, cursors *httpx.CursorCodec) (*MailboxService, error) {
	if inbox == nil || port == nil || cursors == nil {
		return nil, errors.New("synthetic fiscal mailbox requires inbox and gateway")
	}
	if now == nil {
		now = time.Now
	}
	return &MailboxService{inbox: inbox, gateway: port, now: now, cursors: cursors}, nil
}

type Mailbox struct {
	ID, ProviderOrganizationID uuid.UUID
	FixtureSet                 string
	FixtureVersion             int
	Enabled                    bool
	CommittedSequence          int
	CommittedContinuation      string `json:"-"`
	RowVersion                 int64
	CreatedAt, UpdatedAt       time.Time
}
type MailboxEntry struct {
	ID, MailboxID, EnvelopeID, DocumentID, ETTN uuid.UUID
	Sequence                                    int
	SHA256, FixtureKey, Outcome, SafeErrorCode  string
	ContinuationAfter                           string `json:"-"`
	SyntheticReceivedAt                         time.Time
	AttemptCount                                int
	NextEligibleAt                              *time.Time
	InboxID                                     *uuid.UUID
}
type MailboxRun struct {
	ID, MailboxID, ActorID     uuid.UUID
	LeaseToken                 uuid.UUID `json:"-"`
	MailboxVersion             int64
	RequestKey                 string `json:"-"`
	PageSize, StartingSequence int
	EndingSequence             *int
	StartingContinuation       string `json:"-"`
	Status, SafeErrorCode      string
	LeaseExpiresAt, CreatedAt  time.Time
	FinishedAt                 *time.Time
}

func mockAuthorized(rc identity.RequestContext, provider uuid.UUID, read bool) bool {
	if rc.App != identity.AppBackoffice || !allowed(rc, PermissionMockManage, provider) {
		return false
	}
	if read {
		return allowed(rc, PermissionRead, provider)
	}
	return allowed(rc, PermissionImport, provider)
}
func (m *MailboxService) current(ctx context.Context, tx pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
	return m.inbox.current(ctx, tx, rc)
}
func (m *MailboxService) withTx(ctx context.Context, rc identity.RequestContext, fn func(pgx.Tx) error) error {
	return m.inbox.transaction(ctx, rc, fn)
}
func activeProvider(ctx context.Context, tx pgx.Tx, tenant, provider uuid.UUID) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT relationship_role='PROVIDER' AND status='ACTIVE' FROM directory.tenant_organization WHERE tenant_id=$1 AND id=$2 FOR SHARE`, tenant, provider).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMockMailbox
	}
	if err != nil {
		return err
	}
	if !ok {
		return ErrMockMailbox
	}
	return nil
}
func (m *MailboxService) mailbox(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, lock bool) (Mailbox, error) {
	q := `SELECT id,provider_organization_id,fixture_set,fixture_version,enabled,committed_sequence,committed_continuation,row_version,created_at,updated_at FROM fiscal.mock_mailbox WHERE tenant_id=$1 AND id=$2`
	if lock {
		q += " FOR UPDATE"
	}
	var v Mailbox
	err := tx.QueryRow(ctx, q, tenant, id).Scan(&v.ID, &v.ProviderOrganizationID, &v.FixtureSet, &v.FixtureVersion, &v.Enabled, &v.CommittedSequence, &v.CommittedContinuation, &v.RowVersion, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrMockMailbox
	}
	return v, err
}
func (m *MailboxService) event(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, box Mailbox, entry *MailboxEntry, run *MailboxRun, action, prior, next string) error {
	var entryID, envelopeID, runID any
	var hash, receipt any
	var attempt any
	var keyHash any
	if entry != nil {
		entryID = entry.ID
		envelopeID = entry.EnvelopeID
		hash, _ = hex.DecodeString(entry.SHA256)
		receipt = entry.SyntheticReceivedAt
		attempt = entry.AttemptCount
	}
	if run != nil {
		runID = run.ID
		sum := sha256.Sum256([]byte(run.RequestKey))
		keyHash = sum[:]
	}
	_, err := tx.Exec(ctx, `INSERT INTO fiscal.mock_event(tenant_id,mailbox_id,entry_id,envelope_id,action,prior_state,new_state,fixture_set,fixture_version,raw_sha256,attempt_no,run_id,request_key_hash,actor_id,observed_at,synthetic_received_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`, rc.TenantID, box.ID, entryID, envelopeID, action, prior, next, box.FixtureSet, box.FixtureVersion, hash, attempt, runID, keyHash, rc.Principal.ActorID, m.now(), receipt)
	return err
}
func (m *MailboxService) Create(ctx context.Context, rc identity.RequestContext, provider uuid.UUID) (Mailbox, error) {
	var out Mailbox
	if !mockAuthorized(rc, provider, false) {
		return out, ErrForbidden
	}
	err := m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		if !mockAuthorized(current, provider, false) {
			return ErrForbidden
		}
		if err = activeProvider(ctx, tx, rc.TenantID, provider); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO fiscal.mock_mailbox(tenant_id,provider_organization_id,fixture_set,fixture_version,created_by) VALUES($1,$2,$3,$4,$5) ON CONFLICT(tenant_id,provider_organization_id,fixture_set,fixture_version) DO NOTHING RETURNING id,provider_organization_id,fixture_set,fixture_version,enabled,committed_sequence,committed_continuation,row_version,created_at,updated_at`, rc.TenantID, provider, mock.FixtureSet, mock.FixtureVersion, rc.Principal.ActorID).Scan(&out.ID, &out.ProviderOrganizationID, &out.FixtureSet, &out.FixtureVersion, &out.Enabled, &out.CommittedSequence, &out.CommittedContinuation, &out.RowVersion, &out.CreatedAt, &out.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMockConflict
		}
		if err != nil {
			return err
		}
		return m.event(ctx, tx, current, out, nil, nil, "MAILBOX_CREATE", "", "ENABLED")
	})
	return out, err
}
func (m *MailboxService) Enroll(ctx context.Context, rc identity.RequestContext, boxID uuid.UUID, version int64, fixtureKey string, documentID uuid.UUID) (MailboxEntry, error) {
	var out MailboxEntry
	f, _, err := mock.Lookup(fixtureKey)
	if err != nil {
		return out, err
	}
	if documentID == uuid.Nil || boxID == uuid.Nil || version < 1 {
		return out, ErrInvalid
	}
	if rc.App != identity.AppBackoffice || !rc.Has(PermissionMockManage) || !rc.Has(PermissionImport) {
		return out, ErrForbidden
	}
	raw, err := m.inbox.source.FiscalSourceOpenBytes(ctx, rc, documentID, 2<<20)
	if err != nil {
		return out, ErrSource
	}
	p, err := intake.Parse(raw, intake.Limits{MaxBytes: 2 << 20})
	if err != nil {
		return out, err
	}
	if p.RawSHA256 != f.SHA256 || p.UUID != f.ETTN.String() {
		return out, ErrMockConflict
	}
	err = m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		box, err := m.mailbox(ctx, tx, rc.TenantID, boxID, true)
		if err != nil {
			return err
		}
		if !mockAuthorized(current, box.ProviderOrganizationID, false) || !box.Enabled {
			return ErrForbidden
		}
		if err = activeProvider(ctx, tx, rc.TenantID, box.ProviderOrganizationID); err != nil {
			return err
		}
		var owned bool
		err = tx.QueryRow(ctx, `SELECT coalesce(owner_tenant_organization_id=$3,false) FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, documentID, box.ProviderOrganizationID).Scan(&owned)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSource
		}
		if err != nil {
			return err
		}
		if !owned {
			return ErrSource
		}
		var storedHash string
		var storedBytes int64
		if err = tx.QueryRow(ctx, `SELECT encode(sha256,'hex'),byte_size FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, documentID).Scan(&storedHash, &storedBytes); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrSource
			}
			return err
		}
		if storedHash != p.RawSHA256 || storedBytes != int64(len(raw)) {
			return ErrSource
		}
		if err = m.inbox.sourceAllowed(ctx, tx, current, documentID); err != nil {
			return err
		}
		var existing MailboxEntry
		err = tx.QueryRow(ctx, `SELECT id,mailbox_id,envelope_id,document_id,expected_ettn,sequence_no,encode(raw_sha256,'hex'),fixture_key,outcome,attempt_count,coalesce(safe_error_code,''),synthetic_received_at,next_eligible_at,inbox_id,continuation_after FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 AND envelope_id=$3 FOR UPDATE`, rc.TenantID, box.ID, f.EnvelopeID).Scan(&existing.ID, &existing.MailboxID, &existing.EnvelopeID, &existing.DocumentID, &existing.ETTN, &existing.Sequence, &existing.SHA256, &existing.FixtureKey, &existing.Outcome, &existing.AttemptCount, &existing.SafeErrorCode, &existing.SyntheticReceivedAt, &existing.NextEligibleAt, &existing.InboxID, &existing.ContinuationAfter)
		if err == nil {
			if err = m.inbox.sourceAllowed(ctx, tx, current, existing.DocumentID); err != nil {
				return err
			}
			if existing.SHA256 != f.SHA256 || existing.ETTN != f.ETTN || existing.FixtureKey != f.Key {
				return ErrMockConflict
			}
			out = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if box.RowVersion != version {
			return ErrMockVersion
		}
		var active bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fiscal.mock_run WHERE tenant_id=$1 AND mailbox_id=$2 AND status='ACTIVE')`, rc.TenantID, box.ID).Scan(&active)
		if err != nil {
			return err
		}
		if active {
			return ErrMockBusy
		}
		var next int
		err = tx.QueryRow(ctx, `SELECT coalesce(max(sequence_no),0)+1 FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2`, rc.TenantID, box.ID).Scan(&next)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO fiscal.mock_entry(tenant_id,mailbox_id,sequence_no,envelope_id,document_id,raw_sha256,expected_ettn,synthetic_received_at,fixture_key) VALUES($1,$2,$3,$4,$5,decode($6,'hex'),$7,$8,$9) RETURNING id`, rc.TenantID, box.ID, next, f.EnvelopeID, documentID, f.SHA256, f.ETTN, f.SyntheticReceivedAt, f.Key).Scan(&out.ID)
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				return ErrMockConflict
			}
			return err
		}
		out.MailboxID = box.ID
		out.Sequence = next
		out.EnvelopeID = f.EnvelopeID
		out.DocumentID = documentID
		out.ETTN = f.ETTN
		out.SHA256 = f.SHA256
		out.FixtureKey = f.Key
		out.Outcome = "REGISTERED"
		out.SyntheticReceivedAt = f.SyntheticReceivedAt
		_, err = tx.Exec(ctx, `UPDATE fiscal.mock_mailbox SET row_version=row_version+1,updated_at=$3 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, box.ID, m.now())
		if err != nil {
			return err
		}
		return m.event(ctx, tx, current, box, &out, nil, "ENROLL", "", "REGISTERED")
	})
	return out, err
}
