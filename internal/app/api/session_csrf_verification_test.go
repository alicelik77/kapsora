package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
)

// sessionCSRFRequest goes through newRouter while allowing the cookie and CSRF
// header to vary independently. Values are deliberately absent from failures.
func sessionCSRFRequest(t *testing.T, p *hf013nPilot, cookie *http.Cookie, csrf, method, path string, body any, key string) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", p.tenant.String())
	req.Header.Set("X-Kapsora-App", "provider")
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	p.router.ServeHTTP(rec, req)
	return rec
}

func sessionCSRFExpectProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var problem map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatalf("status=%d: invalid problem body: %v", rec.Code, err)
	}
	if rec.Code != status || problem["code"] != code {
		t.Fatalf("problem: status=%d code=%v, want %d/%s", rec.Code, problem["code"], status, code)
	}
}

func sessionCSRFNewSession(t *testing.T, p *hf013nPilot, name string) {
	t.Helper()
	a := p.actors[name]
	view, err := p.ident.service.Login(context.Background(), identityapp.LoginInput{
		Username: a.username, Password: hf013nPassword,
	})
	if err != nil {
		t.Fatalf("renew fixture session: %v", err)
	}
	if err := p.ident.service.SetActiveTenant(context.Background(), view.Session.ID, p.tenant); err != nil {
		t.Fatalf("select fixture tenant: %v", err)
	}
	a.cookie = &http.Cookie{Name: "kapsora_session", Value: view.Session.ID}
	a.csrf = domain.DeriveCSRFToken(p.cfg.Session.SigningKey, view.Session.ID)
}

