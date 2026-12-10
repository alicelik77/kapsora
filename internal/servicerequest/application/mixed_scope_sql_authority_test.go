package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/servicerequest/application"
)

func TestRequestMixedPersonProviderBranchesFilterBeforeList(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	providerA, providerB := f.providerOr, f.otherOr
	q := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person (tenant_id,id,first_name,last_name,normalized_name)
		VALUES ($1,$2,'Other','Member','other member')`, f.tenant, q)
	a := f.create(t)
	createB := func() uuid.UUID {
		in := f.input()
		in.ProviderOrganizationID = &providerB
		view, err := f.svc.Create(ctx, f.rc(), in)
		if err != nil {
			t.Fatal(err)
		}
		return view.Request.ID
	}
	bOwn := createB()
	bForeign := createB()
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, a.Request.ID, q)
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, bForeign, q)
	rc := identity.RequestContext{
		TenantID: f.tenant, Principal: identity.Principal{ActorID: f.actor},
		App: identity.AppAny, PersonID: uuid.NullUUID{UUID: f.person, Valid: true},
		Permissions: map[string]struct{}{application.PermissionRead: {}, application.PermissionCreate: {}},
		PermissionScopes: map[string][]identity.Scope{
			application.PermissionRead: {
				{Type: identity.ScopePerson, ID: uuid.NullUUID{UUID: f.person, Valid: true}},
				{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: providerA, Valid: true}},
			},
			application.PermissionCreate: {{Type: application.ScopeOrganization,
				ID: uuid.NullUUID{UUID: providerB, Valid: true}}},
		},
	}
	page, err := f.svc.List(ctx, rc, application.ListFilter{})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("mixed list = %+v, err=%v; want A/Q and B/P only", page, err)
	}
	found := map[uuid.UUID]bool{}
	for _, item := range page.Items {
		found[item.Request.ID] = true
	}
	if !found[a.Request.ID] || !found[bOwn] || found[bForeign] {
		t.Fatal("mixed list combined unrelated create scope with read authority")
	}
	if _, err := f.svc.Get(ctx, rc, bForeign); !errors.Is(err, application.ErrRequestNotFound) {
		t.Fatalf("B/Q read = %v, want not found", err)
	}
}
