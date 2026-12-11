package application

import (
	"context"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
)

type BatchGroupingClaimRef struct {
	ClaimID   uuid.UUID
	VersionNo int
}
type BatchGroupingClaim struct {
	ClaimID          uuid.UUID
	VersionNo        int
	ClaimRowVersion  int64
	CaseID           uuid.UUID
	CaseRowVersion   int64
	CaseType, Status string
	SourceID         uuid.UUID
	SourceType       string
	SourceRowVersion int64
}
type BatchGroupingClaimRow struct {
	BatchGroupingClaim
	DomainCode       string
	ProviderID       uuid.UUID
	CurrentVersionNo int
	VersionStatus    string
}
type BatchGroupingRepository interface {
	ResolveBatchGroupingClaims(context.Context, pgx.Tx, uuid.UUID, []BatchGroupingClaimRef, bool) ([]BatchGroupingClaimRow, error)
}
type BatchGroupingHealthPort interface {
	ResolveBatchGroupingSources(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, []healthapp.BatchGroupingSourceRef, bool) ([]healthapp.BatchGroupingSource, error)
}

func (s *Service) ResolveBatchGrouping(ctx context.Context, tx pgx.Tx, tenantID, providerID uuid.UUID, refs []BatchGroupingClaimRef, lock bool) ([]BatchGroupingClaim, error) {
	out := make([]BatchGroupingClaim, 0, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	repo, ok := s.repo.(BatchGroupingRepository)
	if !ok || s.batchGroupingHealth == nil {
		return nil, nil
	}
	ordered := append([]BatchGroupingClaimRef(nil), refs...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ClaimID.String() < ordered[j].ClaimID.String() })
	rows, err := repo.ResolveBatchGroupingClaims(ctx, tx, tenantID, ordered, lock)
	if err != nil {
		return nil, err
	}
	healthRefs := make([]healthapp.BatchGroupingSourceRef, len(rows))
	for i, row := range rows {
		healthRefs[i] = healthapp.BatchGroupingSourceRef{CaseID: row.CaseID, SourceID: row.SourceID, SourceType: row.SourceType}
	}
	healthRows, err := s.batchGroupingHealth.ResolveBatchGroupingSources(ctx, tx, tenantID, providerID, healthRefs, lock)
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
		c := row.BatchGroupingClaim
		c.Status = "UNSUPPORTED"
		if row.DomainCode == "HEALTH" && row.ProviderID == providerID && row.CurrentVersionNo == row.VersionNo && row.VersionStatus == "SUBMITTED" && i < len(healthRows) && healthRows[i].Status == "KNOWN" {
			c.CaseType = healthRows[i].CaseType
			c.CaseRowVersion = healthRows[i].CaseRowVersion
			c.SourceRowVersion = healthRows[i].SourceRowVersion
			c.Status = "KNOWN"
		}
		out = append(out, c)
	}
	return out, nil
}
