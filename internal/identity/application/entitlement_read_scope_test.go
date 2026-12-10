package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestEntitlementReadCapabilityKeepsGrantScopeBeforeFlattening(t *testing.T) {
	person := uuid.New()
	membership := Membership{ID: uuid.New(), Tenant: TenantSummary{ID: uuid.New()}}
	member := Grant{Scope: identity.Scope{Type: identity.ScopePerson, ID: uuid.NullUUID{UUID: person, Valid: true}}, Permissions: []string{"entitlement.read"}}
	unrelatedTenant := Grant{Scope: identity.Scope{Type: ScopeTenant}, Permissions: []string{"report.read"}}
	entitlementTenant := Grant{Scope: identity.Scope{Type: ScopeTenant}, Permissions: []string{"entitlement.read"}}
	a := &Authorizer{}
	for _, tc := range []struct {
		name   string
		grants Grants
		app    identity.App
		want   bool
	}{
		{"member only", Grants{Items: []Grant{member}}, identity.AppMember, false},
		{"unrelated tenant grant", Grants{Items: []Grant{member, unrelatedTenant}}, identity.AppAny, false},
		{"entitlement tenant grant", Grants{Items: []Grant{member, entitlementTenant}}, identity.AppAny, true},
		{"member app excludes tenant grant", Grants{Items: []Grant{member, entitlementTenant}}, identity.AppMember, false},
		{"backoffice tenant grant", Grants{Items: []Grant{member, entitlementTenant}}, identity.AppBackoffice, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := a.requestContext(identity.Session{}, membership, tc.grants, tc.app, "")
			if !rc.Has("entitlement.read") || rc.EntitlementReadUnrestricted != tc.want {
				t.Fatalf("app %q: read=%t unrestricted=%t; want unrestricted=%t", tc.app, rc.Has("entitlement.read"), rc.EntitlementReadUnrestricted, tc.want)
			}
		})
	}
}
