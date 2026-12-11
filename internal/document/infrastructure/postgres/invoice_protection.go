package documentpg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func (Repository) InvoiceProtectionIDs(ctx context.Context, tx pgx.Tx,
	tenantID, objectID uuid.UUID,
) ([]uuid.UUID, error) {
	ids, err := sqlcgen.New(tx).ListDocumentInvoiceProtectionIDs(ctx,
		sqlcgen.ListDocumentInvoiceProtectionIDsParams{TenantID: tenantID, ObjectID: objectID})
	if err != nil {
		return nil, fmt.Errorf("document: invoice protection IDs: %w", err)
	}
	return ids, nil
}

func (Repository) ProtectInvoiceObject(ctx context.Context, tx pgx.Tx,
	tenantID, objectID, invoiceID uuid.UUID,
) error {
	if err := sqlcgen.New(tx).ProtectDocumentInvoice(ctx,
		sqlcgen.ProtectDocumentInvoiceParams{TenantID: tenantID, ObjectID: objectID, InvoiceID: invoiceID}); err != nil {
		return fmt.Errorf("document: protect invoice object: %w", err)
	}
	return nil
}
