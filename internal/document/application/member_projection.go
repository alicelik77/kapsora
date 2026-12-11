package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// visibleLinks is presentation only. Download authorization separately evaluates
// every persisted link before the member projection is applied.
func (s *Service) visibleLinks(ctx context.Context, tx pgx.Tx, tenantID, objectID uuid.UUID, scope Scope) ([]LinkRecord, error) {
	if scope.Member() {
		return s.repo.ListMemberLinks(ctx, tx, tenantID, objectID, *scope.PersonID)
	}
	return s.repo.ListLinks(ctx, tx, tenantID, objectID)
}

func projectDocument(document Document, scope Scope) Document {
	if scope.Member() {
		document.Object.DuplicateOfObjectID = nil
	}
	return document
}
