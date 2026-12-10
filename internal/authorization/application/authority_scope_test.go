package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestAuthorizationReadAlternativesStayIndependent(t *testing.T) {
	providerA, providerB, personP := uuid.New(), uuid.New(), uuid.New()
	rc := identity.RequestContext{
		App: identity.AppAny, PersonID: uuid.NullUUID{UUID: personP, Valid: true},
		Permissions: map[string]struct{}{
			PermissionRequestRead: {}, PermissionManage: {}, PermissionRedeem: {},
		},
		PermissionScopes: map[string][]identity.Scope{
			PermissionRequestRead: {{Type: identity.ScopePerson, ID: uuid.NullUUID{UUID: personP, Valid: true}}},
			PermissionManage:      {{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: providerA, Valid: true}}},
			PermissionRedeem:      {{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: providerB, Valid: true}}},
		},
	}
	read := scopeOf(rc, PermissionManage, PermissionRecord, PermissionRequestRead)
	if read.AllowTenant || read.AllowedPersonID == nil || *read.AllowedPersonID != personP ||
		len(read.OrganizationIDs) != 1 || read.OrganizationIDs[0] != providerA {
		t.Fatal("read borrowed redemption scope or lost a declared alternative")
	}
	manage := scopeOf(rc, PermissionManage)
	if manage.AllowTenant || manage.AllowedPersonID != nil ||
		len(manage.OrganizationIDs) != 1 || manage.OrganizationIDs[0] != providerA {
		t.Fatal("manage borrowed read/redeem authority")
	}
}

func TestDelegatedScopeDoesNotBorrowOrdinaryManageGrant(t *testing.T) {
	providerA, providerB := uuid.New(), uuid.New()
	rc := identity.RequestContext{
		App: identity.AppAny,
		Permissions: map[string]struct{}{
			PermissionManage: {}, "health.case.manage": {},
		},
		PermissionScopes: map[string][]identity.Scope{
			PermissionManage:     {{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: providerA, Valid: true}}},
			"health.case.manage": {{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: providerB, Valid: true}}},
		},
	}
	delegated := delegatedScope(rc, PermissionManage, []string{"health.case.manage"})
	if delegated.AllowTenant || delegated.AllowedPersonID != nil ||
		len(delegated.OrganizationIDs) != 1 || delegated.OrganizationIDs[0] != providerB {
		t.Fatal("delegated command borrowed ordinary manage scope")
	}
	delete(rc.PermissionScopes, "health.case.manage")
	denied := delegatedScope(rc, PermissionManage, []string{"health.case.manage"})
	if denied.AllowTenant || denied.AllowedPersonID != nil || len(denied.OrganizationIDs) != 0 {
		t.Fatal("missing delegated provenance fell back to ordinary manage grant")
	}
}
