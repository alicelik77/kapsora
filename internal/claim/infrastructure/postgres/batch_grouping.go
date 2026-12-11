package claimpg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func (Repository) ResolveBatchGroupingClaims(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, refs []application.BatchGroupingClaimRef, lock bool) ([]application.BatchGroupingClaimRow, error) {
	ids := make([]uuid.UUID, 0, len(refs))
	seen := map[uuid.UUID]bool{}
	for _, ref := range refs {
		if !seen[ref.ClaimID] {
			ids = append(ids, ref.ClaimID)
			seen[ref.ClaimID] = true
		}
	}
	q := sqlcgen.New(tx)
	byID := map[uuid.UUID]application.BatchGroupingClaimRow{}
	if lock {
		rows, err := q.LockBatchGroupingClaimsSet(ctx, sqlcgen.LockBatchGroupingClaimsSetParams{TenantID: tenantID, ClaimIds: ids})
		if err != nil {
			return nil, fmt.Errorf("claim: lock grouping claims: %w", err)
		}
		for _, r := range rows {
			byID[r.ID] = groupingClaimRow(r.ID, r.ProviderOrganizationID, r.DomainCode, r.CurrentVersionNo, r.CaseID, r.SourceType, r.SourceID, r.RowVersion, r.VersionStatus)
		}
	} else {
		rows, err := q.ListBatchGroupingClaimsSet(ctx, sqlcgen.ListBatchGroupingClaimsSetParams{TenantID: tenantID, ClaimIds: ids})
		if err != nil {
			return nil, fmt.Errorf("claim: grouping claims: %w", err)
		}
		for _, r := range rows {
			byID[r.ID] = groupingClaimRow(r.ID, r.ProviderOrganizationID, r.DomainCode, r.CurrentVersionNo, r.CaseID, r.SourceType, r.SourceID, r.RowVersion, r.VersionStatus)
		}
	}
	out := make([]application.BatchGroupingClaimRow, 0, len(refs))
	for _, ref := range refs {
		row, ok := byID[ref.ClaimID]
		if !ok {
			row = application.BatchGroupingClaimRow{BatchGroupingClaim: application.BatchGroupingClaim{ClaimID: ref.ClaimID, Status: "UNSUPPORTED"}}
		}
		row.VersionNo = ref.VersionNo
		out = append(out, row)
	}
	return out, nil
}

func groupingClaimRow(id, providerID uuid.UUID, domainCode string, currentNo int32, caseID uuid.NullUUID, sourceType *string, sourceID uuid.NullUUID, rowVersion int64, versionStatus string) application.BatchGroupingClaimRow {
	row := application.BatchGroupingClaimRow{BatchGroupingClaim: application.BatchGroupingClaim{ClaimID: id, ClaimRowVersion: rowVersion, Status: "UNSUPPORTED"},
		ProviderID: providerID, DomainCode: domainCode, CurrentVersionNo: int(currentNo), VersionStatus: versionStatus}
	if caseID.Valid {
		row.CaseID = caseID.UUID
	}
	if sourceID.Valid {
		row.SourceID = sourceID.UUID
	}
	if sourceType != nil {
		row.SourceType = *sourceType
	}
	return row
}
