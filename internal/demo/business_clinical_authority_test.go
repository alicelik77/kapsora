package demo

import (
	"testing"

	"github.com/google/uuid"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestDemoClinicalCallersKeepExplicitAuthority(t *testing.T) {
	tenant, actor, provider, person := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	clinical := healthapp.PermissionClinicalRead
	sensitive := healthapp.PermissionSensitiveRead
	for _, tc := range []struct {
		name string
		rc   identity.RequestContext
		kind string
		id   uuid.UUID
	}{
		{"tenant", rcTenant(tenant, actor, clinical), "TENANT", uuid.Nil},
		{"provider", rcOrganization(tenant, actor, provider, clinical), "ORGANIZATION", provider},
		{"person", rcPerson(tenant, actor, person, clinical), "PERSON", person},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scopes := tc.rc.PermissionScopes[clinical]
			if !tc.rc.Has(clinical) || len(scopes) != 1 || scopes[0].Type != tc.kind ||
				scopes[0].ID.UUID != tc.id || scopes[0].ID.Valid != (tc.id != uuid.Nil) {
				t.Fatal("explicit clinical permission lost its caller boundary")
			}
			if tc.rc.Has(sensitive) || len(tc.rc.PermissionScopes[sensitive]) != 0 {
				t.Fatal("clinical permission unexpectedly added sensitive authority")
			}
		})
	}
	member := rcPerson(tenant, actor, person, healthapp.PermissionCaseRead)
	if member.Has(clinical) || member.Has(sensitive) || len(member.PermissionScopes[clinical]) != 0 || len(member.PermissionScopes[sensitive]) != 0 {
		t.Fatal("ordinary member fixture received a clinical grant")
	}
}
