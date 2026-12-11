package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
)

func TestLoadSessionRejectsSuspendedActorBeforeAnyProfileRequest(t *testing.T) {
	f := newFixture(t, "suspended-session@example.test")
	view, err := f.login(t, "suspended-session@example.test", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`UPDATE iam.actor SET status = 'SUSPENDED' WHERE id = $1`, f.actorID)

	if _, err := f.svc.LoadSession(context.Background(), view.Session.ID); !errors.Is(err, application.ErrActorSuspended) {
		t.Fatalf("suspended session loaded: %v", err)
	}
	if _, err := f.svc.LoadSession(context.Background(), view.Session.ID); !errors.Is(err, identity.ErrSessionNotFound) {
		t.Fatalf("suspended session was not deleted: %v", err)
	}
}

func TestLoadSessionRejectsDeletedActorSession(t *testing.T) {
	f := newFixture(t, "deleted-session@example.test")
	view, err := f.login(t, "deleted-session@example.test", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`DELETE FROM iam.actor WHERE id = $1`, f.actorID)

	if _, err := f.svc.LoadSession(context.Background(), view.Session.ID); !errors.Is(err, identity.ErrSessionNotFound) {
		t.Fatalf("deleted actor session loaded: %v", err)
	}
}
