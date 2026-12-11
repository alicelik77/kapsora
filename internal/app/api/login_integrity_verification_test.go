package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

func loginIntegrityRaw(t *testing.T, p *hf013nPilot, actor, peer, contentType, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", strings.NewReader(body))
	req.RemoteAddr = peer
	if a := p.actors[actor]; a != nil {
		req.AddCookie(a.cookie)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	p.router.ServeHTTP(rec, req)
	return rec
}

func loginIntegrityBody(t *testing.T, username, password string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func loginIntegrityExistingSession(t *testing.T, p *hf013nPilot, actor string, oldCookie *http.Cookie) {
	t.Helper()
	var n int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM iam.session WHERE id_hash=$1`, domain.TokenHash(oldCookie.Value)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("rejected login removed old session row: count=%d", n)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
	req.AddCookie(oldCookie)
	rec := httptest.NewRecorder()
	p.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rejected login made old session unusable: status=%d", rec.Code)
	}
	if a := p.actors[actor]; a == nil || a.cookie.Value != oldCookie.Value {
		t.Fatal("fixture cookie changed after rejected login")
	}
}

func loginIntegrityProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("status=%d: invalid problem JSON: %v", rec.Code, err)
	}
	if rec.Code != status || body["code"] != code {
		t.Fatalf("problem: status=%d code=%v, want %d/%s", rec.Code, body["code"], status, code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("rejected login set or cleared a session cookie")
	}
}

func loginIntegrityRequest(t *testing.T, p *hf013nPilot, cookie *http.Cookie, peer, host, body string,
	media []string, headers http.Header, tlsRequest bool,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", strings.NewReader(body))
	req.RemoteAddr = peer
	req.Host = host
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if tlsRequest {
		req.TLS = &tls.ConnectionState{}
	}
	for _, value := range media {
		req.Header.Add("Content-Type", value)
	}
	for name, values := range headers {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	rec := httptest.NewRecorder()
	p.router.ServeHTTP(rec, req)
	return rec
}

type loginIntegrityEffects struct {
	sessions, successfulLogins, failures int
}

func loginIntegrityActorEffects(t *testing.T, p *hf013nPilot, actor string) loginIntegrityEffects {
	t.Helper()
	id := p.actors[actor].id
	var effects loginIntegrityEffects
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM iam.session WHERE actor_id=$1`, id).Scan(&effects.sessions); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE outcome='SUCCESS'), count(*) FILTER (WHERE outcome='FAILURE')
		FROM audit.event WHERE actor_id=$1 AND action_code='session.login'`, id).Scan(&effects.successfulLogins, &effects.failures); err != nil {
		t.Fatal(err)
	}
	return effects
}

func TestLoginIntegrityFailedCredentialsPreserveCurrentSession(t *testing.T) {
	p := newHF013nPilot(t)
	for i, tc := range []struct {
		name, actor, username, password string
	}{
		{"wrong_password", "maker", p.actors["maker"].username, "wrong credential"},
		{"unknown_user", "reader", "missing-" + uuid.NewString() + "@example.test", "wrong credential"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := p.actors[tc.actor].cookie
			rec := loginIntegrityRaw(t, p, tc.actor, fmt.Sprintf("198.51.100.%d:41000", i+70),
				"application/json", loginIntegrityBody(t, tc.username, tc.password), nil)
			loginIntegrityProblem(t, rec, http.StatusUnauthorized, "INVALID_CREDENTIALS")
			loginIntegrityExistingSession(t, p, tc.actor, old)
		})
	}
	lockedTarget := p.actors["checker"]
	p.h.AdminExec(`UPDATE iam.credential SET failed_attempts=10,locked_until=clock_timestamp()+interval '15 minutes' WHERE actor_id=$1`, lockedTarget.id)
	old := p.actors["ungranted"].cookie
	locked := loginIntegrityRaw(t, p, "ungranted", "198.51.100.72:41000", "application/json",
		loginIntegrityBody(t, lockedTarget.username, hf013nPassword), nil)
	loginIntegrityProblem(t, locked, http.StatusForbidden, "ACCOUNT_LOCKED")
	loginIntegrityExistingSession(t, p, "ungranted", old)
	p.h.AdminExec(`UPDATE iam.credential SET failed_attempts=0,locked_until=NULL WHERE actor_id=$1`, lockedTarget.id)
	p.h.AdminExec(`UPDATE iam.actor SET status='SUSPENDED' WHERE id=$1`, lockedTarget.id)
	old = p.actors["otherReader"].cookie
	suspended := loginIntegrityRaw(t, p, "otherReader", "198.51.100.73:41000", "application/json",
		loginIntegrityBody(t, lockedTarget.username, hf013nPassword), nil)
	loginIntegrityProblem(t, suspended, http.StatusForbidden, "ACTOR_SUSPENDED")
	loginIntegrityExistingSession(t, p, "otherReader", old)
}

func TestLoginIntegrityInvalidRepresentationPreservesCurrentSession(t *testing.T) {
	p := newHF013nPilot(t)
	actor := "checker"
	old := p.actors[actor].cookie
	valid := loginIntegrityBody(t, p.actors[actor].username, hf013nPassword)
	for i, tc := range []struct {
		name, body, code string
		media            []string
		status           int
	}{
		{"text_plain", valid, "UNSUPPORTED_MEDIA_TYPE", []string{"text/plain"}, http.StatusUnsupportedMediaType},
		{"form", valid, "UNSUPPORTED_MEDIA_TYPE", []string{"application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"missing_media", valid, "UNSUPPORTED_MEDIA_TYPE", nil, http.StatusUnsupportedMediaType},
		{"wrong_media", valid, "UNSUPPORTED_MEDIA_TYPE", []string{"application/problem+json"}, http.StatusUnsupportedMediaType},
		{"multiple_media", valid, "UNSUPPORTED_MEDIA_TYPE", []string{"application/json", "application/json"}, http.StatusUnsupportedMediaType},
		{"trailing_json", valid + `{}`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"trailing_garbage", valid + `garbage`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"oversized_suffix", valid + strings.Repeat(" ", 4096) + `x`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"malformed", `{`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"empty", ``, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"null", `null`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"empty_object", `{}`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"missing_password", `{"username":"alice"}`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"missing_username", `{"password":"secret"}`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"null_username", `{"username":null,"password":"secret"}`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
		{"null_password", `{"username":"alice","password":null}`, "INVALID_REQUEST_BODY", []string{"application/json"}, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := loginIntegrityActorEffects(t, p, actor)
			rec := loginIntegrityRequest(t, p, old, fmt.Sprintf("198.51.100.%d:41000", i+80),
				"kapsora.example.test", tc.body, tc.media, nil, false)
			loginIntegrityProblem(t, rec, tc.status, tc.code)
			loginIntegrityExistingSession(t, p, actor, old)
			if after := loginIntegrityActorEffects(t, p, actor); after != before {
				t.Fatalf("shape refusal reached login effects: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestLoginIntegrityOriginBoundaryAtActualRouter(t *testing.T) {
	p := newHF013nPilot(t)
	actor := "maker"
	old := p.actors[actor].cookie
	body := loginIntegrityBody(t, p.actors[actor].username, hf013nPassword)
	const host = "127.0.0.1:5181" // Vite preserves the browser-facing Host when proxying /api.
	for i, tc := range []struct {
		name string
		head http.Header
	}{
		{"foreign", http.Header{"Origin": {"http://evil.example.test"}}},
		{"wrong_port", http.Header{"Origin": {"http://127.0.0.1:5182"}}},
		{"null", http.Header{"Origin": {"null"}}},
		{"duplicate", http.Header{"Origin": {"http://127.0.0.1:5181", "http://127.0.0.1:5181"}}},
		{"path", http.Header{"Origin": {"http://127.0.0.1:5181/elsewhere"}}},
		{"query", http.Header{"Origin": {"http://127.0.0.1:5181?x=1"}}},
		{"credentials", http.Header{"Origin": {"http://user@127.0.0.1:5181"}}},
		{"same_site", http.Header{"Origin": {"http://127.0.0.1:5181"}, "Sec-Fetch-Site": {"same-site"}}},
		{"cross_site", http.Header{"Origin": {"http://127.0.0.1:5181"}, "Sec-Fetch-Site": {"cross-site"}}},
		{"cross_site_without_origin", http.Header{"Sec-Fetch-Site": {"cross-site"}}},
		{"spoofed_forwarded_host", http.Header{"Origin": {"http://evil.example.test"}, "X-Forwarded-Host": {"evil.example.test"}, "X-Forwarded-Proto": {"http"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := loginIntegrityActorEffects(t, p, actor)
			rec := loginIntegrityRequest(t, p, old, fmt.Sprintf("198.51.100.%d:41000", i+110),
				host, body, []string{"application/json"}, tc.head, false)
			loginIntegrityProblem(t, rec, http.StatusForbidden, "LOGIN_ORIGIN_REJECTED")
			loginIntegrityExistingSession(t, p, actor, old)
			if after := loginIntegrityActorEffects(t, p, actor); after != before {
				t.Fatalf("origin refusal reached login effects: before=%+v after=%+v", before, after)
			}
		})
	}
	good := loginIntegrityRequest(t, p, old, "198.51.100.130:41000", host, body+" \n\t",
		[]string{"application/json; charset=utf-8"}, http.Header{"Origin": {"http://127.0.0.1:5181"}, "Sec-Fetch-Site": {"same-origin"}}, false)
	if good.Code != http.StatusOK {
		t.Fatalf("same-origin development login: status=%d", good.Code)
	}
	var newCookie *http.Cookie
	for _, cookie := range good.Result().Cookies() {
		if cookie.Name == old.Name && cookie.Value != "" {
			newCookie = cookie
		}
	}
	if newCookie == nil || newCookie.Value == old.Value {
		t.Fatal("same-origin login did not replace cookie")
	}
	noBrowserMetadata := loginIntegrityRequest(t, p, nil, "198.51.100.131:41000", host,
		loginIntegrityBody(t, p.actors["reader"].username, hf013nPassword), []string{"application/json"}, nil, false)
	if noBrowserMetadata.Code != http.StatusOK {
		t.Fatalf("direct JSON client without Origin/fetch metadata: status=%d", noBrowserMetadata.Code)
	}
}

func TestLoginIntegritySecureProxyOriginUsesBrowserFacingScheme(t *testing.T) {
	p := newHF013nPilot(t)
	p.cfg.Session.CookieSecure = true
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, healthFinancePolicy: p.policy, limiter: ratelimit.NewPostgres(p.h.App)})
	body := loginIntegrityBody(t, p.actors["maker"].username, hf013nPassword)
	const host = "kapsora.example.test"
	bad := loginIntegrityRequest(t, p, nil, "198.51.100.140:41000", host, body,
		[]string{"application/json"}, http.Header{"Origin": {"http://kapsora.example.test"},
			"X-Forwarded-Proto": {"http"}, "Sec-Fetch-Site": {"same-origin"}}, false)
	loginIntegrityProblem(t, bad, http.StatusForbidden, "LOGIN_ORIGIN_REJECTED")
	good := loginIntegrityRequest(t, p, nil, "198.51.100.141:41000", host, body,
		[]string{"application/json"}, http.Header{"Origin": {"https://kapsora.example.test"},
			"X-Forwarded-Proto": {"http"}, "Sec-Fetch-Site": {"same-origin"}}, false)
	if good.Code != http.StatusOK {
		t.Fatalf("HTTPS origin behind TLS terminator: status=%d", good.Code)
	}
	secureCookie := false
	for _, cookie := range good.Result().Cookies() {
		secureCookie = secureCookie || cookie.Name == "__Host-kapsora_session" && cookie.Secure && cookie.Value != ""
	}
	if !secureCookie {
		t.Fatal("HTTPS login did not issue hardened session cookie")
	}
}

func TestLoginIntegritySuccessfulReplacementKeepsOtherDevices(t *testing.T) {
	for _, differentAccount := range []bool{false, true} {
		name := "same_account"
		if differentAccount {
			name = "different_account"
		}
		t.Run(name, func(t *testing.T) {
			p := newHF013nPilot(t)
			old := p.actors["maker"].cookie
			oldCSRF := p.actors["maker"].csrf
			p.stepUp("maker")
			var otherDevice *http.Cookie
			username := p.actors["maker"].username
			wantActor := p.actors["maker"].id
			if differentAccount {
				username = p.actors["reader"].username
				wantActor = p.actors["reader"].id
				otherDevice = p.actors["reader"].cookie
			} else {
				view, err := p.ident.service.Login(context.Background(), identityapp.LoginInput{
					Username: username, Password: hf013nPassword,
				})
				if err != nil {
					t.Fatalf("create other device: %v", err)
				}
				otherDevice = &http.Cookie{Name: old.Name, Value: view.Session.ID}
			}
			rec := loginIntegrityRequest(t, p, old, "198.51.100.150:41000", "kapsora.example.test",
				loginIntegrityBody(t, username, hf013nPassword), []string{"application/json"}, nil, false)
			if rec.Code != http.StatusOK {
				t.Fatalf("successful replacement: status=%d", rec.Code)
			}
			var newCookie *http.Cookie
			for _, cookie := range rec.Result().Cookies() {
				if cookie.Name == old.Name && cookie.Value != "" {
					newCookie = cookie
				}
			}
			if newCookie == nil || newCookie.Value == old.Value || newCookie.Value == otherDevice.Value {
				t.Fatal("replacement did not issue distinct session cookie")
			}
			var result map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatalf("replacement response JSON: %v", err)
			}
			newCSRF, _ := result["csrfToken"].(string)
			if newCSRF == "" || newCSRF == oldCSRF || result["activeTenantId"] != nil || result["stepUpExpiresAt"] != nil {
				t.Fatal("replacement inherited old CSRF, tenant, or step-up state")
			}
			var actorID uuid.UUID
			var noTenant, noStepUp bool
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT actor_id,active_tenant_id IS NULL,step_up_until IS NULL
				FROM iam.session WHERE id_hash=$1`, domain.TokenHash(newCookie.Value)).Scan(&actorID, &noTenant, &noStepUp); err != nil {
				t.Fatal(err)
			}
			if actorID != wantActor || !noTenant || !noStepUp {
				t.Fatalf("replacement session persisted wrong actor/state: actor-match=%t no-tenant=%t no-step-up=%t",
					actorID == wantActor, noTenant, noStepUp)
			}
			checkSession := func(cookie *http.Cookie, want int) {
				t.Helper()
				req := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
				req.AddCookie(cookie)
				probe := httptest.NewRecorder()
				p.router.ServeHTTP(probe, req)
				if probe.Code != want {
					t.Fatalf("session after replacement: status=%d want=%d", probe.Code, want)
				}
			}
			checkSession(old, http.StatusUnauthorized)
			checkSession(otherDevice, http.StatusOK)
			checkSession(newCookie, http.StatusOK)
		})
	}
}

