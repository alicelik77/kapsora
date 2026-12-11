package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestLegalHoldScopeUsesOnlyStaffOperationProvenance(t *testing.T) {
	tenant, membership, actor, own, foreign := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	base := func() identity.RequestContext {
		return identity.RequestContext{
			TenantID: tenant, MembershipID: membership,
			Principal: identity.Principal{ActorID: actor}, App: identity.AppProvider,
			Permissions: map[string]struct{}{PermissionLegalHold: {}},
			PermissionScopes: map[string][]identity.Scope{
				PermissionLegalHold: {{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: own, Valid: true}}},
			},
		}
	}
	for _, tc := range []struct {
		name  string
		edit  func(*identity.RequestContext)
		allow bool
	}{
		{"valid organization", func(*identity.RequestContext) {}, true},
		{"missing permission", func(rc *identity.RequestContext) { delete(rc.Permissions, PermissionLegalHold) }, false},
		{"missing scopes", func(rc *identity.RequestContext) { delete(rc.PermissionScopes, PermissionLegalHold) }, false},
		{"empty scopes", func(rc *identity.RequestContext) { rc.PermissionScopes[PermissionLegalHold] = []identity.Scope{} }, false},
		{"zero organization", func(rc *identity.RequestContext) {
			rc.PermissionScopes[PermissionLegalHold] = []identity.Scope{{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: uuid.Nil, Valid: true}}}
		}, false},
		{"invalid organization", func(rc *identity.RequestContext) {
			rc.PermissionScopes[PermissionLegalHold] = []identity.Scope{{Type: ScopeOrganization}}
		}, false},
		{"unsupported person", func(rc *identity.RequestContext) {
			rc.PermissionScopes[PermissionLegalHold] = []identity.Scope{{Type: identity.ScopePerson, ID: uuid.NullUUID{UUID: own, Valid: true}}}
		}, false},
		{"wrong app tenant", func(rc *identity.RequestContext) {
			rc.PermissionScopes[PermissionLegalHold] = []identity.Scope{{Type: "TENANT"}}
		}, false},
		{"member", func(rc *identity.RequestContext) {
			rc.App = identity.AppMember
			rc.PersonID = uuid.NullUUID{UUID: own, Valid: true}
		}, false},
		{"any app", func(rc *identity.RequestContext) { rc.App = identity.AppAny }, false},
		{"actorless", func(rc *identity.RequestContext) { rc.Principal.ActorID = uuid.Nil }, false},
		{"tenantless", func(rc *identity.RequestContext) { rc.TenantID = uuid.Nil }, false},
		{"membershipless", func(rc *identity.RequestContext) { rc.MembershipID = uuid.Nil }, false},
		{"unrelated permission", func(rc *identity.RequestContext) {
			rc.PermissionScopes[PermissionLegalHold] = nil
			rc.PermissionScopes[PermissionRead] = []identity.Scope{{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: own, Valid: true}}}
			rc.Scopes = rc.PermissionScopes[PermissionRead]
		}, false},
		{"valid plus malformed", func(rc *identity.RequestContext) {
			rc.PermissionScopes[PermissionLegalHold] = append(rc.PermissionScopes[PermissionLegalHold], identity.Scope{Type: "TENANT", ID: uuid.NullUUID{UUID: foreign, Valid: true}}, identity.Scope{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: uuid.Nil, Valid: true}})
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := base()
			tc.edit(&rc)
			if got := LegalHoldAllowed(rc); got != tc.allow {
				t.Fatalf("allowed = %t, want %t", got, tc.allow)
			}
		})
	}

	rc := base()
	rc.PermissionScopes[PermissionLegalHold] = []identity.Scope{
		{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: own, Valid: true}},
		{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: own, Valid: true}},
		{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: foreign, Valid: true}},
	}
	scope := legalHoldScopeOf(rc)
	if scope.Denied || len(scope.OrganizationIDs) != 2 || !scope.AllowsOrganization(own) || !scope.AllowsOrganization(foreign) {
		t.Fatalf("deduplicated organization scope = %+v", scope)
	}

	rc.App = identity.AppBackoffice
	rc.PermissionScopes[PermissionLegalHold] = []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: foreign}}, {Type: "TENANT"}}
	scope = legalHoldScopeOf(rc)
	if scope.Denied || scope.Restricted() {
		t.Fatalf("valid tenant alternative was vetoed: %+v", scope)
	}
}
