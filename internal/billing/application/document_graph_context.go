package application

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
)

func (s *Service) lockDocumentGraphContext(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext) (identity.RequestContext, error) {
	if err := documentgraph.Lock(ctx, tx, rc.TenantID); err != nil {
		return identity.RequestContext{}, err
	}
	if s.refreshContextTx == nil {
		return rc, nil
	}
	current, err := s.refreshContextTx(ctx, tx, rc)
	if err != nil {
		return identity.RequestContext{}, err
	}
	if current.TenantID != rc.TenantID || current.Principal.ActorID != rc.Principal.ActorID {
		return identity.RequestContext{}, identity.ErrPermissionDenied
	}
	return current, nil
}