func TestSessionCSRFInvalidSessionsCannotReadOrCreateClaims(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("sessionseed", f.a, f.b, "claim.create", "claim.read")
	p.scopedConsumerActor("sessionprobe", f.a, f.b, "claim.create", "claim.read")
	claimID := f.create("sessionseed", f.a, "SESSION_CSRF_PROTECTED")
	const readPath = "/api/v1/claims/"
	control := sessionCSRFRequest(t, p, p.actors["sessionseed"].cookie, p.actors["sessionseed"].csrf,
		http.MethodGet, readPath+claimID, nil, "")
	if control.Code != http.StatusOK {
		t.Fatalf("valid protected read: status=%d", control.Code)
	}
	for _, tc := range []struct {
		name  string
		alter func(string)
	}{
		{"missing_cookie", func(name string) { p.actors[name].cookie = nil }},
		{"fabricated_cookie", func(name string) {
			old := p.actors[name].cookie
			p.actors[name].cookie = &http.Cookie{Name: old.Name, Value: "fabricated-session-" + uuid.NewString()}
		}},
		{"idle_expired", func(name string) {
			p.h.AdminExec(`UPDATE iam.session SET last_seen_at=clock_timestamp()-interval '31 minutes' WHERE id_hash=$1`, domain.TokenHash(p.actors[name].cookie.Value))
		}},
		{"absolute_expired_recent_activity", func(name string) {
			p.h.AdminExec(`UPDATE iam.session SET created_at=clock_timestamp()-interval '25 hours', last_seen_at=clock_timestamp(), expires_at=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, domain.TokenHash(p.actors[name].cookie.Value))
		}},
		{"logout", func(name string) {
			status, _, _ := p.request(name, http.MethodPost, "/api/v1/session/logout", nil, nil)
			if status != http.StatusNoContent {
				t.Fatalf("logout: status=%d", status)
			}
		}},
		{"revoke_all", func(name string) {
			if n, err := p.ident.service.RevokeAllForActor(context.Background(), p.actors[name].id); err != nil || n < 1 {
				t.Fatalf("revoke all: count=%d err=%v", n, err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "sessionprobe"
			sessionCSRFNewSession(t, p, name)
			originalCSRF := p.actors[name].csrf
			tc.alter(name)
			baseline := f.effects()
			read := sessionCSRFRequest(t, p, p.actors[name].cookie, originalCSRF, http.MethodGet, readPath+claimID, nil, "")
			sessionCSRFExpectProblem(t, read, http.StatusUnauthorized, "UNAUTHENTICATED")
			if bytes.Equal(read.Body.Bytes(), control.Body.Bytes()) {
				t.Fatal("invalid session disclosed protected representation")
			}
			write := sessionCSRFRequest(t, p, p.actors[name].cookie, originalCSRF, http.MethodPost,
				readPath, f.body(f.a, "SESSION_CSRF_REJECTED"), "session-csrf-"+uuid.NewString())
			sessionCSRFExpectProblem(t, write, http.StatusUnauthorized, "UNAUTHENTICATED")
			if got := f.effects(); got != baseline {
				t.Fatalf("invalid session changed protected effects: before=%+v after=%+v", baseline, got)
			}
		})
	}
	// Renew the session before each suspended request because the first refusal
	// may delete it. Each assertion observes the actor-status gate first.
	for _, method := range []string{http.MethodGet, http.MethodPost, "SWITCH"} {
		t.Run("suspended_"+method, func(t *testing.T) {
			name := "sessionprobe"
			p.h.AdminExec(`UPDATE iam.actor SET status='ACTIVE' WHERE id=$1`, p.actors[name].id)
			sessionCSRFNewSession(t, p, name)
			p.h.AdminExec(`UPDATE iam.actor SET status='SUSPENDED' WHERE id=$1`, p.actors[name].id)
			baseline := f.effects()
			var rec *httptest.ResponseRecorder
			switch method {
			case http.MethodGet:
				rec = sessionCSRFRequest(t, p, p.actors[name].cookie, p.actors[name].csrf, method, readPath+claimID, nil, "")
			case http.MethodPost:
				rec = sessionCSRFRequest(t, p, p.actors[name].cookie, p.actors[name].csrf, method, readPath,
					f.body(f.a, "SUSPENDED_REJECTED"), "suspended-"+uuid.NewString())
			default:
				rec = sessionCSRFRequest(t, p, p.actors[name].cookie, p.actors[name].csrf, http.MethodPost,
					"/api/v1/session/switch-tenant", map[string]any{"tenantId": p.tenant.String()}, "")
			}
			sessionCSRFExpectProblem(t, rec, http.StatusForbidden, "ACTOR_SUSPENDED")
			if got := f.effects(); got != baseline {
				t.Fatalf("suspended actor changed protected effects: before=%+v after=%+v", baseline, got)
			}
		})
	}
	p.h.AdminExec(`UPDATE iam.actor SET status='ACTIVE' WHERE id=$1`, p.actors["sessionprobe"].id)
	sessionCSRFNewSession(t, p, "sessionprobe")
	positive := sessionCSRFRequest(t, p, p.actors["sessionprobe"].cookie, p.actors["sessionprobe"].csrf,
		http.MethodPost, readPath, f.body(f.a, "SESSION_CSRF_POSITIVE"), "session-positive-"+uuid.NewString())
	if positive.Code != http.StatusCreated {
		t.Fatalf("valid authorized command: status=%d", positive.Code)
	}
}

func TestSessionCSRFInvalidTokensCannotCreateOrReplayClaim(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("csrftarget", f.a, f.b, "claim.create")
	p.scopedConsumerActor("csrfother", f.a, f.b, "claim.create")
	a := p.actors["csrftarget"]
	oldCookie := a.cookie
	oldToken := a.csrf
	// The HTTP login route retires the cookie it receives before issuing a new one.
	baseRouter := p.router
	p.router = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/session/login" {
			r.RemoteAddr = "198.51.100.88:1234"
		}
		baseRouter.ServeHTTP(w, r)
	})
	login := sessionCSRFRequest(t, p, oldCookie, "", http.MethodPost, "/api/v1/session/login",
		map[string]any{"username": a.username, "password": hf013nPassword}, "")
	p.router = baseRouter
	if login.Code != http.StatusOK {
		t.Fatalf("replacement login: status=%d", login.Code)
	}
	var loginBody map[string]any
	if err := json.Unmarshal(login.Body.Bytes(), &loginBody); err != nil {
		t.Fatalf("replacement login response: %v", err)
	}
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == oldCookie.Name {
			a.cookie = cookie
		}
	}
	newToken, _ := loginBody["csrfToken"].(string)
	if a.cookie == oldCookie || a.cookie.Value == oldCookie.Value || newToken == "" || newToken == oldToken {
		t.Fatal("replacement login did not rotate cookie and CSRF token")
	}
	a.csrf = newToken
	if err := p.ident.service.SetActiveTenant(context.Background(), a.cookie.Value, p.tenant); err != nil {
		t.Fatalf("select replacement session tenant: %v", err)
	}
	oldSession := sessionCSRFRequest(t, p, oldCookie, oldToken, http.MethodGet, "/api/v1/session", nil, "")
	sessionCSRFExpectProblem(t, oldSession, http.StatusUnauthorized, "UNAUTHENTICATED")
	key := "csrf-claim-" + uuid.NewString()
	input := f.body(f.a, "CSRF_PROTECTED")
	baseline := f.effects()
	for _, tc := range []struct{ name, token string }{
		{"missing", ""}, {"malformed", "wrong-token"},
		{"other_live_session", p.actors["csrfother"].csrf}, {"old_replaced_session", oldToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := sessionCSRFRequest(t, p, a.cookie, tc.token, http.MethodPost, "/api/v1/claims/", input, key)
			sessionCSRFExpectProblem(t, rec, http.StatusForbidden, "CSRF_TOKEN_INVALID")
			if rec.Header().Get("Idempotent-Replayed") == "true" {
				t.Fatal("CSRF refusal was a successful replay")
			}
			if got := f.effects(); got != baseline {
				t.Fatalf("CSRF refusal changed protected effects: before=%+v after=%+v", baseline, got)
			}
		})
	}
	first := sessionCSRFRequest(t, p, a.cookie, a.csrf, http.MethodPost, "/api/v1/claims/", input, key)
	if first.Code != http.StatusCreated {
		t.Fatalf("valid CSRF command: status=%d", first.Code)
	}
	created := f.effects()
	for _, tc := range []struct{ name, token string }{{"replay_missing", ""}, {"replay_wrong", "wrong-token"}} {
		t.Run(tc.name, func(t *testing.T) {
			rec := sessionCSRFRequest(t, p, a.cookie, tc.token, http.MethodPost, "/api/v1/claims/", input, key)
			sessionCSRFExpectProblem(t, rec, http.StatusForbidden, "CSRF_TOKEN_INVALID")
			if bytes.Equal(rec.Body.Bytes(), first.Body.Bytes()) || rec.Header().Get("Idempotent-Replayed") == "true" {
				t.Fatal("CSRF refusal disclosed saved success")
			}
			if got := f.effects(); got != created {
				t.Fatalf("CSRF replay refusal changed protected effects: before=%+v after=%+v", created, got)
			}
		})
	}
	replayed := sessionCSRFRequest(t, p, a.cookie, a.csrf, http.MethodPost, "/api/v1/claims/", input, key)
	if replayed.Code != first.Code || !bytes.Equal(replayed.Body.Bytes(), first.Body.Bytes()) ||
		replayed.Header().Get("Idempotent-Replayed") != "true" || replayed.Header().Get("ETag") != first.Header().Get("ETag") {
		t.Fatalf("valid CSRF replay failed: status=%d", replayed.Code)
	}
	if got := f.effects(); got != created {
		t.Fatalf("valid replay repeated effects: before=%+v after=%+v", created, got)
	}
}
