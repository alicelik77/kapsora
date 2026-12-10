package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// ListInvoiceCandidates composes the current fiscal source gate with billing's
// own narrowly projected invoice read. It opens no second transaction or pool
// connection while holding the graph lock.
func (s *Service) ListInvoiceCandidates(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID, cursor string, limit int) (billingapp.FiscalCandidatePage, error) {
	var out billingapp.FiscalCandidatePage
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 50 {
		return out, ErrInvalid
	}
	err := s.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		item, err := s.get(ctx, tx, current, inboxID, false)
		if err != nil {
			return err
		}
		if !allowed(current, PermissionMatch, item.ProviderOrganizationID) {
			return ErrForbidden
		}
		out, err = s.candidates.FiscalInvoiceCandidatesTx(ctx, tx, current, billingapp.FiscalCandidateQuery{
			InboxID: item.ID, ProviderOrganizationID: item.ProviderOrganizationID, InboxRowVersion: item.RowVersion,
			InvoiceNumber: item.InvoiceNumber, InvoiceDate: item.IssueDate, CurrencyCode: item.CurrencyCode, PayableAmount: item.PayableAmount,
			LinkedInvoiceID: item.InvoiceID, Cursor: cursor, Limit: limit,
		})
		return err
	})
	return out, err
}
