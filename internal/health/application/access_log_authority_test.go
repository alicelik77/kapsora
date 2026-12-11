package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// A direct application caller must be refused before cursor decoding or a
// transaction. The nil pool makes an attempted storage entry observable without
// opening a database connection.
func TestListAccessLogRefusesBeforePagingOrStorage(t *testing.T) {
	codec, err := httpx.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{cursors: codec}
	rc := identity.RequestContext{TenantID: uuid.New()}

	for _, cursor := range []string{"tampered", ""} {
		name := "first page"
		if cursor != "" {
			name = "invalid cursor"
		}
		t.Run(name, func(t *testing.T) {
			var got error
			var reachedStorage bool
			func() {
				defer func() { reachedStorage = recover() != nil }()
				_, got = svc.ListAccessLog(context.Background(), rc, nil, cursor, 1)
			}()
			if reachedStorage {
				t.Fatal("unauthorized application call entered the transaction path")
			}
			if !errors.Is(got, identity.ErrPermissionDenied) {
				t.Fatalf("error = %v, want permission denied before paging", got)
			}
		})
	}
}

func TestTenantAccessLogAuthorityRequiresExactAuditGrant(t *testing.T) {
	id := uuid.New()
	withID := func(kind string) identity.Scope {
		return identity.Scope{Type: kind, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	tenant := identity.Scope{Type: "TENANT"}
	tests := []struct {
		name       string
		permission bool
		audit      []identity.Scope
		other      []identity.Scope
		flat       []identity.Scope
		want       bool
	}{
		{name: "no permission despite matching grant", audit: []identity.Scope{tenant}},
		{name: "flat permission without provenance", permission: true, flat: []identity.Scope{tenant}},
		{name: "empty audit provenance", permission: true, audit: []identity.Scope{}},
		{name: "unrelated tenant grant", permission: true, audit: []identity.Scope{withID("ORGANIZATION")}, other: []identity.Scope{tenant}, flat: []identity.Scope{tenant}},
		{name: "organization", permission: true, audit: []identity.Scope{withID("ORGANIZATION")}},
		{name: "person", permission: true, audit: []identity.Scope{withID("PERSON")}},
		{name: "program", permission: true, audit: []identity.Scope{withID("PROGRAM")}},
		{name: "provider location", permission: true, audit: []identity.Scope{withID("PROVIDER_LOCATION")}},
		{name: "work queue", permission: true, audit: []identity.Scope{withID("WORK_QUEUE")}},
		{name: "unknown scope", permission: true, audit: []identity.Scope{withID("FUTURE_SCOPE")}},
		{name: "tenant with nonzero id", permission: true, audit: []identity.Scope{withID("TENANT")}},
		{name: "tenant with valid zero id", permission: true, audit: []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: uuid.Nil, Valid: true}}}},
		{name: "tenant with invalid nonzero id", permission: true, audit: []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: id}}}},
		{name: "tenant in AppAny", permission: true, audit: []identity.Scope{tenant}, want: true},
		{name: "valid tenant among malformed alternatives", permission: true, audit: []identity.Scope{withID("TENANT"), withID("PERSON"), tenant}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rc := identity.RequestContext{
				App:         identity.AppAny,
				Permissions: map[string]struct{}{},
				PermissionScopes: map[string][]identity.Scope{
					PermissionAuditRead:    tc.audit,
					"health.clinical.read": tc.other,
				},
				Scopes: tc.flat,
			}
			if tc.permission {
				rc.Permissions[PermissionAuditRead] = struct{}{}
			}
			if got := CanReadTenantAccessLog(rc); got != tc.want {
				t.Fatalf("authority = %t, want %t", got, tc.want)
			}
		})
	}
}
