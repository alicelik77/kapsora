package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestRequestScopeUsesSelectedPermissionBranches(t *testing.T) {
	providerA, providerB, personP, personQ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	rc := identity.RequestContext{
		App: identity.AppAny, PersonID: uuid.NullUUID{UUID: personP, Valid: true},
		Permissions: map[string]struct{}{PermissionRead: {}, PermissionCreate: {}},
		PermissionScopes: map[string][]identity.Scope{
			PermissionRead: {
				{Type: identity.ScopePerson, ID: uuid.NullUUID{UUID: personP, Valid: true}},
				{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: providerA, Valid: true}},
				{Type: "TENANT", ID: uuid.NullUUID{UUID: providerB, Valid: true}},
				{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: uuid.Nil, Valid: true}},
			},
			PermissionCreate: {{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: providerB, Valid: true}}},
		},
	}
	read := scopeOf(rc, PermissionRead)
	if !read.Allows(personP, nil) || !read.Allows(personQ, &providerA) ||
		read.Allows(personQ, &providerB) {
		t.Fatal("read scope borrowed create provider or rejected a valid own branch")
	}
	create := scopeOf(rc, PermissionCreate)
	if create.Allows(personP, nil) || create.Allows(personQ, &providerA) ||
		!create.Allows(personQ, &providerB) {
		t.Fatal("create scope borrowed read person/provider")
	}
	delete(rc.PermissionScopes, PermissionCreate)
	if scopeOf(rc, PermissionCreate).Allows(personQ, &providerB) {
		t.Fatal("permission without grant provenance became unrestricted")
	}
}

func TestMemberRequestScopeAlwaysRequiresBoundPerson(t *testing.T) {
	personP, personQ := uuid.New(), uuid.New()
	rc := identity.RequestContext{
		App: identity.AppMember, PersonID: uuid.NullUUID{UUID: personP, Valid: true},
		Permissions:      map[string]struct{}{PermissionRead: {}},
		PermissionScopes: map[string][]identity.Scope{PermissionRead: {{Type: "TENANT"}}},
	}
	if !scopeOf(rc, PermissionRead).Allows(personP, nil) ||
		scopeOf(rc, PermissionRead).Allows(personQ, nil) {
		t.Fatal("member cap did not bind broad grant")
	}
	rc.PersonID = uuid.NullUUID{}
	if scopeOf(rc, PermissionRead).Allows(personP, nil) {
		t.Fatal("unbound member retained authority")
	}
}
