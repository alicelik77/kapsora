package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestCaseScopeFollowsTheNamedPermissionOnly(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	rc := identity.RequestContext{
		Permissions: map[string]struct{}{PermissionCaseRead: {}, PermissionCaseManage: {}},
		Scopes:      []identity.Scope{org(b)},
		PermissionScopes: map[string][]identity.Scope{
			PermissionCaseRead:   {org(a)},
			PermissionCaseManage: {org(b)},
		},
	}
	read := caseScopeFor(rc, PermissionCaseRead)
	if !read.Restricted() || len(read.OrganizationIDs) != 1 || read.OrganizationIDs[0] != a {
		t.Fatalf("read scope borrowed unrelated manage/flat grants: %+v", read)
	}
	manage := caseScopeFor(rc, PermissionCaseManage)
	if !manage.Restricted() || len(manage.OrganizationIDs) != 1 || manage.OrganizationIDs[0] != b {
		t.Fatalf("manage scope borrowed read grants: %+v", manage)
	}

	rc.PermissionScopes[PermissionCaseRead] = nil
	if got := caseScopeFor(rc, PermissionCaseRead); !got.Restricted() || len(got.OrganizationIDs) != 0 {
		t.Fatalf("missing read provenance opened the tenant: %+v", got)
	}
	rc.PermissionScopes[PermissionCaseRead] = []identity.Scope{
		{Type: "PERSON", ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}},
		{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: uuid.Nil, Valid: true}},
		{Type: "TENANT", ID: uuid.NullUUID{UUID: a, Valid: true}},
	}
	if got := caseScopeFor(rc, PermissionCaseRead); !got.Restricted() || len(got.OrganizationIDs) != 0 {
		t.Fatalf("unsupported/malformed read grants opened the tenant: %+v", got)
	}
	rc.PermissionScopes[PermissionCaseRead] = append(rc.PermissionScopes[PermissionCaseRead], org(a))
	if got := caseScopeFor(rc, PermissionCaseRead); !got.Restricted() || len(got.OrganizationIDs) != 1 || got.OrganizationIDs[0] != a {
		t.Fatalf("invalid grant vetoed a valid organization grant: %+v", got)
	}
	rc.PermissionScopes[PermissionCaseRead] = append(rc.PermissionScopes[PermissionCaseRead], identity.Scope{Type: "TENANT"})
	if got := caseScopeFor(rc, PermissionCaseRead); got.Restricted() {
		t.Fatalf("valid tenant read did not override unrelated organizations: %+v", got)
	}
	delete(rc.Permissions, PermissionCaseRead)
	if got := caseScopeFor(rc, PermissionCaseRead); !got.Restricted() || len(got.OrganizationIDs) != 0 {
		t.Fatalf("scope provenance without permission opened the tenant: %+v", got)
	}
}
