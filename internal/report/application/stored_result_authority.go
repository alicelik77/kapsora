package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/report/authority"
	"github.com/celikbros/kapsora/internal/report/domain"
)

// CheckCreateExportStoredResultAccess checks the original command scope against
// current grants before a queued-export receipt is replayed.
func (s *Service) CheckCreateExportStoredResultAccess(rc identity.RequestContext,
	providerID *uuid.UUID, kind string,
) error {
	if !authority.For(rc, PermissionExport).Allows(providerID) {
		return ErrProviderScope
	}
	if domain.SensitiveKind(kind) && !authority.For(rc, PermissionExportSensitive).Allows(providerID) {
		return ErrExportSensitive
	}
	return nil
}

// CheckDownloadExportStoredResultAccess checks the stored export after the
// idempotency claim's possible lock wait. It deliberately requires the command
// permission alone; report.read is unrelated to a download receipt.
func (s *Service) CheckDownloadExportStoredResultAccess(ctx context.Context,
	rc identity.RequestContext, id uuid.UUID,
) error {
	if id == uuid.Nil {
		return ErrExportNotFound
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		export, err := s.repo.GetExport(ctx, tx, rc.TenantID, id, nil,
			authority.For(rc, PermissionExport).IDs())
		if err != nil {
			return err
		}
		if domain.SensitiveKind(export.Kind) &&
			!authority.For(rc, PermissionExportSensitive).Allows(export.ProviderOrganizationID) {
			return ErrExportSensitive
		}
		return downloadableOrError(export, s.now().UTC())
	})
}
