package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// invoiceDisclosure enforces every retained, active, or current-header invoice
// relation on this logical object. Unknown targets remain in the enumeration.
func (s *Service) invoiceDisclosure(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, objectID uuid.UUID,
) error {
	ids, err := s.repo.InvoiceProtectionIDs(ctx, tx, rc.TenantID, objectID)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if s.invoiceAuthority == nil {
		return ErrInvoiceAuthorityUnavailable
	}
	for _, invoiceID := range ids {
		err := s.invoiceAuthority.AuthorizeInvoiceAttachmentRead(ctx, tx, rc, invoiceID)
		if errors.Is(err, billingapp.ErrInvoiceNotFound) || errors.Is(err, billingapp.ErrProviderScope) ||
			errors.Is(err, identity.ErrPermissionDenied) {
			return ErrObjectNotFound
		}
		if err != nil {
			return err
		}
	}
	return nil
}
