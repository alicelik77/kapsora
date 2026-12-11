package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type BatchGroupingSourceRef struct {
	CaseID, SourceID uuid.UUID
	SourceType       string
}
type BatchGroupingSource struct {
	CaseID, SourceID                 uuid.UUID
	SourceType, CaseType, Status     string
	CaseRowVersion, SourceRowVersion int64
}
type BatchGroupingRepository interface {
	ResolveBatchGroupingSources(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, []BatchGroupingSourceRef, bool) ([]BatchGroupingSource, error)
}

// ResolveBatchGroupingSources is a narrow internal classifier. It returns no
// clinical projection to the billing API; callers may persist it only in
// restricted policy proof.
func (s *Service) ResolveBatchGroupingSources(ctx context.Context, tx pgx.Tx, tenantID, providerID uuid.UUID, refs []BatchGroupingSourceRef, lock bool) ([]BatchGroupingSource, error) {
	repo, ok := s.repo.(BatchGroupingRepository)
	if !ok {
		return nil, nil
	}
	return repo.ResolveBatchGroupingSources(ctx, tx, tenantID, providerID, refs, lock)
}
