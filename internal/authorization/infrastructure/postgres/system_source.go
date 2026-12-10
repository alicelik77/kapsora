package authorizationpg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/authorization/application"
)

// SystemSourceEvidence resolves the source inside the worker's tenant transaction.
// Each branch checks the source's own request and its persisted person/provider chain.
func (Repository) SystemSourceEvidence(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID,
	kind string, sourceID uuid.UUID,
) (application.SystemSourceEvidence, error) {
	var query string
	switch kind {
	case application.SystemSourceStay:
		query = `SELECT s.service_request_id, s.service_request_id, r.person_id,
		                s.provider_organization_id, NULL::uuid, s.authorization_id,
		                s.authorization_id, r.status, s.status
		           FROM health.inpatient_stay s
		           JOIN health.health_case c ON c.tenant_id=s.tenant_id AND c.id=s.case_id
		           JOIN service.service_request r ON r.tenant_id=s.tenant_id AND r.id=s.service_request_id
		          WHERE s.tenant_id=$1 AND s.id=$2 AND c.person_id=r.person_id
		            AND r.provider_tenant_organization_id=s.provider_organization_id`
	case application.SystemSourceStayExtension:
		query = `SELECT e.service_request_id, s.service_request_id, r.person_id,
		                s.provider_organization_id, NULL::uuid, e.authorization_id,
		                s.authorization_id, r.status, e.status
		           FROM health.stay_extension e
		           JOIN health.inpatient_stay s ON s.tenant_id=e.tenant_id AND s.id=e.stay_id
		           JOIN health.health_case c ON c.tenant_id=s.tenant_id AND c.id=s.case_id
		           JOIN service.service_request r ON r.tenant_id=e.tenant_id AND r.id=e.service_request_id
		           JOIN service.service_request parent ON parent.tenant_id=s.tenant_id AND parent.id=s.service_request_id
		          WHERE e.tenant_id=$1 AND e.id=$2 AND c.person_id=r.person_id
		            AND parent.person_id=r.person_id
		            AND parent.provider_tenant_organization_id=s.provider_organization_id
		            AND r.provider_tenant_organization_id=s.provider_organization_id`
	case application.SystemSourceBooking:
		query = `SELECT b.service_request_id, b.service_request_id, b.person_id,
		                p.provider_organization_id, b.entitlement_reservation_id, b.authorization_id,
		                NULL::uuid, r.status, b.status
		           FROM accommodation.booking b
		           JOIN accommodation.property p ON p.tenant_id=b.tenant_id AND p.id=b.property_id
		           JOIN accommodation.room_type rt ON rt.tenant_id=b.tenant_id AND rt.id=b.room_type_id
		           JOIN service.service_request r ON r.tenant_id=b.tenant_id AND r.id=b.service_request_id
		          WHERE b.tenant_id=$1 AND b.id=$2 AND rt.property_id=b.property_id
		            AND r.person_id=b.person_id
		            AND r.provider_tenant_organization_id=p.provider_organization_id`
	default:
		return application.SystemSourceEvidence{}, application.ErrRequestNotFound
	}
	var evidence application.SystemSourceEvidence
	var reservationID, authorizationID, parentAuthorizationID uuid.NullUUID
	err := tx.QueryRow(ctx, query, tenantID, sourceID).Scan(
		&evidence.RequestID, &evidence.ParentRequestID, &evidence.PersonID,
		&evidence.ProviderOrganizationID, &reservationID, &authorizationID,
		&parentAuthorizationID, &evidence.RequestStatus, &evidence.SourceStatus,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.SystemSourceEvidence{}, application.ErrRequestNotFound
	}
	if err != nil {
		return application.SystemSourceEvidence{}, fmt.Errorf("authorization: system source: %w", err)
	}
	if reservationID.Valid {
		evidence.ReservationID = &reservationID.UUID
	}
	if authorizationID.Valid {
		evidence.AuthorizationID = &authorizationID.UUID
	}
	if parentAuthorizationID.Valid {
		evidence.ParentAuthorizationID = &parentAuthorizationID.UUID
	}
	return evidence, nil
}

func (Repository) VoucherAuthorization(ctx context.Context, tx pgx.Tx,
	tenantID, voucherID, fulfilmentID uuid.UUID,
) (uuid.UUID, error) {
	var authorizationID uuid.UUID
	err := tx.QueryRow(ctx, `SELECT v.authorization_id FROM service.voucher v
		WHERE v.tenant_id=$1 AND v.id=$2 AND v.status='REDEEMED'
		  AND EXISTS (SELECT 1 FROM audit.event e
		               WHERE e.tenant_id=v.tenant_id AND e.resource_type='voucher'
		                 AND e.resource_id=v.id AND e.action_code='voucher.redeem'
		                 AND e.outcome='SUCCESS'
		                 AND e.detail_json->>'fulfilment_id'=$3::text
		                 AND e.detail_json->>'authorization_id'=v.authorization_id::text)`,
		tenantID, voucherID, fulfilmentID.String()).Scan(&authorizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, application.ErrVoucherNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("authorization: voucher identity: %w", err)
	}
	return authorizationID, nil
}
