package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/platform/db"
)

func TestStayExtensionSystemSourceBindsOriginalHoldAndApprovedDecision(t *testing.T) {
	f := newFixture(t)
	parentRequest := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	extensionRequest := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	original := f.authorize(t, parentRequest, "stay-original")
	sibling := f.authorize(t, parentRequest, "stay-sibling")
	var caseID, stayID, extensionID uuid.UUID
	ctx, cancel := f.h.Ctx()
	defer cancel()
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO health.health_case
		(tenant_id, person_id, program_id, enrollment_id, case_type, provider_organization_id)
		VALUES ($1,$2,$3,$4,'INPATIENT',$5) RETURNING id`,
		f.tenant, f.person, f.program, f.enrollment, f.providerOr).Scan(&caseID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO health.inpatient_stay
		(tenant_id, case_id, provider_organization_id, admission_at, estimated_days,
		 expected_discharge_at, status, service_request_id, authorization_id)
		VALUES ($1,$2,$3,$4,1,$5,'AUTHORIZED',$6,$7) RETURNING id`,
		f.tenant, caseID, f.providerOr, testNow, testNow.Add(24*time.Hour),
		parentRequest, original.Authorization.ID).Scan(&stayID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO health.stay_extension
		(tenant_id, stay_id, sequence_no, additional_days, reason_code, service_request_id)
		VALUES ($1,$2,1,1,'TEST',$3) RETURNING id`,
		f.tenant, stayID, extensionRequest).Scan(&extensionID); err != nil {
		t.Fatal(err)
	}
	source := application.SystemSource{
		Kind: application.SystemSourceStayExtension, SourceID: extensionID,
		RequestID: extensionRequest, PersonID: f.person,
		ProviderOrganizationID: f.providerOr,
	}
	run := func(id uuid.UUID) error {
		return db.WithTenantTx(context.Background(), f.pool,
			db.TenantContext{TenantID: f.tenant}, func(ctx context.Context, tx pgx.Tx) error {
				return f.svc.ExtendValiditySystemInTx(ctx, tx, f.rc(), id,
					testNow.Add(48*time.Hour), "STAY_EXTENSION", source)
			})
	}
	if err := run(sibling.Authorization.ID); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("sibling hold extension = %v, want not found", err)
	}
	f.h.AdminExec(`UPDATE service.service_request SET status='DRAFT', submitted_at=NULL
		WHERE tenant_id=$1 AND id=$2`, f.tenant, extensionRequest)
	if err := run(original.Authorization.ID); !errors.Is(err, application.ErrRequestNotApproved) {
		t.Fatalf("unapproved extension source = %v, want not approved", err)
	}
	if got := f.count(t, `SELECT count(*) FROM service.authorization
		WHERE tenant_id=$1 AND id=$2 AND valid_to=$3`,
		f.tenant, original.Authorization.ID, original.Authorization.ValidTo); got != 1 {
		t.Fatal("denied extension changed the original validity")
	}
}
