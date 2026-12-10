package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/servicerequest/domain"
)

const (
	bookingCreatePermission = "accommodation.booking.create"
	bookingManagePermission = "accommodation.booking.manage"
)

// BookingCancellationSource identifies the booking's already linked reservation request.
// Both identities are checked against persisted rows in the withdrawal transaction.
type BookingCancellationSource struct {
	BookingID uuid.UUID
	RequestID uuid.UUID
}

// BookingWithdrawalEvidence is the source chain resolved by the repository.
type BookingWithdrawalEvidence struct {
	PersonID               uuid.UUID
	ProviderOrganizationID uuid.UUID
	EnrollmentID           uuid.UUID
	ProgramID              uuid.UUID
	BookingStatus          string
}

// CancelForBooking withdraws only the reservation request persisted on this booking.
// The booking operation's own grants are selected; public Cancel is unchanged.
func (s *Service) CancelForBooking(ctx context.Context, rc identity.RequestContext,
	source BookingCancellationSource, reasonCode string, reasonText *string,
) error {
	if rc.TenantID == uuid.Nil || rc.Principal.ActorID == uuid.Nil ||
		source.BookingID == uuid.Nil || source.RequestID == uuid.Nil {
		return ErrRequestNotFound
	}
	if err := domain.ValidateReason(reasonCode, reasonText); err != nil {
		return err
	}
	scope := scopeOf(rc, bookingCreatePermission, bookingManagePermission)
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		// Request first follows the reviewer's lock order. A persisted source read
		// follows in this same transaction. Its identity fields are immutable after
		// booking confirmation; final booking cancellation locks/rechecks status.
		current, err := s.repo.LockRequest(ctx, tx, rc.TenantID, source.RequestID, scope)
		if err != nil {
			return err
		}
		evidence, err := s.repo.BookingWithdrawalEvidence(ctx, tx, rc.TenantID,
			source.BookingID, source.RequestID)
		if err != nil {
			return err
		}
		if evidence.PersonID == uuid.Nil || evidence.ProviderOrganizationID == uuid.Nil ||
			current.PersonID != evidence.PersonID || current.ProviderOrganizationID == nil ||
			*current.ProviderOrganizationID != evidence.ProviderOrganizationID ||
			current.EnrollmentID != evidence.EnrollmentID || current.ProgramID != evidence.ProgramID ||
			current.RequestType != "RESERVATION" {
			return ErrRequestNotFound
		}
		if _, cancellable := domain.Target(domain.CommandCancel, current.Status); !cancellable {
			// Only an exact, authorized source may reach this terminal no-op.
			switch current.Status {
			case domain.StatusApproved, domain.StatusPartiallyApproved,
				domain.StatusRejected, domain.StatusCancelled:
				return nil
			default:
				return ErrTransitionInvalid
			}
		}
		if evidence.BookingStatus != "PENDING_APPROVAL" {
			return ErrRequestNotFound
		}
		_, err = s.cancelLocked(ctx, tx, rc, current, ReasonInput{
			ReasonCode: reasonCode, ReasonText: reasonText,
			ExpectedVersion: current.RowVersion,
		}, scope)
		return err
	})
}
