package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// A generic authorization read can combine read grants. Provision generation
// must use only the manage grant on the authorization's actual provider.
func TestGetForProvisionDoesNotBorrowReadScope(t *testing.T) {
	f := newFixture(t)
	requestID := f.seedRequest(t, f.providerOr, line{definition: f.physioDefinition, quantity: "1"})
	auth := f.authorize(t, requestID, "provision-scope-auth")
	provider := identity.Scope{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: f.providerOr, Valid: true}}
	other := identity.Scope{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: f.otherOr, Valid: true}}
	rc := f.rc()
	rc.PermissionScopes = map[string][]identity.Scope{
		application.PermissionRequestRead: {provider},
		application.PermissionManage:      {other},
	}
	if _, err := f.svc.Get(context.Background(), rc, auth.Authorization.ID); err != nil {
		t.Fatalf("read grant should find authorization: %v", err)
	}
	if _, err := f.svc.GetForProvision(context.Background(), rc, auth.Authorization.ID, "provision.generate"); err == nil {
		t.Fatal("read A/manage B disclosed A for provision")
	}
	rc.PermissionScopes[application.PermissionManage] = []identity.Scope{provider}
	if _, err := f.svc.GetForProvision(context.Background(), rc, auth.Authorization.ID, "provision.generate"); err != nil {
		t.Fatalf("manage A should find authorization: %v", err)
	}
}
