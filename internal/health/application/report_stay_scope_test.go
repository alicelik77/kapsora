package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestReportStayScopeUsesOnlyRequestedPermission(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	rc := identity.RequestContext{
		Permissions: map[string]struct{}{
			PermissionCaseRead: {}, PermissionCaseManage: {},
			PermissionReportManage: {}, PermissionReportReview: {},
		},
		Scopes: []identity.Scope{org(b)},
		PermissionScopes: map[string][]identity.Scope{
			PermissionCaseRead:     {org(a)},
			PermissionCaseManage:   {org(b)},
			PermissionReportManage: {org(a)},
			PermissionReportReview: {org(b)},
		},
	}
	for _, tc := range []struct {
		permission string
		want       uuid.UUID
	}{
		{PermissionCaseRead, a},
		{PermissionCaseManage, b},
		{PermissionReportManage, a},
		{PermissionReportReview, b},
	} {
		got := healthPermissionScopeFor(rc, tc.permission)
		if !got.Restricted() || len(got.OrganizationIDs) != 1 || got.OrganizationIDs[0] != tc.want {
			t.Fatalf("%s borrowed another permission's provider: %+v", tc.permission, got)
		}
	}
	rc.PermissionScopes[PermissionReportReview] = []identity.Scope{
		{Type: "PERSON", ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}},
		{Type: "TENANT", ID: uuid.NullUUID{UUID: a, Valid: true}},
		{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: uuid.Nil, Valid: true}},
	}
	if got := healthPermissionScopeFor(rc, PermissionReportReview); !got.Restricted() || len(got.OrganizationIDs) != 0 {
		t.Fatalf("malformed review provenance opened the tenant: %+v", got)
	}
	rc.PermissionScopes[PermissionReportReview] = append(rc.PermissionScopes[PermissionReportReview], org(a))
	if got := healthPermissionScopeFor(rc, PermissionReportReview); len(got.OrganizationIDs) != 1 || got.OrganizationIDs[0] != a {
		t.Fatalf("unsupported grant vetoed valid review provider: %+v", got)
	}
	rc.PermissionScopes[PermissionReportReview] = append(rc.PermissionScopes[PermissionReportReview], identity.Scope{Type: "TENANT"})
	if got := healthPermissionScopeFor(rc, PermissionReportReview); got.Restricted() {
		t.Fatalf("valid tenant review was narrowed by unrelated grants: %+v", got)
	}
	delete(rc.Permissions, PermissionReportReview)
	if got := healthPermissionScopeFor(rc, PermissionReportReview); !got.Restricted() || len(got.OrganizationIDs) != 0 {
		t.Fatalf("provenance without permission opened the tenant: %+v", got)
	}
}
