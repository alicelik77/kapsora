package identityhttp_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
)

func TestPublicLoginAcceptsSuspendedCookieForAnotherActiveActor(t *testing.T) {
	s := newServer(t, true)
	oldCookie, _ := s.login(t)

	svc, err := application.New(application.Deps{
		Credentials: identitypg.NewCredentialRepository(s.h.App),
		Sessions:    identitypg.NewSessionStore(s.h.App),
		Policy:      domain.DefaultPolicy(),
		Lockout:     domain.DefaultLockout(),
	})
	if err != nil {
		t.Fatal(err)
	}
	const nextUsername = "another-session@example.test"
	if _, err := svc.CreateAccount(context.Background(), nextUsername, "Another User", nextUsername, testPassword, false); err != nil {
		t.Fatal(err)
	}
	s.h.AdminExec(`UPDATE iam.actor SET status = 'SUSPENDED' WHERE identity_subject = $1`, username)

	rec := s.do(call{method: http.MethodPost, path: "/api/v1/session/login", cookie: oldCookie,
		body: `{"username":"` + nextUsername + `","password":"` + testPassword + `"}`})
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh login with suspended cookie: %d %s", rec.Code, rec.Body.String())
	}
	var newCookie *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == s.cookies.Name() && cookie.Value != "" {
			newCookie = cookie
		}
	}
	if newCookie == nil || newCookie.Value == oldCookie.Value {
		t.Fatal("fresh login did not set a new session cookie")
	}
	if got := s.do(call{method: http.MethodGet, path: "/api/v1/session", cookie: newCookie}); got.Code != http.StatusOK {
		t.Fatalf("new session unusable: %d %s", got.Code, got.Body.String())
	}
}

func TestPublicLogoutClearsSuspendedCookieIdempotently(t *testing.T) {
	s := newServer(t, true)
	cookie, _ := s.login(t)
	s.h.AdminExec(`UPDATE iam.actor SET status = 'SUSPENDED' WHERE identity_subject = $1`, username)

	rec := s.do(call{method: http.MethodPost, path: "/api/v1/session/logout", cookie: cookie})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout with suspended cookie: %d %s", rec.Code, rec.Body.String())
	}
	cleared := sessionCookie(t, rec, s.cookies.Name())
	if cleared.Value != "" || cleared.MaxAge >= 0 {
		t.Fatalf("logout did not clear suspended cookie: %+v", cleared)
	}
}
