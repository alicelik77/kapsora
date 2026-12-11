package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// CheckStoredImportResultAccess prevents a replay receipt from outliving the
// caller's current provider, document, and retained invoice disclosure grants.
// The idempotency middleware has already authenticated the same actor and key.
func (s *Service) CheckStoredImportResultAccess(ctx context.Context, rc identity.RequestContext, documentID, provider uuid.UUID) error {
	if documentID == uuid.Nil || provider == uuid.Nil {
		return ErrInvalid
	}
	return s.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		if !allowed(current, PermissionImport, provider) {
			return ErrForbidden
		}
		// Check the requested logical document first. A stored receipt for a
		// duplicate upload must not reveal the older source when this new one
		// is no longer disclosable.
		if err = s.sourceAllowed(ctx, tx, current, documentID); err != nil {
			return err
		}
		var original uuid.UUID
		err = tx.QueryRow(ctx, `SELECT i.document_id FROM document.object d JOIN fiscal.review_inbox i ON i.tenant_id=d.tenant_id AND i.raw_sha256=d.sha256 AND i.provider_organization_id=$3 JOIN directory.tenant_organization p ON p.tenant_id=i.tenant_id AND p.id=i.provider_organization_id WHERE d.tenant_id=$1 AND d.id=$2 AND d.owner_tenant_organization_id=$3 AND p.relationship_role='PROVIDER' AND p.status='ACTIVE'`, rc.TenantID, documentID, provider).Scan(&original)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return s.sourceAllowed(ctx, tx, current, original)
	})
}
