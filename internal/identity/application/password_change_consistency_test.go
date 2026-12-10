package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
)

type pausedLoginStore struct {
	application.SessionRepository
	reached    chan struct{}
	release    chan struct{}
	rehashSeen chan bool
	once       sync.Once
}

func (p *pausedLoginStore) CreateReplacingWithMeta(ctx context.Context, session identity.Session, meta application.SessionMeta, previousID, expectedHash, rehashHash string, lockout domain.Lockout, now func() time.Time) (bool, error) {
	if p.rehashSeen != nil {
		p.rehashSeen <- rehashHash != ""
	}
	p.once.Do(func() { close(p.reached) })
	select {
	case <-p.release:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return p.SessionRepository.CreateReplacingWithMeta(ctx, session, meta, previousID, expectedHash, rehashHash, lockout, now)
}

type pausedPasswordRepo struct {
	application.CredentialRepository
	reached chan struct{}
	release chan struct{}
	once    sync.Once
}

func (p *pausedPasswordRepo) ChangePasswordPreservingSession(ctx context.Context, actorID uuid.UUID, callerID, expectedHash, nextHash string, now func() time.Time, policy domain.Policy, lockout domain.Lockout) error {
	p.once.Do(func() { close(p.reached) })
	select {
	case <-p.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return p.CredentialRepository.ChangePasswordPreservingSession(ctx, actorID, callerID, expectedHash, nextHash, now, policy, lockout)
}

func closeIfOpen(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func waitForPause(t *testing.T, reached <-chan struct{}) {
	t.Helper()
	select {
	case <-reached:
	case <-time.After(time.Minute):
		t.Fatal("concurrent operation did not reach repository pause")
	}
}

func waitForError(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(time.Minute):
		t.Fatal("concurrent operation did not return")
		return nil
	}
}

func TestPasswordChangeRejectsPausedOldPasswordLogin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rehash bool
	}{{"normal", false}, {"optional_rehash", true}} {
		t.Run(tc.name, func(t *testing.T) {
			username := "stale-login-" + tc.name + "@example.test"
			f := newFixture(t, username)
			caller, err := f.login(t, username, testPassword)
			if err != nil {
				t.Fatal(err)
			}
			if tc.rehash {
				weak := domain.DefaultPasswordParams()
				weak.MemoryKiB /= 2
				weakHash, err := domain.HashPassword(testPassword, weak)
				if err != nil {
					t.Fatal(err)
				}
				f.h.AdminExec(`UPDATE iam.credential SET password_hash=$2 WHERE actor_id=$1`, f.actorID, weakHash)
			}
			repo := &pausedLoginStore{
				SessionRepository: identitypg.NewSessionStore(f.h.App),
				reached:           make(chan struct{}), release: make(chan struct{}), rehashSeen: make(chan bool, 1),
			}
			defer closeIfOpen(repo.release)
			paused, err := application.New(application.Deps{
				Credentials: identitypg.NewCredentialRepository(f.h.App), Sessions: repo,
				Audit: f.events.sink, Policy: domain.DefaultPolicy(), Lockout: domain.DefaultLockout(), Now: f.clock.Now,
			})
			if err != nil {
				t.Fatal(err)
			}
			loginResult := make(chan error, 1)
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			go func() {
				_, err := paused.Login(ctx, application.LoginInput{Username: username, Password: testPassword})
				loginResult <- err
			}()
			waitForPause(t, repo.reached) // verified, but no replacement transaction begun
			if got := <-repo.rehashSeen; got != tc.rehash {
				t.Fatalf("optional rehash = %v, want %v", got, tc.rehash)
			}
			if err := f.svc.ChangePassword(context.Background(), caller.Session.ID, testPassword, newPassword); err != nil {
				t.Fatalf("password change: %v", err)
			}
			closeIfOpen(repo.release)
			if err := waitForError(t, loginResult); !errors.Is(err, application.ErrInvalidCredentials) {
				t.Fatalf("stale login error = %v, want invalid credentials", err)
			}
			if _, err := f.svc.LoadSession(context.Background(), caller.Session.ID); err != nil {
				t.Fatalf("caller session lost: %v", err)
			}
			var sessions int
			if err := f.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM iam.session WHERE actor_id=$1`, f.actorID).Scan(&sessions); err != nil {
				t.Fatal(err)
			}
			if sessions != 1 {
				t.Fatalf("stale login created a session: count=%d", sessions)
			}
			if _, err := f.login(t, username, newPassword); err != nil {
				t.Fatalf("new password rejected after stale login: %v", err)
			}
		})
	}
}

func TestCompetingPasswordChangesRejectStaleProof(t *testing.T) {
	f := newFixture(t, "competing-change@example.test")
	caller, err := f.login(t, "competing-change@example.test", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	creds := &pausedPasswordRepo{
		CredentialRepository: identitypg.NewCredentialRepository(f.h.App),
		reached:              make(chan struct{}), release: make(chan struct{}),
	}
	defer closeIfOpen(creds.release)
	paused, err := application.New(application.Deps{
		Credentials: creds, Sessions: identitypg.NewSessionStore(f.h.App),
		Policy: domain.DefaultPolicy(), Lockout: domain.DefaultLockout(), Now: f.clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	first := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	go func() {
		first <- paused.ChangePassword(ctx, caller.Session.ID, testPassword, "ilk uzun yeni parola 42")
	}()
	waitForPause(t, creds.reached) // first change verified and hashed against old credential
	if err := f.svc.ChangePassword(context.Background(), caller.Session.ID, testPassword, newPassword); err != nil {
		t.Fatalf("winning change: %v", err)
	}
	closeIfOpen(creds.release)
	if err := waitForError(t, first); !errors.Is(err, application.ErrInvalidCredentials) {
		t.Fatalf("stale change error = %v, want invalid credentials", err)
	}
	if _, err := f.login(t, "competing-change@example.test", newPassword); err != nil {
		t.Fatalf("winning password did not work: %v", err)
	}
	if _, err := f.login(t, "competing-change@example.test", "ilk uzun yeni parola 42"); !errors.Is(err, application.ErrInvalidCredentials) {
		t.Fatalf("losing password unexpectedly worked: %v", err)
	}
}

func TestLoginRehashPreservesMustChangePassword(t *testing.T) {
	f := newFixture(t, "rehash-required@example.test")
	weak := domain.DefaultPasswordParams()
	weak.MemoryKiB /= 2
	weakHash, err := domain.HashPassword(testPassword, weak)
	if err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`UPDATE iam.credential SET password_hash=$2,must_change_password=true,password_updated_at=clock_timestamp()-interval '1 day' WHERE actor_id=$1`, f.actorID, weakHash)
	var beforeUpdatedAt time.Time
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT password_updated_at FROM iam.credential WHERE actor_id=$1`, f.actorID).Scan(&beforeUpdatedAt); err != nil {
		t.Fatal(err)
	}
	view, err := f.login(t, "rehash-required@example.test", testPassword)
	if err != nil || !view.MustChangePassword {
		t.Fatalf("rehash login: err=%v mustChange=%v", err, view.MustChangePassword)
	}
	var currentHash string
	var mustChange bool
	var afterUpdatedAt time.Time
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT password_hash,must_change_password,password_updated_at FROM iam.credential WHERE actor_id=$1`, f.actorID).Scan(&currentHash, &mustChange, &afterUpdatedAt); err != nil {
		t.Fatal(err)
	}
	if currentHash == weakHash || !mustChange || !afterUpdatedAt.Equal(beforeUpdatedAt) {
		t.Fatalf("rehash/policy state: rehashed=%v mustChange=%v passwordAgeRetained=%v", currentHash != weakHash, mustChange, afterUpdatedAt.Equal(beforeUpdatedAt))
	}
}

func TestPasswordChangeRechecksCallerAndActorAfterProof(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*fixture, string)
		want   error
	}{
		{"caller_revoked", func(f *fixture, callerID string) {
			f.h.AdminExec(`DELETE FROM iam.session WHERE id_hash=$1`, domain.TokenHash(callerID))
		}, identity.ErrSessionNotFound},
		{"actor_suspended", func(f *fixture, _ string) {
			f.h.AdminExec(`UPDATE iam.actor SET status='SUSPENDED' WHERE id=$1`, f.actorID)
		}, application.ErrActorSuspended},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, tc.name+"@example.test")
			caller, err := f.login(t, tc.name+"@example.test", testPassword)
			if err != nil {
				t.Fatal(err)
			}
			creds := &pausedPasswordRepo{
				CredentialRepository: identitypg.NewCredentialRepository(f.h.App),
				reached:              make(chan struct{}), release: make(chan struct{}),
			}
			defer closeIfOpen(creds.release)
			paused, err := application.New(application.Deps{
				Credentials: creds, Sessions: identitypg.NewSessionStore(f.h.App),
				Policy: domain.DefaultPolicy(), Lockout: domain.DefaultLockout(), Now: f.clock.Now,
			})
			if err != nil {
				t.Fatal(err)
			}
			var before string
			if err := f.h.Admin.QueryRow(context.Background(), `SELECT password_hash FROM iam.credential WHERE actor_id=$1`, f.actorID).Scan(&before); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- paused.ChangePassword(ctx, caller.Session.ID, testPassword, newPassword) }()
			waitForPause(t, creds.reached)
			tc.mutate(f, caller.Session.ID)
			closeIfOpen(creds.release)
			if err := waitForError(t, result); !errors.Is(err, tc.want) {
				t.Fatalf("post-proof refusal = %v, want %v", err, tc.want)
			}
			var after string
			if err := f.h.Admin.QueryRow(context.Background(), `SELECT password_hash FROM iam.credential WHERE actor_id=$1`, f.actorID).Scan(&after); err != nil {
				t.Fatal(err)
			}
			if after != before {
				t.Fatal("refused password change updated credential")
			}
		})
	}
}
