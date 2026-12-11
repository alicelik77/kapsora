package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

type ReportCreator struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"displayName"`
}

type reportCreatorStore interface {
	ListReportCreators(context.Context, pgx.Tx, uuid.UUID, Scope) ([]ReportCreator, error)
}

// ListReportCreators supplies an actual scoped actor picker for report search.
// It returns only actors who created a report visible under the caller's report scope.
func (s *Service) ListReportCreators(ctx context.Context, rc identity.RequestContext) ([]ReportCreator, error) {
	store, ok := s.reports.(reportCreatorStore)
	if !ok {
		return nil, errors.New("health: report creator store unavailable")
	}
	var out []ReportCreator
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = store.ListReportCreators(ctx, tx, rc.TenantID, healthPermissionScopeFor(rc, PermissionCaseRead))
		return err
	})
	return out, err
}
