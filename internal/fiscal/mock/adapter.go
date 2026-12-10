package mock

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/fiscal/gateway"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

var ErrContinuation = errors.New("synthetic fiscal continuation invalid")
var ErrMailbox = errors.New("synthetic fiscal mailbox unavailable")
var ErrUnavailable = errors.New("synthetic fiscal transport temporarily unavailable")

type Fault func(context.Context, gateway.FetchRequest) error
type Adapter struct {
	Pool    *pgxpool.Pool
	Cursors *httpx.CursorCodec
	Fault   Fault
}
type continuation struct {
	Version               int `json:"v"`
	TenantID, MailboxID   uuid.UUID
	FixtureSet            string
	FixtureVersion, After int
}

func (a *Adapter) encode(r gateway.FetchRequest, after int) string {
	b, _ := json.Marshal(continuation{Version: 1, TenantID: r.TenantID, MailboxID: r.MailboxID, FixtureSet: r.FixtureSet, FixtureVersion: r.FixtureVersion, After: after})
	return a.Cursors.EncodeBound(b)
}
func (a *Adapter) decode(r gateway.FetchRequest) (int, error) {
	if r.Continuation == "" {
		return 0, nil
	}
	b, err := a.Cursors.DecodeBound(r.Continuation)
	if err != nil {
		return 0, ErrContinuation
	}
	var c continuation
	if err = json.Unmarshal(b, &c); err != nil || c.Version != 1 || c.TenantID != r.TenantID || c.MailboxID != r.MailboxID || c.FixtureSet != r.FixtureSet || c.FixtureVersion != r.FixtureVersion || c.After < 0 {
		return 0, ErrContinuation
	}
	return c.After, nil
}
func (a *Adapter) FetchInbox(ctx context.Context, r gateway.FetchRequest) (gateway.FetchResult, error) {
	out := gateway.FetchResult{Envelopes: []gateway.Envelope{}}
	if a == nil || a.Pool == nil || a.Cursors == nil || r.TenantID == uuid.Nil || r.MailboxID == uuid.Nil || r.PageSize < 1 || r.PageSize > 25 || r.FixtureSet != FixtureSet || r.FixtureVersion != FixtureVersion {
		return out, ErrContinuation
	}
	after, err := a.decode(r)
	if err != nil {
		return out, err
	}
	if a.Fault != nil {
		if err = a.Fault(ctx, r); err != nil {
			return out, err
		}
	}
	err = db.WithTenantTx(ctx, a.Pool, db.TenantContext{TenantID: r.TenantID}, func(ctx context.Context, tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fiscal.mock_mailbox WHERE tenant_id=$1 AND id=$2 AND fixture_set=$3 AND fixture_version=$4 AND enabled)`, r.TenantID, r.MailboxID, r.FixtureSet, r.FixtureVersion).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrMailbox
		}
		rows, err := tx.Query(ctx, `SELECT id,envelope_id,document_id,expected_ettn,sequence_no,encode(raw_sha256,'hex'),synthetic_received_at FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 AND sequence_no>$3 ORDER BY sequence_no LIMIT $4`, r.TenantID, r.MailboxID, after, r.PageSize)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e gateway.Envelope
			if err = rows.Scan(&e.EntryID, &e.EnvelopeID, &e.DocumentID, &e.ETTN, &e.Sequence, &e.SHA256, &e.SyntheticReceivedAt); err != nil {
				return err
			}
			e.AdapterKind = "SYNTHETIC"
			e.ContinuationAfter = a.encode(r, e.Sequence)
			out.Envelopes = append(out.Envelopes, e)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if len(out.Envelopes) > 0 {
			out.NextContinuation = out.Envelopes[len(out.Envelopes)-1].ContinuationAfter
		} else {
			out.NextContinuation = r.Continuation
		}
		return nil
	})
	return out, err
}
func (a *Adapter) GetStatus(ctx context.Context, r gateway.StatusRequest) (gateway.Status, error) {
	var out gateway.Status
	if a == nil || a.Pool == nil || r.TenantID == uuid.Nil || r.MailboxID == uuid.Nil || r.EnvelopeID == uuid.Nil {
		return out, ErrMailbox
	}
	err := db.WithTenantTx(ctx, a.Pool, db.TenantContext{TenantID: r.TenantID}, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT envelope_id,outcome,observed_at FROM fiscal.mock_entry WHERE tenant_id=$1 AND mailbox_id=$2 AND envelope_id=$3`, r.TenantID, r.MailboxID, r.EnvelopeID).Scan(&out.EnvelopeID, &out.Outcome, &out.ObservedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return gateway.Status{}, ErrMailbox
	}
	return out, err
}

var _ gateway.Port = (*Adapter)(nil)
