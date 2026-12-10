package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestDocumentOperationScopePairsPermissionWithValidCurrentAppGrant(t *testing.T) {
	a, b, person := uuid.New(), uuid.New(), uuid.New()
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	base := identity.RequestContext{
		App:         identity.AppProvider,
		Permissions: map[string]struct{}{PermissionRead: {}, PermissionUpload: {}},
		PermissionScopes: map[string][]identity.Scope{
			PermissionRead: {org(a)}, PermissionUpload: {org(b)},
		},
	}
	if read := scopeOf(base, PermissionRead); read.Denied || !read.AllowsOrganization(a) || read.AllowsOrganization(b) {
		t.Fatalf("read borrowed upload scope: %+v", read)
	}
	if upload := scopeOf(base, PermissionUpload); upload.Denied || !upload.AllowsOrganization(b) || upload.AllowsOrganization(a) {
		t.Fatalf("upload borrowed read scope: %+v", upload)
	}
	for name, scopes := range map[string][]identity.Scope{
		"missing":           nil,
		"zero organization": {{Type: ScopeOrganization, ID: uuid.NullUUID{Valid: true}}},
		"malformed tenant":  {{Type: "TENANT", ID: uuid.NullUUID{UUID: a, Valid: true}}},
		"unsupported":       {{Type: "PROVIDER_LOCATION", ID: uuid.NullUUID{UUID: a, Valid: true}}},
	} {
		t.Run(name, func(t *testing.T) {
			rc := base
			rc.PermissionScopes = map[string][]identity.Scope{PermissionRead: scopes}
			if scope := scopeOf(rc, PermissionRead); !scope.Denied || scope.AllowsOrganization(a) {
				t.Fatalf("invalid provenance allowed: %+v", scope)
			}
		})
	}
	withMalformed := base
	withMalformed.PermissionScopes = map[string][]identity.Scope{
		PermissionRead: {{Type: "TENANT", ID: uuid.NullUUID{UUID: a, Valid: true}}, org(a)},
	}
	if scope := scopeOf(withMalformed, PermissionRead); scope.Denied || !scope.AllowsOrganization(a) {
		t.Fatalf("malformed alternative vetoed valid grant: %+v", scope)
	}
	tenant := base
	tenant.App = identity.AppBackoffice
	tenant.PermissionScopes = map[string][]identity.Scope{
		PermissionRead: {{Type: "TENANT"}, org(a)},
	}
	if scope := scopeOf(tenant, PermissionRead); scope.Denied || scope.Restricted() || !scope.AllowsOrganization(b) {
		t.Fatalf("valid tenant grant narrowed by unrelated organization: %+v", scope)
	}
	member := identity.RequestContext{
		App:         identity.AppMember,
		PersonID:    uuid.NullUUID{UUID: person, Valid: true},
		Permissions: map[string]struct{}{PermissionRead: {}},
		PermissionScopes: map[string][]identity.Scope{
			PermissionRead: {{Type: identity.ScopePerson, ID: uuid.NullUUID{UUID: person, Valid: true}}},
		},
	}
	if scope := scopeOf(member, PermissionRead); scope.Denied || !scope.Member() ||
		scope.PersonID == nil || *scope.PersonID != person || scope.AllowsOrganization(a) {
		t.Fatalf("resolved member person scope lost: %+v", scope)
	}
	for _, app := range []identity.App{identity.AppProvider, identity.AppBackoffice, identity.AppAny} {
		member.App = app
		if scope := scopeOf(member, PermissionRead); !scope.Denied {
			t.Fatalf("member person scope leaked to %q: %+v", app, scope)
		}
	}
	member.App = identity.AppMember
	member.PersonID = uuid.NullUUID{}
	if scope := scopeOf(member, PermissionRead); !scope.Denied {
		t.Fatalf("unbound member allowed: %+v", scope)
	}
}

func TestDocumentDuplicateOrganizationGrantsResolveOneDefaultOwner(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	rc := identity.RequestContext{
		App:         identity.AppProvider,
		Permissions: map[string]struct{}{PermissionUpload: {}},
		PermissionScopes: map[string][]identity.Scope{
			PermissionUpload: {org(a), {Type: ScopeOrganization}, org(a)},
		},
	}
	scope := scopeOf(rc, PermissionUpload)
	if scope.Denied || len(scope.OrganizationIDs) != 1 || scope.OrganizationIDs[0] != a {
		t.Fatalf("duplicate grants changed owner set: %+v", scope)
	}
	owner, err := resolveOwner(scope, nil)
	if err != nil || owner == nil || *owner != a {
		t.Fatalf("duplicate grant requires explicit owner: %v, %v", owner, err)
	}
	rc.PermissionScopes[PermissionUpload] = append(rc.PermissionScopes[PermissionUpload], org(b))
	scope = scopeOf(rc, PermissionUpload)
	if len(scope.OrganizationIDs) != 2 {
		t.Fatalf("distinct owners collapsed: %+v", scope)
	}
	if owner, err := resolveOwner(scope, nil); err == nil || owner != nil {
		t.Fatalf("distinct owners defaulted: %v, %v", owner, err)
	}
	if owner, err := resolveOwner(scope, &b); err != nil || owner == nil || *owner != b {
		t.Fatalf("explicit second owner refused: %v, %v", owner, err)
	}
}
