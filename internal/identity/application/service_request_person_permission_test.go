package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestPersonRestrictionUsesSameEligibleGrantPermission(t *testing.T) {
	person := uuid.New()
	membership := Membership{ID: uuid.New(), Tenant: TenantSummary{ID: uuid.New()}}
	member := Grant{
		Scope:       identity.Scope{Type: identity.ScopePerson, ID: uuid.NullUUID{UUID: person, Valid: true}},
		Permissions: []string{"service_request.read", "service_request.create"},
	}
	readTenant := Grant{Scope: identity.Scope{Type: ScopeTenant}, Permissions: []string{"service_request.read"}}
	unrelatedTenant := Grant{Scope: identity.Scope{Type: ScopeTenant}, Permissions: []string{"report.read"}}
	a := &Authorizer{}
	for _, tc := range []struct {
		name   string
		app    identity.App
		grants Grants
		read   bool
		create bool
	}{
		{"person only", identity.AppAny, Grants{Items: []Grant{member}}, true, true},
		{"unrelated tenant permission", identity.AppAny, Grants{Items: []Grant{member, unrelatedTenant}}, true, true},
		{"same read permission", identity.AppAny, Grants{Items: []Grant{member, readTenant}}, false, true},
		{"member app ignores tenant", identity.AppMember, Grants{Items: []Grant{member, readTenant}}, true, true},
		{"backoffice app", identity.AppBackoffice, Grants{Items: []Grant{member, readTenant}}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := a.requestContext(identity.Session{}, membership, tc.grants, tc.app, "")
			for _, check := range []struct {
				permission string
				bound      bool
			}{{"service_request.read", tc.read}, {"service_request.create", tc.create}} {
				restriction := rc.PersonRestrictionFor(check.permission)
				if check.bound {
					if restriction == nil || *restriction != person {
						t.Fatalf("%s restriction = %v, want person %s", check.permission, restriction, person)
					}
				} else if restriction != nil {
					t.Fatalf("%s restriction = %v, want unrestricted", check.permission, restriction)
				}
			}
		})
	}
}

func TestMemberWithoutPersonBindingDeniesAllPersons(t *testing.T) {
	rc := identity.RequestContext{App: identity.AppMember, NonPersonPermissions: map[string]struct{}{"service_request.read": {}}}
	if person := rc.PersonRestrictionFor("service_request.read"); person == nil || *person != uuid.Nil {
		t.Fatalf("missing person restriction = %v, want zero UUID", person)
	}
	rc = identity.RequestContext{App: identity.AppAny, Scopes: []identity.Scope{{Type: identity.ScopePerson}}}
	if person := rc.PersonRestrictionFor("service_request.read"); person == nil || *person != uuid.Nil {
		t.Fatalf("invalid PERSON grant restriction = %v, want zero UUID", person)
	}
}