func TestLoginIntegrityReplacementStorageFailureKeepsOldSession(t *testing.T) {
	p := newHF013nPilot(t)
	old := p.actors["maker"].cookie
	for i, tc := range []struct{ name, event string }{
		{"insert", "INSERT"}, {"delete", "DELETE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			function := "iam.login_integrity_fail_" + tc.name
			trigger := "login_integrity_fail_" + tc.name
			p.h.AdminExec(fmt.Sprintf(`CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN RAISE EXCEPTION 'synthetic login replacement failure'; END $$`, function))
			p.h.AdminExec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE %s ON iam.session
				FOR EACH ROW EXECUTE FUNCTION %s()`, trigger, tc.event, function))
			before := loginIntegrityActorEffects(t, p, "maker")
			rec := loginIntegrityRequest(t, p, old, fmt.Sprintf("198.51.100.%d:41000", i+160),
				"kapsora.example.test", loginIntegrityBody(t, p.actors["maker"].username, hf013nPassword),
				[]string{"application/json"}, nil, false)
			p.h.AdminExec(fmt.Sprintf(`DROP TRIGGER %s ON iam.session`, trigger))
			p.h.AdminExec(fmt.Sprintf(`DROP FUNCTION %s()`, function))
			loginIntegrityProblem(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
			loginIntegrityExistingSession(t, p, "maker", old)
			if after := loginIntegrityActorEffects(t, p, "maker"); after != before {
				t.Fatalf("failed replacement changed session/success audit: before=%+v after=%+v", before, after)
			}
		})
	}
}
