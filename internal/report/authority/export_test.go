package authority_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/report/authority"
)

func TestExportPermissionKeepsItsOwnScope(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	rc := identity.RequestContext{
		Permissions: map[string]struct{}{
			authority.Export: {}, authority.ExportSensitive: {}, authority.Read: {},
		},
		// Flattened scope contains both providers and cannot decide this request.
		Scopes: []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: b, Valid: true}}},
		PermissionScopes: map[string][]identity.Scope{
			authority.Export:          {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: a, Valid: true}}},
			authority.ExportSensitive: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: b, Valid: true}}},
			authority.Read:            {{Type: "TENANT"}},
		},
	}
	if !authority.For(rc, authority.Export).Allows(&a) || authority.For(rc, authority.Export).Allows(&b) || authority.For(rc, authority.Export).Allows(nil) {
		t.Fatal("ordinary export must remain at its own organization grant")
	}
	if authority.For(rc, authority.ExportSensitive).Allows(&a) || !authority.For(rc, authority.ExportSensitive).Allows(&b) {
		t.Fatal("sensitive grant must be checked independently for the same provider")
	}
	if !authority.For(rc, authority.Read).Allows(nil) {
		t.Fatal("the separate read grant should retain tenant scope")
	}
}

func TestExportPermissionRejectsMissingOrMalformedProvenance(t *testing.T) {
	a := uuid.New()
	cases := []identity.Scope{
		{Type: "PERSON", ID: uuid.NullUUID{UUID: a, Valid: true}},
		{Type: "ORGANIZATION"},
		{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: uuid.Nil, Valid: true}},
		{Type: "TENANT", ID: uuid.NullUUID{UUID: a, Valid: true}},
	}
	for _, grant := range cases {
		rc := identity.RequestContext{
			Permissions:      map[string]struct{}{authority.Export: {}},
			PermissionScopes: map[string][]identity.Scope{authority.Export: {grant}},
		}
		scope := authority.For(rc, authority.Export)
		if scope.Allows(nil) || scope.Allows(&a) || len(scope.IDs()) != 1 || scope.IDs()[0] != uuid.Nil {
			t.Errorf("malformed %s grant widened export authority", grant.Type)
		}
	}
	rc := identity.RequestContext{Permissions: map[string]struct{}{authority.Export: {}}}
	if authority.For(rc, authority.Export).Allows(&a) {
		t.Fatal("a permission without grant provenance must fail closed")
	}
}
