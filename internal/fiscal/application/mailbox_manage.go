package application

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
)

type MailboxPage struct {
	Items      []Mailbox
	NextCursor *string
}

type mailboxListCursor struct {
	Version  int        `json:"v"`
	Tenant   uuid.UUID  `json:"t"`
	Provider *uuid.UUID `json:"p"`
	Limit    int        `json:"l"`
	LastID   uuid.UUID  `json:"i"`
}

func (m *MailboxService) List(ctx context.Context, rc identity.RequestContext, provider *uuid.UUID, cursor string, limit int) (MailboxPage, error) {
	out := MailboxPage{Items: []Mailbox{}}
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 50 || provider != nil && *provider == uuid.Nil {
		return out, ErrInvalid
	}
	var after uuid.UUID
	if cursor != "" {
		payload, err := m.cursors.DecodeBound(cursor)
		if err != nil {
			return out, ErrInvalid
		}
		var c mailboxListCursor
		if json.Unmarshal(payload, &c) != nil || c.Version != 1 || c.Tenant != rc.TenantID || c.Limit != limit || c.LastID == uuid.Nil || (c.Provider == nil) != (provider == nil) || c.Provider != nil && *c.Provider != *provider {
			return out, ErrInvalid
		}
		after = c.LastID
	}
	err := m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, err := m.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		if current.App != identity.AppBackoffice || !current.Has(PermissionMockManage) || !current.Has(PermissionRead) {
			return ErrForbidden
		}
		if provider != nil && !mockAuthorized(current, *provider, true) {
			return ErrForbidden
		}
		for len(out.Items) <= limit {
			rows, e := tx.Query(ctx, `SELECT id,provider_organization_id,fixture_set,fixture_version,enabled,committed_sequence,committed_continuation,row_version,created_at,updated_at FROM fiscal.mock_mailbox WHERE tenant_id=$1 AND ($2::uuid IS NULL OR id<$2) AND ($3::uuid IS NULL OR provider_organization_id=$3) ORDER BY id DESC LIMIT 101`, rc.TenantID, nullID(after), provider)
			if e != nil {
				return e
			}
			batch := []Mailbox{}
			for rows.Next() {
				var b Mailbox
				if e = rows.Scan(&b.ID, &b.ProviderOrganizationID, &b.FixtureSet, &b.FixtureVersion, &b.Enabled, &b.CommittedSequence, &b.CommittedContinuation, &b.RowVersion, &b.CreatedAt, &b.UpdatedAt); e != nil {
					break
				}
				batch = append(batch, b)
			}
			rows.Close()
			if e != nil {
				return e
			}
			if e = rows.Err(); e != nil {
				return e
			}
			for _, b := range batch {
				after = b.ID
				if !mockAuthorized(current, b.ProviderOrganizationID, true) {
					continue
				}
				if activeProvider(ctx, tx, rc.TenantID, b.ProviderOrganizationID) != nil {
					continue
				}
				if _, e = m.visibleEntries(ctx, tx, current, b); e != nil {
					if errors.Is(e, ErrMockMailbox) {
						continue
					}
					return e
				}
				out.Items = append(out.Items, b)
				if len(out.Items) > limit {
					break
				}
			}
			if len(batch) < 101 || len(out.Items) > limit {
				break
			}
		}
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
			last := out.Items[len(out.Items)-1].ID
			payload, _ := json.Marshal(mailboxListCursor{Version: 1, Tenant: rc.TenantID, Provider: provider, Limit: limit, LastID: last})
			v := m.cursors.EncodeBound(payload)
			out.NextCursor = &v
		}
		return nil
	})
	return out, err
}

