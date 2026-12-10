package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// This fixture adds a second, published plan to the ordinary stay test tenant. The
// original INPATIENT_DAY service and plan remain available, so changing the selector
// after admission exercises the extension's stored request lineage.
func configuredAdmissionFixture(t *testing.T, f *stayFixture) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var serviceID, planID, versionID, entitlementID, enrollmentID, caseID, membershipID uuid.UUID
	var categoryID uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT id FROM catalog.service_category WHERE tenant_id=$1 AND code='HEALTH_ROOT'`, f.tenant).Scan(&categoryID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO catalog.service_definition (tenant_id, category_id, code, name,
			fulfillment_mode, default_unit_type, requires_provider)
		VALUES ($1,$2,'REVIEW_DEMO_NIGHT','Review demo night','DIRECT','NIGHT',true)
		RETURNING id`, f.tenant, categoryID).Scan(&serviceID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO benefit.plan (tenant_id, program_id, code, name, status)
		VALUES ($1,$2,'REVIEW_DEMO_PLAN','Review demo plan','ACTIVE') RETURNING id`, f.tenant, f.program).Scan(&planID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO benefit.plan_version (tenant_id, plan_id, version_no, status, valid_period)
		VALUES ($1,$2,1,'DRAFT',daterange('2026-01-01','2027-01-01','[)')) RETURNING id`, f.tenant, planID).Scan(&versionID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO benefit.entitlement_definition (tenant_id, plan_version_id, code, name,
			unit_type, period_type, initial_quantity)
		VALUES ($1,$2,'REVIEW_DEMO_NIGHT','Review demo night','NIGHT','CALENDAR_YEAR',20)
		RETURNING id`, f.tenant, versionID).Scan(&entitlementID); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`
		INSERT INTO benefit.service_entitlement_mapping (tenant_id, plan_version_id,
			service_definition_id, entitlement_definition_id, unit_factor)
		VALUES ($1,$2,$3,$4,1)`, f.tenant, versionID, serviceID, entitlementID)
	f.h.AdminExec(`
		UPDATE benefit.plan_version SET status='PUBLISHED', published_at=clock_timestamp(), published_by=$2
		WHERE id=$1`, versionID, f.actor)
	if err := f.h.Admin.QueryRow(ctx, `SELECT sponsor_membership_id FROM benefit.enrollment WHERE id=$1`, f.enrollment).Scan(&membershipID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO benefit.enrollment (tenant_id, sponsor_membership_id, plan_id, status, valid_period)
		VALUES ($1,$2,$3,'ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, f.tenant, membershipID, planID).Scan(&enrollmentID); err != nil {
		t.Fatal(err)
	}
	var accountID uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO benefit.entitlement_account (tenant_id, enrollment_id, entitlement_definition_id,
			benefit_period, total_granted, available_quantity)
		VALUES ($1,$2,$3,daterange('2026-01-01','2027-01-01','[)'),20,20)
		RETURNING id`, f.tenant, enrollmentID, entitlementID).Scan(&accountID); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`
		INSERT INTO benefit.entitlement_ledger (tenant_id, entitlement_account_id, movement_type,
			effective_at, delta_total, delta_available, reference_type, reference_id, idempotency_key)
		VALUES ($1,$2,'GRANT',clock_timestamp(),20,20,'ENROLLMENT',$3,'grant:review-demo')`, f.tenant, accountID, enrollmentID)
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO health.health_case (tenant_id, person_id, program_id, enrollment_id, case_type,
			provider_organization_id, opened_at)
		VALUES ($1,$2,$3,$4,'INPATIENT',$5,$6) RETURNING id`, f.tenant, f.person, f.program, enrollmentID, f.provider, f.clock()).Scan(&caseID); err != nil {
		t.Fatal(err)
	}
	return caseID, serviceID
}

func TestConfiguredAdmissionExtensionKeepsOriginalServiceAfterSelectorChange(t *testing.T) {
	f := newStayFixture(t)
	caseID, serviceID := configuredAdmissionFixture(t, f)
	configRC := identity.RequestContext{
		TenantID: f.tenant, MembershipID: uuid.New(), Principal: identity.Principal{ActorID: f.actor},
		Permissions: map[string]struct{}{"program.manage": {}, "platform.tenant_settings.manage": {}},
	}
	if err := f.health.ConfigureAdmissionService(context.Background(), configRC, f.program, "REVIEW_DEMO_NIGHT"); err != nil {
		t.Fatalf("configure dedicated admission service: %v", err)
	}
	stay, err := f.createStay(t, caseID, 2, f.clock())
	if err != nil {
		t.Fatalf("configured admission: %v", err)
	}
	assertRequestService := func(requestID uuid.UUID) {
		t.Helper()
		ctx, cancel := f.h.Ctx()
		defer cancel()
		var got uuid.UUID
		err := f.h.Admin.QueryRow(ctx, `
			SELECT i.service_definition_id FROM service.service_request r
			JOIN service.service_request_version v ON v.tenant_id=r.tenant_id AND v.service_request_id=r.id AND v.version_no=r.current_version_no
			JOIN service.service_request_item i ON i.tenant_id=v.tenant_id AND i.service_request_version_id=v.id
			WHERE r.tenant_id=$1 AND r.id=$2`, f.tenant, requestID).Scan(&got)
		if err != nil || got != serviceID {
			t.Fatalf("request service = %s, err %v; want %s", got, err, serviceID)
		}
	}
	assertRequestService(stay.Stay.ServiceRequestID)
	f.decide(t, stay.Stay.ServiceRequestID, "APPROVE", "")
	if err := f.health.ConfigureAdmissionService(context.Background(), configRC, f.program, application.AdmissionServiceCode); err != nil {
		t.Fatalf("change future admission selection: %v", err)
	}
	current := f.stay(t, stay.Stay.ID)
	extended, err := f.health.ExtendStay(context.Background(), f.rc(), current.Stay.ID,
		application.StayExtensionInput{AdditionalDays: 1, ReasonCode: "COMPLICATION"},
		current.Stay.RowVersion, application.AccessRequest{})
	if err != nil {
		t.Fatalf("extend original admission after selector changed: %v", err)
	}
	if len(extended.Extensions) != 1 {
		t.Fatalf("extensions = %d, want 1", len(extended.Extensions))
	}
	assertRequestService(extended.Extensions[0].ServiceRequestID)
}

func TestConfiguredAdmissionRejectsNonHealthServiceWithoutWritingSetting(t *testing.T) {
	f := newStayFixture(t)
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var categoryID uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `
		INSERT INTO catalog.service_category (tenant_id, code, name, domain_code)
		VALUES ($1,'REVIEW_LODGING','Review lodging','ACCOMMODATION') RETURNING id`, f.tenant).Scan(&categoryID); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`
		INSERT INTO catalog.service_definition (tenant_id, category_id, code, name,
			fulfillment_mode, default_unit_type, requires_provider)
		VALUES ($1,$2,'REVIEW_LODGING_NIGHT','Review lodging night','DIRECT','NIGHT',true)`, f.tenant, categoryID)
	rc := identity.RequestContext{
		TenantID: f.tenant, MembershipID: uuid.New(), Principal: identity.Principal{ActorID: f.actor},
		Permissions: map[string]struct{}{"program.manage": {}, "platform.tenant_settings.manage": {}},
	}
	err := f.health.ConfigureAdmissionService(ctx, rc, f.program, "REVIEW_LODGING_NIGHT")
	if !errors.Is(err, application.ErrAdmissionServiceConfiguration) {
		t.Fatalf("configure non-health admission = %v, want configuration error", err)
	}
	var count int
	if err := f.h.Admin.QueryRow(ctx, `
		SELECT count(*) FROM platform.tenant_setting
		WHERE tenant_id=$1 AND setting_key=$2`, f.tenant, application.AdmissionServiceSetting).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rejected configuration wrote %d setting row(s)", count)
	}
}
