package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// CheckCreateBatchStoredResultAccess protects an existing creation receipt with the
// request's original provider boundary. It does not re-run the completed command's
// payer, period or financial rules.
func (s *Service) CheckCreateBatchStoredResultAccess(rc identity.RequestContext, providerID uuid.UUID) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	return checkBatchCreateScope(rc, providerID)
}

// CheckCreateInvoiceStoredResultAccess rechecks current invoice.manage authority
// for the provider captured in the original create request.
func (s *Service) CheckCreateInvoiceStoredResultAccess(rc identity.RequestContext, providerID uuid.UUID) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	return checkBillingOperationScope(rc, PermissionManage, providerID)
}

// CheckPatchInvoiceStoredResultAccess reads only the stored provider boundary
// for an invoice.manage command receipt. Completed business rules are not rerun.
func (s *Service) CheckPatchInvoiceStoredResultAccess(ctx context.Context, rc identity.RequestContext, invoiceID uuid.UUID) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	if invoiceID == uuid.Nil {
		return ErrInvoiceNotFound
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		record, err := s.repo.GetInvoice(ctx, tx, rc.TenantID, invoiceID,
			billingPermissionReadScope(rc, PermissionManage))
		if err != nil {
			return err
		}
		return checkBillingOperationScope(rc, PermissionManage, record.ProviderOrganizationID)
	})
}

// CheckInvoiceStoredResultProvider binds a saved patch response to the
// invoice's persisted provider. The provider does not change with draft edits;
// the current document, status and financial fields are deliberately ignored.
func (s *Service) CheckInvoiceStoredResultProvider(ctx context.Context,
	rc identity.RequestContext, invoiceID, providerID uuid.UUID,
) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	if invoiceID == uuid.Nil || providerID == uuid.Nil {
		return ErrDocumentUnusable
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		record, err := s.repo.GetInvoice(ctx, tx, rc.TenantID, invoiceID,
			billingPermissionReadScope(rc, PermissionManage))
		if err != nil {
			return err
		}
		if record.ProviderOrganizationID != providerID {
			return ErrDocumentUnusable
		}
		return checkBillingOperationScope(rc, PermissionManage, record.ProviderOrganizationID)
	})
}

// CheckInvoiceDocumentStoredResultAccess checks only current source authority
// for the document ID captured in a successful invoice create/update response.
// It deliberately does not recheck CLEAN, draft state or live invoice links.
func (s *Service) CheckInvoiceDocumentStoredResultAccess(ctx context.Context,
	rc identity.RequestContext, documentID *uuid.UUID,
) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	if documentID == nil {
		return nil
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		return s.checkDocumentSource(ctx, tx, rc, *documentID)
	})
}

// CheckSubmitBatchStoredResultAccess preserves the existing batch.submit entry
// point while using the same resource gate as the other batch commands.
func (s *Service) CheckSubmitBatchStoredResultAccess(ctx context.Context, rc identity.RequestContext, batchID uuid.UUID) error {
	return s.CheckBatchStoredResultAccess(ctx, rc, batchID, PermissionBatchSubmit)
}

// CheckBatchStoredResultAccess checks current permission-linked provider authority
// for a completed batch command without rerunning its financial or state rules.
func (s *Service) CheckBatchStoredResultAccess(ctx context.Context, rc identity.RequestContext, batchID uuid.UUID, permission string) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	if permission != PermissionBatchCreate && permission != PermissionBatchSubmit && permission != PermissionBatchReview {
		return ErrProviderScope
	}
	if batchID == uuid.Nil {
		return ErrBatchNotFound
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.requireBatches(); err != nil {
			return err
		}
		record, err := s.batches.GetBatch(ctx, tx, rc.TenantID, batchID,
			billingPermissionReadScope(rc, permission))
		if err != nil {
			return err
		}
		return checkBillingOperationScope(rc, permission, record.ProviderOrganizationID)
	})
}

// CheckSettlementStoredResultAccess checks the current grant and the stored
// provider for a completed settlement command. It leaves completed financial
// transitions and maker/checker decisions untouched.
func (s *Service) CheckSettlementStoredResultAccess(ctx context.Context, rc identity.RequestContext,
	settlementID uuid.UUID, permissions ...string,
) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	if len(permissions) == 0 || settlementID == uuid.Nil {
		return ErrSettlementNotFound
	}
	for _, permission := range permissions {
		if permission != PermissionSettlementApprove && permission != PermissionSettlementRecordPayment {
			return ErrProviderScope
		}
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.requireSettlements(); err != nil {
			return err
		}
		record, err := s.settlements.GetSettlement(ctx, tx, rc.TenantID, settlementID,
			settlementOperationScope(rc, permissions...))
		if err != nil {
			return err
		}
		return checkSettlementOperationScope(rc, record.ProviderOrganizationID, permissions...)
	})
}

// CheckCreateReimbursementStoredResultAccess binds a stored create receipt to
// the person on its original service request, regardless of a currently resolved
// person or an omitted personId in the request body.
func (s *Service) CheckCreateReimbursementStoredResultAccess(ctx context.Context,
	rc identity.RequestContext, requestID uuid.UUID,
) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	if requestID == uuid.Nil {
		return ErrReimbursementNotFound
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.requireSettlements(); err != nil {
			return err
		}
		personID, err := s.settlements.ReimbursementRequestPerson(ctx, tx, rc.TenantID, requestID)
		if err != nil {
			if errors.Is(err, ErrRequestUnusable) {
				return ErrReimbursementNotFound
			}
			return err
		}
		if !reimbursementPersonGrant(rc, PermissionServiceRequestCreate, personID) {
			return ErrReimbursementNotFound
		}
		return nil
	})
}

// CheckReimbursementStoredResultAccess checks only current resource authority
// for a completed submit, decision or payment receipt.
func (s *Service) CheckReimbursementStoredResultAccess(ctx context.Context,
	rc identity.RequestContext, reimbursementID uuid.UUID, permissions ...string,
) error {
	if s == nil {
		return errors.New("billing: stored-result service unavailable")
	}
	if reimbursementID == uuid.Nil {
		return ErrReimbursementNotFound
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.requireSettlements(); err != nil {
			return err
		}
		record, err := s.settlements.GetReimbursement(ctx, tx, rc.TenantID, reimbursementID, nil)
		if err != nil {
			return err
		}
		if len(permissions) == 1 && permissions[0] == PermissionServiceRequestCreate &&
			reimbursementPersonGrant(rc, PermissionServiceRequestCreate, record.PersonID) {
			return nil
		}
		if len(permissions) == 1 && permissions[0] == PermissionClaimFinancialReview &&
			reimbursementFinanceGrant(rc, record.ProviderOrganizationID, PermissionClaimFinancialReview) {
			return nil
		}
		if len(permissions) == 2 && permissions[0] == PermissionSettlementRecordPayment &&
			permissions[1] == PermissionClaimFinancialReview &&
			reimbursementFinanceGrant(rc, record.ProviderOrganizationID, permissions...) {
			return nil
		}
		return ErrReimbursementNotFound
	})
}
