package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthdomain "github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// DocumentAccess is the clinical read context on ordinary document metadata.
type DocumentAccess struct {
	PurposeCode   string
	ReasonText    string
	FinancialOnly bool
}

func (a DocumentAccess) health() healthapp.AccessRequest {
	return healthapp.AccessRequest{
		PurposeCode: a.PurposeCode, ReasonText: a.ReasonText,
		FinancialOnly: a.FinancialOnly,
	}
}

// reportDisclosure requires every active or retained report relation. An
// unrelated permissive link cannot make a protected object public.
func (s *Service) reportDisclosure(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, objectID uuid.UUID, req DocumentAccess, list, record bool,
) (uuid.UUID, error) {
	ids, err := s.repo.ReportProtectionIDs(ctx, tx, rc.TenantID, objectID)
	if err != nil {
		return uuid.Nil, err
	}
	if len(ids) == 0 {
		return uuid.Nil, nil
	}
	if s.reportAuthority == nil {
		return uuid.Nil, ErrObjectNotFound
	}
	// Inspect every target before deciding which error is safe to expose. A
	// missing-purpose result on one report must not reveal a sensitive report
	// when another relation makes the whole object inaccessible.
	var deferredID uuid.UUID
	var deferredErr error
	var sensitiveDenied uuid.UUID
	for _, id := range ids {
		err := s.reportAuthority.AuthorizeReportAttachment(ctx, tx, rc, id, req.health(), list, false)
		if err == nil {
			continue
		}
		if errors.Is(err, healthapp.ErrAccessPurposeRequired) {
			if deferredErr == nil {
				deferredID, deferredErr = id, err
			}
			continue
		}
		if errors.Is(err, healthapp.ErrClinicalReadRequired) {
			return uuid.Nil, ErrObjectNotFound
		}
		if errors.Is(err, healthapp.ErrReportAttachmentSensitiveDenied) {
			if sensitiveDenied == uuid.Nil {
				sensitiveDenied = id
			}
			continue
		}
		if errors.Is(err, healthapp.ErrReportNotFound) ||
			errors.Is(err, identity.ErrPermissionDenied) {
			return uuid.Nil, ErrObjectNotFound
		}
		var validation *healthdomain.ValidationError
		if !errors.As(err, &validation) {
			return id, err
		}
		if deferredErr == nil {
			deferredID, deferredErr = id, err
		}
	}
	if sensitiveDenied != uuid.Nil {
		return sensitiveDenied, ErrObjectNotFound
	}
	if deferredErr != nil {
		return deferredID, deferredErr
	}
	if record {
		for _, id := range ids {
			if err := s.reportAuthority.AuthorizeReportAttachment(ctx, tx, rc, id, req.health(), list, true); err != nil {
				if errors.Is(err, healthapp.ErrReportNotFound) ||
					errors.Is(err, healthapp.ErrClinicalReadRequired) ||
					errors.Is(err, identity.ErrPermissionDenied) {
					return uuid.Nil, ErrObjectNotFound
				}
				if errors.Is(err, healthapp.ErrReportAttachmentSensitiveDenied) {
					return id, ErrObjectNotFound
				}
				return id, err
			}
		}
	}
	return uuid.Nil, nil
}

func (s *Service) reportLinkTarget(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, reportID uuid.UUID,
) error {
	if s.reportAuthority == nil {
		return ErrObjectNotFound
	}
	if err := s.reportAuthority.LockReportAttachment(ctx, tx, rc, reportID); err != nil {
		if errors.Is(err, healthapp.ErrReportNotFound) {
			return ErrObjectNotFound
		}
		return err
	}
	return nil
}
