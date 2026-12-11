package billingpg

import (
	"context"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/platform/creatorsearch"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func (Repository) ListInvoiceCreators(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, scope application.Scope, q string, offset, size int) ([]creatorsearch.Option, error) {
	if offset < 0 || offset > math.MaxInt32 || size < 1 || size > 101 {
		return nil, creatorsearch.ErrInvalidQuery
	}
	rows, err := sqlcgen.New(tx).ListInvoiceCreators(ctx, sqlcgen.ListInvoiceCreatorsParams{
		TenantID: tenant, ScopeIds: scopeIDs(scope), CreatorQ: q, CreatorOffset: int32(offset), CreatorPageSize: int32(size),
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
func (BatchRepository) ListBatchCreators(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, scope application.Scope, q string, offset, size int) ([]creatorsearch.Option, error) {
	if offset < 0 || offset > math.MaxInt32 || size < 1 || size > 101 {
		return nil, creatorsearch.ErrInvalidQuery
	}
	rows, err := sqlcgen.New(tx).ListBatchCreators(ctx, sqlcgen.ListBatchCreatorsParams{
		TenantID: tenant, ScopeIds: scopeIDs(scope), CreatorQ: q, CreatorOffset: int32(offset), CreatorPageSize: int32(size),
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
