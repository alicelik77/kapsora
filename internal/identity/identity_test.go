package identity

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestRequireAndStepUp(t *testing.T) {
	ctx := context.Background()
	if _, err := Require(ctx, "organization.read"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("no context: err = %v", err)
	}

	rc := RequestContext{
		TenantID:    uuid.New(),
		Permissions: map[string]struct{}{"organization.read": {}},
	}
	ctx = WithRequestContext(ctx, rc)

	if _, err := Require(ctx, "organization.read"); err != nil {
		t.Fatalf("granted permission rejected: %v", err)
	}
	if _, err := Require(ctx, "organization.manage"); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("missing permission: err = %v", err)
	}
	if _, err := RequireStepUp(ctx, "organization.read"); !errors.Is(err, ErrStepUpRequired) {
		t.Fatalf("without step-up: err = %v", err)
	}

	rc.StepUpValid = true
	if _, err := RequireStepUp(WithRequestContext(ctx, rc), "organization.read"); err != nil {
		t.Fatalf("with step-up: %v", err)
	}
}

func TestCanActForOrganizationRequiresSamePermissionGrantScope(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	rc := RequestContext{Permissions: map[string]struct{}{"batch.create": {}},
		Scopes: []Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: b, Valid: true}}}}
	if rc.CanActForOrganization("batch.create", b) {
		t.Fatal("flattened scope alone widened batch.create")
	}
	for _, scope := range []Scope{
		{Type: ScopePerson, ID: uuid.NullUUID{UUID: b, Valid: true}},
		{Type: "PROGRAM", ID: uuid.NullUUID{UUID: b, Valid: true}},
		{Type: "TENANT", ID: uuid.NullUUID{UUID: b, Valid: true}},
		{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: b}},
		{Type: "ORGANIZATION", ID: uuid.NullUUID{Valid: true}},
	} {
		rc.PermissionScopes = map[string][]Scope{"batch.create": {scope}}
		if rc.CanActForOrganization("batch.create", b) {
			t.Fatalf("malformed or unsupported scope granted organization: %+v", scope)
		}
	}
	rc.PermissionScopes = map[string][]Scope{"batch.create": {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: a, Valid: true}}},
		"invoice.read": {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: b, Valid: true}}}}
	if !rc.CanActForOrganization("batch.create", a) || rc.CanActForOrganization("batch.create", b) {
		t.Fatal("permission borrowed another grant's organization")
	}
	rc.PermissionScopes["batch.create"] = []Scope{{Type: "TENANT"}}
	if !rc.CanActForOrganization("batch.create", a) || !rc.CanActForOrganization("batch.create", b) {
		t.Fatal("well-formed tenant grant did not authorize provider")
	}
	delete(rc.Permissions, "batch.create")
	if rc.CanActForOrganization("batch.create", a) {
		t.Fatal("provenance without current permission authorized provider")
	}
}
