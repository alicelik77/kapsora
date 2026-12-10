package servicerequestpg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/servicerequest/application"
)

// BookingWithdrawalEvidence resolves the linked source within the request lock's
// transaction. Booking request/person/property identities are fixed at confirmation;
// later booking lifecycle updates change status only. The request row is already locked.
func (Repository) BookingWithdrawalEvidence(ctx context.Context, tx pgx.Tx,
	tenantID, bookingID, requestID uuid.UUID,
) (application.BookingWithdrawalEvidence, error) {
	var out application.BookingWithdrawalEvidence
	err := tx.QueryRow(ctx, `SELECT b.person_id, p.provider_organization_id,
		b.enrollment_id, b.program_id, b.status
		FROM accommodation.booking b
		JOIN accommodation.property p ON p.tenant_id=b.tenant_id AND p.id=b.property_id
		JOIN accommodation.room_type rt ON rt.tenant_id=b.tenant_id AND rt.id=b.room_type_id
		JOIN service.service_request r ON r.tenant_id=b.tenant_id AND r.id=b.service_request_id
		WHERE b.tenant_id=$1 AND b.id=$2 AND b.service_request_id=$3
		  AND rt.property_id=b.property_id AND r.request_type='RESERVATION'
		  AND r.person_id=b.person_id AND r.enrollment_id=b.enrollment_id
		  AND r.program_id=b.program_id
		  AND r.provider_tenant_organization_id=p.provider_organization_id
		  AND NOT EXISTS (SELECT 1 FROM accommodation.booking other
		                  WHERE other.tenant_id=b.tenant_id
		                    AND other.service_request_id=r.id AND other.id<>b.id)`,
		tenantID, bookingID, requestID).Scan(&out.PersonID, &out.ProviderOrganizationID,
		&out.EnrollmentID, &out.ProgramID, &out.BookingStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.BookingWithdrawalEvidence{}, application.ErrRequestNotFound
	}
	if err != nil {
		return application.BookingWithdrawalEvidence{}, fmt.Errorf("servicerequest: booking withdrawal source: %w", err)
	}
	return out, nil
}
