package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestGraphWaitContextRefreshRejectsIdentitySwitch(t *testing.T) {
	rc := identity.RequestContext{
		TenantID: uuid.New(), MembershipID: uuid.New(), App: identity.AppProvider,
		Principal: identity.Principal{ActorID: uuid.New()},
	}
	for _, tc := range []struct {
		name string
		edit func(*identity.RequestContext)
	}{
		{"tenant", func(f *identity.RequestContext) { f.TenantID = uuid.New() }},
		{"membership", func(f *identity.RequestContext) { f.MembershipID = uuid.New() }},
		{"actor", func(f *identity.RequestContext) { f.Principal.ActorID = uuid.New() }},
		{"app", func(f *identity.RequestContext) { f.App = identity.AppBackoffice }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{refreshContextTx: func(_ context.Context, _ pgx.Tx, old identity.RequestContext) (identity.RequestContext, error) {
				tc.edit(&old)
				return old, nil
			}}
			if _, err := s.currentContextAfterGraphLock(t.Context(), nil, rc); !errors.Is(err, identity.ErrPermissionDenied) {
				t.Fatalf("changed %s identity = %v", tc.name, err)
			}
		})
	}
}
