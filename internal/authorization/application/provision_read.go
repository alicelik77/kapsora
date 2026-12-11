package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// GetForProvision uses only the authorization.manage grant and its original
// scope. A caller with read scope for A and manage scope for B cannot render A.
func (s *Service) GetForProvision(ctx context.Context, rc identity.RequestContext, id uuid.UUID, operation string) (AuthorizationView, error) {
	var out AuthorizationView
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		view, err := s.reloadAuthorization(ctx, tx, rc.TenantID, id, scopeOf(rc, PermissionManage, operation))
		out = view
		return err
	})
	return out, err
}
