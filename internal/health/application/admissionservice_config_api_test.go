package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

type admissionAuthorityFixture struct{}

func (admissionAuthorityFixture) CheckTx(_ context.Context, _ pgx.Tx, _ identity.RequestContext, _ bool) error {
	return nil
}

func admissionConfigRC(f *stayFixture) identity.RequestContext {
	return identity.RequestContext{
		TenantID: f.tenant, MembershipID: uuid.New(), App: identity.AppBackoffice,
		Principal: identity.Principal{ActorID: f.actor}, StepUpValid: true,
		Permissions: map[string]struct{}{"program.manage": {}, "platform.tenant_settings.manage": {}},
		PermissionScopes: map[string][]identity.Scope{
			"program.manage":                  {{Type: "TENANT"}},
			"platform.tenant_settings.manage": {{Type: "TENANT"}},
		},
	}
}

func TestProgramAdmissionServiceSelectorVersionAndAuthority(t *testing.T) {
	f := newStayFixture(t)
	rc := admissionConfigRC(f)
	if _, err := f.health.ReadProgramAdmissionService(context.Background(), rc, f.program); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("missing identity authority must fail closed: %v", err)
	}
	f.health.WithAdmissionConfigAuthority(admissionAuthorityFixture{})
	_, serviceID := configuredAdmissionFixture(t, f)
	initial, err := f.health.ReadProgramAdmissionService(context.Background(), rc, f.program)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Configured || initial.ServiceCode != "INPATIENT_DAY" || len(initial.ETag) != 66 {
		t.Fatalf("initial selector: %+v", initial)
	}
	bad := rc
	bad.App = identity.AppProvider
	if _, err := f.health.ReadProgramAdmissionService(context.Background(), bad, f.program); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("wrong app: %v", err)
	}
	bad = rc
	bad.PermissionScopes = map[string][]identity.Scope{
		"program.manage":                  {{Type: "TENANT"}},
		"platform.tenant_settings.manage": {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}}},
	}
	if _, err := f.health.ReadProgramAdmissionService(context.Background(), bad, f.program); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("borrowed organization grant: %v", err)
	}
	bad = rc
	bad.StepUpValid = false
	if _, err := f.health.ConfigureProgramAdmissionService(context.Background(), bad, f.program, "REVIEW_DEMO_NIGHT", initial.ETag); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("missing step-up: %v", err)
	}
	configured, err := f.health.ConfigureProgramAdmissionService(context.Background(), rc, f.program, "REVIEW_DEMO_NIGHT", initial.ETag)
	if err != nil {
		t.Fatal(err)
	}
	if configured.ServiceCode != "REVIEW_DEMO_NIGHT" || !configured.Configured || configured.ETag == initial.ETag {
		t.Fatalf("configured selector: %+v", configured)
	}
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var otherProgram uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO benefit.program
		(tenant_id,sponsor_tenant_organization_id,payer_tenant_organization_id,code,name,program_type,status,valid_period)
		SELECT tenant_id,sponsor_tenant_organization_id,payer_tenant_organization_id,'ADMISSION_OTHER','Other admission',program_type,'ACTIVE',valid_period
		FROM benefit.program WHERE id=$1 RETURNING id`, f.program).Scan(&otherProgram); err != nil {
		t.Fatal(err)
	}
	otherBefore, err := f.health.ReadProgramAdmissionService(context.Background(), rc, otherProgram)
	if err != nil || otherBefore.ETag != configured.ETag {
		t.Fatalf("other program initial: %+v %v", otherBefore, err)
	}
	otherAfter, err := f.health.ConfigureProgramAdmissionService(context.Background(), rc, otherProgram, "REVIEW_DEMO_NIGHT", otherBefore.ETag)
	if err != nil || otherAfter.ETag == configured.ETag {
		t.Fatalf("other program update: %+v %v", otherAfter, err)
	}
	if _, err := f.health.ConfigureProgramAdmissionService(context.Background(), rc, f.program, "INPATIENT_DAY", configured.ETag); !errors.Is(err, application.ErrAdmissionServiceStale) {
		t.Fatalf("other program change did not invalidate map version: %v", err)
	}
	if _, err := f.health.ConfigureProgramAdmissionService(context.Background(), rc, f.program, "INPATIENT_DAY", initial.ETag); !errors.Is(err, application.ErrAdmissionServiceStale) {
		t.Fatalf("stale version: %v", err)
	}
	read, err := f.health.ReadProgramAdmissionService(context.Background(), rc, f.program)
	if err != nil || read.ServiceCode != "REVIEW_DEMO_NIGHT" || read.ETag != otherAfter.ETag {
		t.Fatalf("read after stale: %+v %v", read, err)
	}
	var count int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM catalog.service_definition WHERE tenant_id=$1 AND id=$2`, f.tenant, serviceID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("configured service changed: %d %v", count, err)
	}
	f.h.AdminExec(`UPDATE platform.tenant SET status='SUSPENDED' WHERE id=$1`, f.tenant)
	if _, err := f.health.ConfigureProgramAdmissionService(context.Background(), rc, f.program, "REVIEW_DEMO_NIGHT", read.ETag); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("inactive tenant config write: %v", err)
	}
}
