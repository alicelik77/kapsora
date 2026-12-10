package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// LockInvoiceAttachment serializes a generic document link mutation with invoice
// submit and checks the persisted invoice's provider and DRAFT state.
func (s *Service) LockInvoiceAttachment(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, invoiceID uuid.UUID,
) error {
	if err := invoiceAttachmentContext(rc, invoiceID); err != nil {
		return err
	}
	record, err := s.repo.LockInvoice(ctx, tx, rc.TenantID, invoiceID,
		billingPermissionReadScope(rc, PermissionManage))
	if err != nil {
		return err
	}
	if err := checkBillingOperationScope(rc, PermissionManage, record.ProviderOrganizationID); err != nil {
		return ErrInvoiceNotFound
	}
	if !domain.CanEdit(record.Status) {
		return ErrInvoiceFrozen
	}
	return nil
}

// AuthorizeInvoiceAttachmentManage rechecks only the current invoice.manage
// target scope for a saved link response. Historical lifecycle is not rerun.
func (s *Service) AuthorizeInvoiceAttachmentManage(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, invoiceID uuid.UUID,
) error {
	if err := invoiceAttachmentContext(rc, invoiceID); err != nil {
		return err
	}
	record, err := s.repo.GetInvoice(ctx, tx, rc.TenantID, invoiceID,
		billingPermissionReadScope(rc, PermissionManage))
	if err != nil {
		return err
	}
	if err := checkBillingOperationScope(rc, PermissionManage, record.ProviderOrganizationID); err != nil {
		return ErrInvoiceNotFound
	}
	return nil
}

func invoiceAttachmentContext(rc identity.RequestContext, invoiceID uuid.UUID) error {
	return invoiceAttachmentPermissionContext(rc, invoiceID, PermissionManage)
}

// AuthorizeInvoiceAttachmentRead checks every document relation against the
// current invoice.read grant and the persisted invoice provider.
func (s *Service) AuthorizeInvoiceAttachmentRead(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, invoiceID uuid.UUID,
) error {
	if err := invoiceAttachmentPermissionContext(rc, invoiceID, PermissionRead); err != nil {
		return err
	}
	record, err := s.repo.GetInvoice(ctx, tx, rc.TenantID, invoiceID,
		billingPermissionReadScope(rc, PermissionRead))
	if err != nil {
		return err
	}
	if err := checkBillingOperationScope(rc, PermissionRead, record.ProviderOrganizationID); err != nil {
		return ErrInvoiceNotFound
	}
	return nil
}

func invoiceAttachmentPermissionContext(rc identity.RequestContext, invoiceID uuid.UUID, permission string) error {
	if rc.TenantID == uuid.Nil || rc.Principal.ActorID == uuid.Nil || invoiceID == uuid.Nil ||
		(rc.App != identity.AppProvider && rc.App != identity.AppBackoffice) ||
		!rc.Has(permission) {
		return ErrInvoiceNotFound
	}
	// Reject missing or malformed permission provenance before lookup.
	scope := billingPermissionReadScope(rc, permission)
	if scope.Restricted() && len(scope.OrganizationIDs) == 0 {
		return ErrInvoiceNotFound
	}
	return nil
}
