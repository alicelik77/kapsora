package demo

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestDemoRequestAuthorizationCallersCarryOnlyRequestedAuthority(t *testing.T) {
	tenant, actor, provider, person := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	permissions := []string{"service_request.read", "service_request.create", "service_request.submit", "service_request.review", "service_request.cancel", "authorization.manage", "fulfilment.record", "voucher.redeem", "accommodation.booking.create", "accommodation.booking.manage"}
	for _, permission := range permissions {
		t.Run(permission, func(t *testing.T) {
			for _, tc := range []struct {
				rc   identity.RequestContext
				kind string
				id   uuid.UUID
			}{
				{rcTenant(tenant, actor, permission), "TENANT", uuid.Nil},
				{rcOrganization(tenant, actor, provider, permission), "ORGANIZATION", provider},
				{rcPerson(tenant, actor, person, permission), "PERSON", person},
			} {
				scopes := tc.rc.PermissionScopes[permission]
				if len(tc.rc.Permissions) != 1 || !tc.rc.Has(permission) || len(tc.rc.PermissionScopes) != 1 || len(scopes) != 1 || scopes[0].Type != tc.kind || scopes[0].ID.UUID != tc.id || scopes[0].ID.Valid != (tc.id != uuid.Nil) {
					t.Fatal("seed caller lost explicit authority or acquired an unrequested grant")
				}
			}
		})
	}
	if rc := rcTenant(tenant, actor); len(rc.Permissions) != 0 || len(rc.PermissionScopes) != 0 {
		t.Fatal("empty seed caller acquired authority")
	}
}