func (m *MailboxService) SetEnabled(ctx context.Context, rc identity.RequestContext, boxID uuid.UUID, expected int64, enabled bool) (Mailbox, error) {
	var box Mailbox
	if boxID == uuid.Nil || expected < 1 {
		return box, ErrInvalid
	}
	err := m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, e := m.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		box, e = m.mailbox(ctx, tx, rc.TenantID, boxID, true)
		if e != nil {
			return e
		}
		if !mockAuthorized(current, box.ProviderOrganizationID, false) {
			return ErrForbidden
		}
		if e = activeProvider(ctx, tx, rc.TenantID, box.ProviderOrganizationID); e != nil {
			return e
		}
		if _, e = m.visibleEntries(ctx, tx, current, box); e != nil {
			return e
		}
		if box.RowVersion != expected {
			return ErrMockVersion
		}
		if box.Enabled == enabled {
			return nil
		}
		var busy bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fiscal.mock_run WHERE tenant_id=$1 AND mailbox_id=$2 AND status='ACTIVE')`, rc.TenantID, boxID).Scan(&busy); e != nil {
			return e
		}
		if busy {
			return ErrMockBusy
		}
		old := "ENABLED"
		next := "DISABLED"
		action := "MAILBOX_DISABLE"
		if enabled {
			old, next, action = "DISABLED", "ENABLED", "MAILBOX_ENABLE"
		}
		box.Enabled = enabled
		box.RowVersion++
		box.UpdatedAt = m.now()
		if _, e = tx.Exec(ctx, `UPDATE fiscal.mock_mailbox SET enabled=$3,row_version=$4,updated_at=$5 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, boxID, enabled, box.RowVersion, box.UpdatedAt); e != nil {
			return e
		}
		return m.event(ctx, tx, current, box, nil, nil, action, old, next)
	})
	return box, err
}

// CheckStoredResultAccess is called before an idempotency receipt is returned.
// It rechecks the current mailbox, provider, and every registered source.
func (m *MailboxService) CheckStoredResultAccess(ctx context.Context, rc identity.RequestContext, boxID uuid.UUID, mutation bool, submittedDocument *uuid.UUID, submittedSHA string) error {
	return m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, e := m.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		box, e := m.mailbox(ctx, tx, rc.TenantID, boxID, false)
		if e != nil {
			return e
		}
		if !mockAuthorized(current, box.ProviderOrganizationID, !mutation) {
			return ErrMockMailbox
		}
		if e = activeProvider(ctx, tx, rc.TenantID, box.ProviderOrganizationID); e != nil {
			return ErrMockMailbox
		}
		if _, e = m.visibleEntries(ctx, tx, current, box); e != nil {
			return e
		}
		if submittedDocument != nil {
			if e = m.inbox.sourceAllowed(ctx, tx, current, *submittedDocument); e != nil {
				return ErrMockMailbox
			}
			var storedHash string
			if e = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, *submittedDocument).Scan(&storedHash); e != nil || storedHash != submittedSHA {
				return ErrMockMailbox
			}
		}
		return nil
	})
}

func (m *MailboxService) CheckStoredCreateAccess(ctx context.Context, rc identity.RequestContext, provider uuid.UUID) error {
	if provider == uuid.Nil {
		return ErrInvalid
	}
	return m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, e := m.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		if !mockAuthorized(current, provider, false) {
			return ErrMockMailbox
		}
		if e = activeProvider(ctx, tx, rc.TenantID, provider); e != nil {
			return ErrMockMailbox
		}
		var id uuid.UUID
		e = tx.QueryRow(ctx, `SELECT id FROM fiscal.mock_mailbox WHERE tenant_id=$1 AND provider_organization_id=$2 AND fixture_set=$3 AND fixture_version=$4`, rc.TenantID, provider, mock.FixtureSet, mock.FixtureVersion).Scan(&id)
		if e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return ErrMockMailbox
			}
			return e
		}
		box, e := m.mailbox(ctx, tx, rc.TenantID, id, false)
		if e != nil {
			return e
		}
		_, e = m.visibleEntries(ctx, tx, current, box)
		return e
	})
}

func (m *MailboxService) CheckCapabilityAccess(ctx context.Context, rc identity.RequestContext) error {
	return m.withTx(ctx, rc, func(tx pgx.Tx) error {
		current, e := m.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		if current.App != identity.AppBackoffice || !current.Has(PermissionMockManage) {
			return ErrForbidden
		}
		return nil
	})
}
