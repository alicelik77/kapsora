package demo

import (
	"testing"

	"github.com/google/uuid"

	claimapp "github.com/celikbros/kapsora/internal/claim/application"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestDemoHealthCaseCallersKeepExplicitAuthority(t *testing.T) {
	tenant, actor, provider, person := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	basePermissions := []string{healthapp.PermissionCaseRead, healthapp.PermissionCaseManage,
		healthapp.PermissionReportManage, healthapp.PermissionReportReview,
		claimapp.PermissionRead, claimapp.PermissionCreate, claimapp.PermissionSubmit,
		claimapp.PermissionMedicalReview, claimapp.PermissionFinancialReview, claimapp.PermissionCancel}
	for _, permission := range basePermissions {
		t.Run(permission, func(t *testing.T) {
			for _, tc := range []struct {
				name string
				rc   identity.RequestContext
				kind string
				id   uuid.UUID
			}{
				{"tenant", rcTenant(tenant, actor, permission), "TENANT", uuid.Nil},
				{"provider", rcOrganization(tenant, actor, provider, permission), "ORGANIZATION", provider},
				{"person", rcPerson(tenant, actor, person, permission), "PERSON", person},
			} {
				t.Run(tc.name, func(t *testing.T) {
					scopes := tc.rc.PermissionScopes[permission]
					if !tc.rc.Has(permission) || len(scopes) != 1 || scopes[0].Type != tc.kind ||
						scopes[0].ID.UUID != tc.id || scopes[0].ID.Valid != (tc.id != uuid.Nil) {
						t.Fatal("explicit base permission lost its caller boundary")
					}
					for _, other := range append(append([]string(nil), basePermissions...),
						healthapp.PermissionClinicalRead, healthapp.PermissionSensitiveRead) {
						if other != permission && (tc.rc.Has(other) || len(tc.rc.PermissionScopes[other]) != 0) {
							t.Fatal("base fixture added an unrequested permission")
						}
					}
				})
			}
		})
	}
	clinicalOnly := rcTenant(tenant, actor, healthapp.PermissionClinicalRead)
	for _, permission := range basePermissions {
		if clinicalOnly.Has(permission) || len(clinicalOnly.PermissionScopes[permission]) != 0 {
			t.Fatal("clinical fixture acquired base authority")
		}
	}
}
