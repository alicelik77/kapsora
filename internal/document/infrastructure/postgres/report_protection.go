package documentpg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// ReportProtectionIDs is the union of durable references and active legacy
// links. Retained IDs are not joined to health.medical_report: dangling targets
// must remain visible to the authority check and fail closed.
func (Repository) ReportProtectionIDs(ctx context.Context, tx pgx.Tx,
	tenantID, objectID uuid.UUID,
) ([]uuid.UUID, error) {
	ids, err := sqlcgen.New(tx).ListDocumentReportProtectionIDs(ctx,
		sqlcgen.ListDocumentReportProtectionIDsParams{TenantID: tenantID, ObjectID: objectID})
	if err != nil {
		return nil, fmt.Errorf("document: report protection IDs: %w", err)
	}
	return ids, nil
}

func (Repository) ProtectReportObject(ctx context.Context, tx pgx.Tx,
	tenantID, objectID, reportID uuid.UUID,
) error {
	err := sqlcgen.New(tx).ProtectDocumentMedicalReport(ctx,
		sqlcgen.ProtectDocumentMedicalReportParams{TenantID: tenantID, ObjectID: objectID, ReportID: reportID})
	if err != nil {
		return fmt.Errorf("document: protect report object: %w", err)
	}
	return nil
}
