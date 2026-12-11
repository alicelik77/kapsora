package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestAuthorizationReadAlternativesFilterParentBeforeList(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	providerA, providerB := f.providerOr, f.otherOr
	q := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person (tenant_id,id,first_name,last_name,normalized_name)
		VALUES ($1,$2,'Other','Member','other member')`, f.tenant, q)
	aRequest := f.seedRequest(t, providerA, line{f.physioDefinition, "1"})
	bOwnRequest := f.seedRequest(t, providerB, line{f.physioDefinition, "1"})
	bForeignRequest := f.seedRequest(t, providerB, line{f.physioDefinition, "1"})
	a := f.authorize(t, aRequest, "mixed-a")
	bOwn := f.authorize(t, bOwnRequest, "mixed-b-own")
	bForeign := f.authorize(t, bForeignRequest, "mixed-b-foreign")
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, aRequest, q)
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, bForeignRequest, q)
	rc := identity.RequestContext{
		TenantID: f.tenant, Principal: identity.Principal{ActorID: f.actor},
		App: identity.AppAny, PersonID: uuid.NullUUID{UUID: f.person, Valid: true},
		Permissions: map[string]struct{}{
			application.PermissionRequestRead: {}, application.PermissionManage: {},
			application.PermissionRedeem: {},
		},
		PermissionScopes: map[string][]identity.Scope{
			application.PermissionRequestRead: {{Type: identity.ScopePerson,
				ID: uuid.NullUUID{UUID: f.person, Valid: true}}},
			application.PermissionManage: {{Type: application.ScopeOrganization,
				ID: uuid.NullUUID{UUID: providerA, Valid: true}}},
			application.PermissionRedeem: {{Type: application.ScopeOrganization,
				ID: uuid.NullUUID{UUID: providerB, Valid: true}}},
		},
	}
	page, err := f.svc.List(ctx, rc, application.AuthorizationFilter{})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("alternative list = %+v, err=%v; want A/Q and B/P only", page, err)
	}
	found := map[uuid.UUID]bool{}
	for _, item := range page.Items {
		found[item.Authorization.ID] = true
	}
	if !found[a.Authorization.ID] || !found[bOwn.Authorization.ID] || found[bForeign.Authorization.ID] {
		t.Fatal("authorization read combined redemption with read alternatives")
	}
	if _, err := f.svc.Get(ctx, rc, bForeign.Authorization.ID); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("B/Q read = %v, want not found", err)
	}
}
