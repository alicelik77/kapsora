package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/creatorsearch"
)

type requestCreatorRepository interface {
	ListRequestCreators(context.Context, pgx.Tx, uuid.UUID, Scope, string, int, int) ([]creatorsearch.Option, error)
}

func (s *Service) ListCreators(ctx context.Context, rc identity.RequestContext, q, cursor string, limit int) (creatorsearch.Page, error) {
	q, offset, limit, err := creatorsearch.Parse(q, cursor, limit)
	if err != nil {
		return creatorsearch.Page{}, err
	}
	repo, ok := s.repo.(requestCreatorRepository)
	if !ok {
		return creatorsearch.Page{}, errors.New("servicerequest: creator repository unavailable")
	}
	var rows []creatorsearch.Option
	err = s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		rows, err = repo.ListRequestCreators(ctx, tx, rc.TenantID, scopeOf(rc, PermissionRead), q, offset, limit+1)
		return err
	})
	if err != nil {
		return creatorsearch.Page{}, err
	}
	return creatorsearch.Build(rows, q, offset, limit), nil
}
