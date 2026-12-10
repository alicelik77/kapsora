package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// StoredInvoiceAttachment rechecks the persisted invoice target for a saved
// link response. It does not require DRAFT or a currently active link.
func (s *Service) StoredInvoiceAttachment(ctx context.Context, rc identity.RequestContext,
	invoiceID uuid.UUID,
) error {
	if invoiceID == uuid.Nil {
		return ErrObjectNotFound
	}
	if s.invoiceAuthority == nil {
		return ErrInvoiceAuthorityUnavailable
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		return documentInvoiceTargetError(s.invoiceAuthority.AuthorizeInvoiceAttachmentManage(ctx, tx, rc, invoiceID))
	})
}

// StoredReceiptObject checks the current operation grant against the persisted
// logical object without invoking a command, storage probe or access-success audit.
func (s *Service) StoredReceiptObject(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID, permission string,
) (ObjectRecord, error) {
	scope := scopeOf(rc, permission)
	if id == uuid.Nil || scope.Denied {
		return ObjectRecord{}, identity.ErrPermissionDenied
	}
	var object ObjectRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		object, err = s.repo.GetObject(ctx, tx, rc.TenantID, id, scope)
		return err
	})
	return object, err
}

// StoredReportAttachment checks a link receipt's current report target grant.
// A frozen or unlinked historical success may replay without mutating state.
func (s *Service) StoredReportAttachment(ctx context.Context, rc identity.RequestContext,
	reportID uuid.UUID,
) error {
	if reportID == uuid.Nil || s.reportAuthority == nil {
		return ErrObjectNotFound
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		err := s.reportAuthority.AuthorizeReportAttachmentManage(ctx, tx, rc, reportID)
		if errors.Is(err, healthapp.ErrReportNotFound) {
			return ErrObjectNotFound
		}
		return err
	})
}

// StoredReportDisclosure rechecks immutable upload response bytes against the
// current retained report relations after the receipt lock has been acquired.
func (s *Service) StoredReportDisclosure(ctx context.Context, rc identity.RequestContext,
	objectID uuid.UUID, req DocumentAccess,
) error {
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		_, err := s.reportDisclosure(ctx, tx, rc, objectID, req, false, false)
		return err
	})
}

// StoredInvoiceDisclosure applies current invoice.read authority to the saved
// logical document identity after the receipt lock and context refresh.
func (s *Service) StoredInvoiceDisclosure(ctx context.Context, rc identity.RequestContext,
	objectID uuid.UUID,
) error {
	if objectID == uuid.Nil {
		return ErrObjectNotFound
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		return s.invoiceDisclosure(ctx, tx, rc, objectID)
	})
}

// StoredMemberRequest checks the current persisted target person for member
// receipt replay. It does not rerun a historical request status or recreate a link.
func (s *Service) StoredMemberRequest(ctx context.Context, rc identity.RequestContext,
	requestID uuid.UUID, permission string,
) error {
	scope := scopeOf(rc, permission)
	if requestID == uuid.Nil || scope.Denied || !scope.Member() {
		return identity.ErrPermissionDenied
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		allowed, err := s.repo.MemberRequestAllowed(ctx, tx, rc.TenantID, requestID, *scope.PersonID)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrObjectNotFound
		}
		return nil
	})
}

// StoredBookingEvidenceProvider rechecks the current, persisted booking source
// owner. Historical CONFIRMED eligibility is deliberately not reevaluated.
func (s *Service) StoredBookingEvidenceProvider(ctx context.Context, rc identity.RequestContext,
	bookingID uuid.UUID,
) (uuid.UUID, error) {
	scope := scopeOf(rc, PermissionBookingEvidenceLink)
	if bookingID == uuid.Nil || scope.Denied {
		return uuid.Nil, identity.ErrPermissionDenied
	}
	var provider uuid.UUID
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		provider, err = s.repo.BookingEvidenceReceiptProvider(ctx, tx, rc.TenantID, bookingID)
		return err
	})
	if err != nil {
		return uuid.Nil, err
	}
	if !scope.AllowsOrganization(provider) {
		return uuid.Nil, identity.ErrPermissionDenied
	}
	return provider, nil
}
