package billinggw

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
	claimapp "github.com/celikbros/kapsora/internal/claim/application"
)

type BatchGrouping struct{ Claims *claimapp.Service }

func (g BatchGrouping) ResolveBatchGrouping(ctx context.Context, tx pgx.Tx, tenantID, providerID uuid.UUID, refs []application.BatchGroupingClaimRef, lock bool) ([]application.BatchGroupingClaim, error) {
	claimRefs := make([]claimapp.BatchGroupingClaimRef, len(refs))
	for i, ref := range refs {
		claimRefs[i] = claimapp.BatchGroupingClaimRef{ClaimID: ref.ClaimID, VersionNo: ref.VersionNo}
	}
	rows, err := g.Claims.ResolveBatchGrouping(ctx, tx, tenantID, providerID, claimRefs, lock)
	if err != nil {
		return nil, err
	}
	out := make([]application.BatchGroupingClaim, len(rows))
	for i, row := range rows {
		out[i] = application.BatchGroupingClaim{
			ClaimID: row.ClaimID, VersionNo: row.VersionNo, ClaimRowVersion: row.ClaimRowVersion,
			CaseID: row.CaseID, CaseRowVersion: row.CaseRowVersion, CaseType: row.CaseType, Status: row.Status,
			SourceID: row.SourceID, SourceType: row.SourceType, SourceRowVersion: row.SourceRowVersion,
		}
	}
	return out, nil
}
