package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

var ErrInvoiceAuthorityUnavailable = errors.New("document: invoice attachment authority unavailable")

func (s *Service) invoiceLinkTarget(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, invoiceID uuid.UUID,
) error {
	if s.invoiceAuthority == nil {
		return ErrInvoiceAuthorityUnavailable
	}
	return documentInvoiceTargetError(s.invoiceAuthority.LockInvoiceAttachment(ctx, tx, rc, invoiceID))
}

func documentInvoiceTargetError(err error) error {
	if errors.Is(err, billingapp.ErrInvoiceNotFound) || errors.Is(err, billingapp.ErrProviderScope) ||
		errors.Is(err, identity.ErrPermissionDenied) {
		return ErrObjectNotFound
	}
	return err
}
