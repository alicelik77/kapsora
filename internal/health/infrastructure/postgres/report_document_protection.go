package healthpg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func (ReportRepository) ReportDocumentProtectionIDs(ctx context.Context, tx pgx.Tx,
	tenantID, objectID uuid.UUID,
) ([]uuid.UUID, error) {
	ids, err := sqlcgen.New(tx).ListDocumentReportProtectionIDs(ctx,
		sqlcgen.ListDocumentReportProtectionIDsParams{TenantID: tenantID, ObjectID: objectID})
	if err != nil {
		return nil, fmt.Errorf("health: report document protections: %w", err)
	}
	return ids, nil
}
