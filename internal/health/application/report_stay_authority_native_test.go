package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// The active payer-context callback must use the case.manage scope even when
// the requested stay provider itself is authorized. A separate case.read or
// flattened provider grant cannot lend authority over the parent case.
func TestActiveStayAdmissionPayerContextUsesCaseManageScope(t *testing.T) {
	f := newStayFixture(t)
	installRuntimeAdmission(t, f)
	head := publishAdmissionWindow(t, f, 3, 30)
	activateRuntimeAdmission(t, f, head, "Europe/Istanbul")
	caseID := f.newCase(t, f.provider)
	providerB := f.otherOrg
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	rc := f.rc()
	rc.Scopes = []identity.Scope{org(f.provider)}
	rc.PermissionScopes[application.PermissionCaseRead] = []identity.Scope{org(f.provider)}
	rc.PermissionScopes[application.PermissionCaseManage] = []identity.Scope{org(providerB)}
	_, err := f.health.CreateStay(context.Background(), rc, application.NewStayInput{
		CaseID: caseID, ProviderOrganizationID: providerB,
		AdmissionAt: f.clock(), EstimatedDays: 2,
	}, application.AccessRequest{})
	if !errors.Is(err, application.ErrCaseNotFound) {
		t.Fatalf("active payer-context case scope = %v, want case not found", err)
	}
	if n := f.count(t, `SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1 AND case_id=$2`, f.tenant, caseID); n != 0 {
		t.Fatalf("scoped denial inserted %d stays", n)
	}
	if n := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1 AND person_id=$2`, f.tenant, f.person); n != 0 {
		t.Fatalf("scoped denial created %d requests", n)
	}
}
