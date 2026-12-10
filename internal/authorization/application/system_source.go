package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/authorization/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// sourceEvidence verifies the worker's claimed source using persisted tenant links.
// No caller context, actor absence or permission map can substitute for those links.
func (s *Service) sourceEvidence(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	source SystemSource,
) (SystemSourceEvidence, error) {
	if rc.TenantID == uuid.Nil || source.SourceID == uuid.Nil || source.RequestID == uuid.Nil ||
		source.PersonID == uuid.Nil || source.ProviderOrganizationID == uuid.Nil {
		return SystemSourceEvidence{}, ErrRequestNotFound
	}
	evidence, err := s.repo.SystemSourceEvidence(ctx, tx, rc.TenantID, source.Kind, source.SourceID)
	if err != nil {
		return SystemSourceEvidence{}, err
	}
	if evidence.RequestID != source.RequestID || evidence.PersonID != source.PersonID ||
		evidence.ProviderOrganizationID != source.ProviderOrganizationID {
		return SystemSourceEvidence{}, ErrRequestNotFound
	}
	return evidence, nil
}

func (s *Service) createForRequestSystemInTx(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, in NewAuthorizationInput, source SystemSource,
) (AuthorizationView, error) {
	if in.IdempotencyKey == "" {
		return AuthorizationView{}, ErrIdempotencyKeyRequired
	}
	if source.Kind != SystemSourceStay && source.Kind != SystemSourceStayExtension &&
		source.Kind != SystemSourceBooking {
		return AuthorizationView{}, ErrRequestNotFound
	}
	evidence, err := s.sourceEvidence(ctx, tx, rc, source)
	if err != nil {
		return AuthorizationView{}, err
	}
	if in.RequestID != evidence.RequestID {
		return AuthorizationView{}, ErrRequestNotFound
	}
	if !domain.Contains(domain.AuthorizableRequestStatuses, evidence.RequestStatus) {
		return AuthorizationView{}, ErrRequestNotApproved
	}
	if source.Kind == SystemSourceBooking {
		if evidence.ReservationID == nil || in.AdoptReservationID == nil ||
			*evidence.ReservationID != *in.AdoptReservationID || in.AdoptedNight == nil ||
			in.AdoptedNight.BookingID != source.SourceID {
			return AuthorizationView{}, ErrRequestNotFound
		}
	} else if in.AdoptReservationID != nil || in.AdoptedNight != nil {
		return AuthorizationView{}, ErrRequestNotFound
	}
	validFrom := s.now().UTC()
	if in.ValidFrom != nil {
		validFrom = in.ValidFrom.UTC()
	}
	if err := domain.ValidateNewAuthorization(domain.NewAuthorization{
		ValidFrom: validFrom, ValidTo: in.ValidTo, MemberAmounts: in.MemberAmounts,
	}); err != nil {
		return AuthorizationView{}, err
	}
	return s.create(ctx, tx, rc, in, validFrom, systemScope())
}

// CreateForRequestSystem is the validated source path for an actorless booking decision.
func (s *Service) CreateForRequestSystem(ctx context.Context, rc identity.RequestContext,
	in NewAuthorizationInput, source SystemSource,
) (AuthorizationView, error) {
	var out AuthorizationView
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = s.createForRequestSystemInTx(ctx, tx, rc, in, source)
		return err
	})
	if errors.Is(err, ErrKeyReplay) {
		// The unique conflict aborted the first transaction. Recheck the source in the
		// fresh transaction before recovering the resource selected by the key.
		err = s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
			evidence, err := s.sourceEvidence(ctx, tx, rc, source)
			if err != nil {
				return err
			}
			if !domain.Contains(domain.AuthorizableRequestStatuses, evidence.RequestStatus) {
				return ErrRequestNotApproved
			}
			record, err := s.repo.GetAuthorizationByKey(ctx, tx, rc.TenantID, in.IdempotencyKey)
			if err != nil {
				return err
			}
			if record.RequestID != in.RequestID || record.RequestID != source.RequestID {
				return ErrRequestNotFound
			}
			out, err = s.reloadAuthorization(ctx, tx, rc.TenantID, record.ID, systemScope())
			return err
		})
	}
	return out, err
}

// CreateForRequestSystemInTx keeps a stay decision's hold in its outer transaction.
func (s *Service) CreateForRequestSystemInTx(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, in NewAuthorizationInput, source SystemSource,
) (AuthorizationView, error) {
	if source.Kind != SystemSourceStay && source.Kind != SystemSourceStayExtension {
		return AuthorizationView{}, ErrRequestNotFound
	}
	return s.createForRequestSystemInTx(ctx, tx, rc, in, source)
}

// ExtendValiditySystemInTx extends the original stay hold beside an approved extension.
func (s *Service) ExtendValiditySystemInTx(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, authorizationID uuid.UUID, validTo time.Time,
	reasonCode string, source SystemSource,
) error {
	if source.Kind != SystemSourceStayExtension || authorizationID == uuid.Nil {
		return ErrRequestNotFound
	}
	evidence, err := s.sourceEvidence(ctx, tx, rc, source)
	if err != nil {
		return err
	}
	if !domain.Contains(domain.AuthorizableRequestStatuses, evidence.RequestStatus) {
		return ErrRequestNotApproved
	}
	authorization, err := s.repo.GetAuthorization(ctx, tx, rc.TenantID, authorizationID, systemScope())
	if err != nil {
		return err
	}
	if evidence.ParentRequestID == uuid.Nil || authorization.RequestID != evidence.ParentRequestID ||
		evidence.ParentAuthorizationID == nil || *evidence.ParentAuthorizationID != authorizationID {
		return ErrAuthorizationNotFound
	}
	return s.extendValidityInTxWithScope(ctx, tx, rc, authorizationID, validTo, reasonCode, systemScope())
}

// IssueVoucherSystemInTx is only the initial voucher for a linked booking decision.
func (s *Service) IssueVoucherSystemInTx(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, in IssueVoucherInput, source SystemSource,
) (IssuedVoucher, error) {
	if source.Kind != SystemSourceBooking || in.AuthorizationID == uuid.Nil || in.Replace {
		return IssuedVoucher{}, ErrAuthorizationNotFound
	}
	evidence, err := s.sourceEvidence(ctx, tx, rc, source)
	if err != nil {
		return IssuedVoucher{}, err
	}
	if evidence.SourceStatus != "CONFIRMED" ||
		!domain.Contains(domain.AuthorizableRequestStatuses, evidence.RequestStatus) {
		return IssuedVoucher{}, ErrAuthorizationNotFound
	}
	if evidence.AuthorizationID == nil || *evidence.AuthorizationID != in.AuthorizationID {
		return IssuedVoucher{}, ErrAuthorizationNotFound
	}
	authorization, err := s.repo.GetAuthorization(ctx, tx, rc.TenantID, in.AuthorizationID, systemScope())
	if err != nil {
		return IssuedVoucher{}, err
	}
	if authorization.RequestID != source.RequestID {
		return IssuedVoucher{}, ErrAuthorizationNotFound
	}
	return s.issueVoucherInTx(ctx, tx, rc, in, systemScope())
}
