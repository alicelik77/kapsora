package servicerequestpg

import (
	"context"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/creatorsearch"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
	"github.com/celikbros/kapsora/internal/servicerequest/application"
)

func (Repository) ListRequestCreators(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, scope application.Scope, q string, offset, size int) ([]creatorsearch.Option, error) {
	if offset < 0 || offset > math.MaxInt32 || size < 1 || size > 101 {
		return nil, creatorsearch.ErrInvalidQuery
	}
	rows, err := sqlcgen.New(tx).ListServiceRequestCreators(ctx, sqlcgen.ListServiceRequestCreatorsParams{
		TenantID: tenant, AllowTenant: scope.AllowTenant, ScopeIds: scope.OrganizationIDs,
		AllowedPersonID: optUUID(scope.AllowedPersonID), MemberPersonID: optUUID(scope.MemberPersonID),
		CreatorQ: q, CreatorOffset: int32(offset), CreatorPageSize: int32(size),
	})
	if err != nil {
		return nil, err
	}
	out := make([]creatorsearch.Option, 0, len(rows))
	for _, row := range rows {
		out = append(out, creatorsearch.Option{ActorID: row.ActorID, DisplayName: row.DisplayName})
	}
	return out, nil
}
