package documentgraph

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Lock serializes changes to a tenant's document reference and retention graph.
// Take it at transaction entry, before locking business or document rows.
func Lock(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('document-retention:' || $1::text, 0))`, tenantID)
	if err != nil {
		return fmt.Errorf("document: lock retention graph: %w", err)
	}
	return nil
}
