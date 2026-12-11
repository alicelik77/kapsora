package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// provisionDisclosure closes the ordinary document-list/download route around
// a generated provision PDF. The original source, rather than owner scope alone,
// decides who may see its treatment names and admission/discharge information.
func (s *Service) provisionDisclosure(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, objectID uuid.UUID) error {
	var filename string
	if err := tx.QueryRow(ctx, `SELECT original_filename FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, objectID).Scan(&filename); err != nil {
		return err
	}
	if !strings.HasPrefix(filename, "provizyon-") {
		return nil
	}
	var personID uuid.UUID
	var providerID *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT r.person_id,r.provider_tenant_organization_id
        FROM service.provision_artifact p JOIN service.service_request r
          ON r.tenant_id=p.tenant_id AND r.id=p.request_id
        WHERE p.tenant_id=$1 AND p.document_id=$2`, rc.TenantID, objectID).Scan(&personID, &providerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrObjectNotFound
	}
	if err != nil {
		return err
	}
	if providerID == nil {
		return ErrObjectNotFound
	}
	// HEALTH content is limited to clinical staff in the same provider scope.
	if !rc.CanActForOrganization("health.clinical.read", *providerID) {
		return ErrObjectNotFound
	}
	permissions := []string{"authorization.manage", "provision.generate", "provision.sign", "service_request.read", "fulfilment.record"}
	for _, permission := range permissions {
		if rc.CanActForOrganization(permission, *providerID) {
			if bound := rc.PersonRestrictionFor(permission); bound == nil || *bound == personID {
				return nil
			}
		}
	}
	return ErrObjectNotFound
}

func (s *Service) protectedDisclosure(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, objectID uuid.UUID) error {
	if err := s.invoiceDisclosure(ctx, tx, rc, objectID); err != nil {
		return err
	}
	return s.provisionDisclosure(ctx, tx, rc, objectID)
}
