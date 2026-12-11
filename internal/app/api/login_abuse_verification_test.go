package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/identity/domain"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// The shipped reverse proxy connects to the API from localhost. These requests
// exercise newRouter's actual login limiter without doing password work: malformed
// JSON is rejected by the login handler only if the limiter admits the request.
func TestLoginAbuseUntrustedProxySharesPeerBucket(t *testing.T) {
	p := newHF013nPilot(t)
	request := func(peer, claimedClient string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", strings.NewReader("{"))
		req.RemoteAddr = peer
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Real-IP", claimedClient)
		req.Header.Set("X-Forwarded-For", claimedClient)
		req.Header.Set("Forwarded", "for="+claimedClient)
		rec := httptest.NewRecorder()
		p.router.ServeHTTP(rec, req)
		return rec
	}

	for i := 0; i < loginRateLimit.Burst; i++ {
		claimedClient := fmt.Sprintf("198.51.100.%d", i+1)
		rec := request("127.0.0.1:41000", claimedClient)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("admitted proxy login %d: status=%d, want 400", i+1, rec.Code)
		}
	}
	blocked := request("127.0.0.1:42000", "198.51.100.99")
	if blocked.Code != http.StatusTooManyRequests || blocked.Header().Get("Retry-After") == "" {
		t.Fatalf("different claimed client behind same peer: status=%d retry-after-present=%t, want 429 with Retry-After",
			blocked.Code, blocked.Header().Get("Retry-After") != "")
	}
	otherPeer := request("127.0.0.2:43000", "198.51.100.99")
	if otherPeer.Code != http.StatusBadRequest {
		t.Fatalf("different real peer shared proxy bucket: status=%d, want 400", otherPeer.Code)
	}
}

func loginAbuseRequest(t *testing.T, p *hf013nPilot, peer, claimedClient, username, password string, extra ...map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", strings.NewReader(string(body)))
	req.RemoteAddr = peer
	req.Header.Set("Content-Type", "application/json")
	if claimedClient != "" {
		req.Header.Set("X-Real-IP", claimedClient)
	}
	for _, headers := range extra {
		for name, value := range headers {
			req.Header.Set(name, value)
		}
	}
	rec := httptest.NewRecorder()
	p.router.ServeHTTP(rec, req)
	return rec
}

func loginAbuseProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("status=%d: invalid problem JSON: %v", rec.Code, err)
	}
	if rec.Code != status || body["code"] != code {
		t.Fatalf("problem: status=%d code=%v, want %d/%s", rec.Code, body["code"], status, code)
	}
	return body
}

// This exercises the production router, PostgreSQL limiter, password verifier,
// credential counter, and session store together. Each request uses a different
// peer to avoid a per-address rate bucket masking the account lockout.
func TestLoginAbuseActualRouterLockoutAndReset(t *testing.T) {
	p := newHF013nPilot(t)
	a := p.actors["maker"]
	wrong := "a deliberately incorrect credential"
	known := loginAbuseRequest(t, p, "198.51.100.10:41000", "", strings.ToUpper(a.username), wrong)
	unknown := loginAbuseRequest(t, p, "198.51.100.11:41000", "", "unknown-"+a.username, wrong)
	knownBody := loginAbuseProblem(t, known, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	unknownBody := loginAbuseProblem(t, unknown, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	if len(known.Result().Cookies()) != 0 || len(unknown.Result().Cookies()) != 0 {
		t.Fatal("unknown or wrong credential issued a cookie")
	}
	for _, field := range []string{"type", "title", "detail", "status"} {
		if knownBody[field] != unknownBody[field] {
			t.Fatalf("unknown and wrong credential differ at %s", field)
		}
	}
	belowThreshold := loginAbuseRequest(t, p, "198.51.100.12:41000", "", a.username, hf013nPassword)
	if belowThreshold.Code != http.StatusOK {
		t.Fatalf("valid login below lock threshold: status=%d", belowThreshold.Code)
	}
	var attempts int
	var lockedUntil *time.Time
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT failed_attempts, locked_until FROM iam.credential WHERE actor_id=$1`, a.id).Scan(&attempts, &lockedUntil); err != nil {
		t.Fatal(err)
	}
	if attempts != 0 || lockedUntil != nil {
		t.Fatalf("valid login below threshold did not reset counter: attempts=%d locked=%t", attempts, lockedUntil != nil)
	}
	threshold := domain.DefaultLockout().MaxFailedAttempts
	for i := 1; i <= threshold; i++ {
		peer := fmt.Sprintf("198.51.100.%d:41000", i+10)
		if i == 2 {
			peer = "198.51.100.32:41000" // the below-threshold login used .12
		}
		rec := loginAbuseRequest(t, p, peer, "", a.username, wrong)
		loginAbuseProblem(t, rec, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT failed_attempts, locked_until FROM iam.credential WHERE actor_id=$1`, a.id).Scan(&attempts, &lockedUntil); err != nil {
		t.Fatal(err)
	}
	if attempts != threshold || lockedUntil == nil || !lockedUntil.After(time.Now()) {
		t.Fatalf("threshold state: attempts=%d active-lock=%t", attempts, lockedUntil != nil && lockedUntil.After(time.Now()))
	}
	var sessionsBefore int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM iam.session WHERE actor_id=$1`, a.id).Scan(&sessionsBefore); err != nil {
		t.Fatal(err)
	}
	locked := loginAbuseRequest(t, p, "198.51.100.30:41000", "", a.username, hf013nPassword)
	loginAbuseProblem(t, locked, http.StatusForbidden, "ACCOUNT_LOCKED")
	if len(locked.Result().Cookies()) != 0 {
		t.Fatal("locked login issued a session cookie")
	}
	var sessionsAfter int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM iam.session WHERE actor_id=$1`, a.id).Scan(&sessionsAfter); err != nil {
		t.Fatal(err)
	}
	if sessionsAfter != sessionsBefore {
		t.Fatalf("locked login created a session: before=%d after=%d", sessionsBefore, sessionsAfter)
	}
	otherAccount := loginAbuseRequest(t, p, "198.51.100.33:41000", "", p.actors["reader"].username, hf013nPassword)
	if otherAccount.Code != http.StatusOK {
		t.Fatalf("unlocked other account login: status=%d", otherAccount.Code)
	}
	p.h.AdminExec(`UPDATE iam.credential SET locked_until=clock_timestamp()-interval '1 second' WHERE actor_id=$1`, a.id)
	recovered := loginAbuseRequest(t, p, "198.51.100.31:41000", "", strings.ToUpper(a.username), hf013nPassword)
	if recovered.Code != http.StatusOK {
		t.Fatalf("valid login after lock expiry: status=%d", recovered.Code)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT failed_attempts, locked_until FROM iam.credential WHERE actor_id=$1`, a.id).Scan(&attempts, &lockedUntil); err != nil {
		t.Fatal(err)
	}
	if attempts != 0 || lockedUntil != nil {
		t.Fatalf("successful login did not reset lockout: attempts=%d locked=%t", attempts, lockedUntil != nil)
	}
}

func TestLoginAbuseActualRouterRateRefusalHasNoCredentialEffects(t *testing.T) {
	p := newHF013nPilot(t)
	a := p.actors["maker"]
	const peer = "198.51.100.70:41000"
	for i := 0; i < loginRateLimit.Burst; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", strings.NewReader("{"))
		req.RemoteAddr = peer
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		p.router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("limiter burst request %d: status=%d", i+1, rec.Code)
		}
	}
	var beforeAttempts, beforeSessions, beforeAudit int
	readEffects := func(attempts, sessions, audits *int) {
		t.Helper()
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT failed_attempts FROM iam.credential WHERE actor_id=$1`, a.id).Scan(attempts); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM iam.session WHERE actor_id=$1`, a.id).Scan(sessions); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event WHERE actor_id=$1 AND action_code='session.login'`, a.id).Scan(audits); err != nil {
			t.Fatal(err)
		}
	}
	readEffects(&beforeAttempts, &beforeSessions, &beforeAudit)
	for _, tc := range []struct {
		name, password string
	}{
		{"wrong", "wrong credential"},
		{"correct_with_existing_cookie", hf013nPassword},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"username": a.username, "password": tc.password})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/session/login?variant="+tc.name, strings.NewReader(string(body)))
			req.RemoteAddr = "198.51.100.70:42000" // port changes do not change the bucket
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Real-IP", "203.0.113.71")
			req.Header.Set("X-Forwarded-For", "203.0.113.72")
			req.Header.Set("Forwarded", "for=203.0.113.73")
			if tc.name == "correct_with_existing_cookie" {
				req.AddCookie(a.cookie)
			}
			rec := httptest.NewRecorder()
			p.router.ServeHTTP(rec, req)
			loginAbuseProblem(t, rec, http.StatusTooManyRequests, "RATE_LIMITED")
			retry, err := strconv.Atoi(rec.Header().Get("Retry-After"))
			if err != nil || retry <= 0 || rec.Header().Get("Content-Type") != "application/problem+json" {
				t.Fatalf("rate refusal contract: retry-positive=%t content-type=%q", err == nil && retry > 0, rec.Header().Get("Content-Type"))
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Fatal("rate refusal set or cleared a cookie")
			}
		})
	}
	var afterAttempts, afterSessions, afterAudit int
	readEffects(&afterAttempts, &afterSessions, &afterAudit)
	if afterAttempts != beforeAttempts || afterSessions != beforeSessions || afterAudit != beforeAudit {
		t.Fatalf("rate refusal reached credentials/session/audit: before=%d/%d/%d after=%d/%d/%d",
			beforeAttempts, beforeSessions, beforeAudit, afterAttempts, afterSessions, afterAudit)
	}
	validSession := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
	validSession.RemoteAddr = "198.51.100.71:41000"
	validSession.AddCookie(a.cookie)
	validResponse := httptest.NewRecorder()
	p.router.ServeHTTP(validResponse, validSession)
	if validResponse.Code != http.StatusOK {
		t.Fatalf("rate refusal invalidated existing session: status=%d", validResponse.Code)
	}
	p.h.AdminExec(`UPDATE system.rate_limit_bucket SET updated_at=clock_timestamp()-interval '1 minute', tokens=0 WHERE bucket_key=$1`, "rl:session.login:anon:198.51.100.70")
	refilled := loginAbuseRequest(t, p, peer, "", a.username, "wrong credential")
	loginAbuseProblem(t, refilled, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	readEffects(&afterAttempts, &afterSessions, &afterAudit)
	if afterAttempts != beforeAttempts+1 || afterSessions != beforeSessions || afterAudit != beforeAudit+1 {
		t.Fatalf("refilled request did not reach one credential check: before=%d/%d/%d after=%d/%d/%d",
			beforeAttempts, beforeSessions, beforeAudit, afterAttempts, afterSessions, afterAudit)
	}
}

func TestLoginAbuseTrustedProxySeparatesClientsAndRecordsSource(t *testing.T) {
	p := newHF013nPilot(t)
	p.cfg.TrustedProxyCIDRs = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, healthFinancePolicy: p.policy, limiter: ratelimit.NewPostgres(p.h.App)})
	for i := 0; i < loginRateLimit.Burst; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", strings.NewReader("{"))
		req.RemoteAddr = "127.0.0.1:41000"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Real-IP", "198.51.100.81")
		rec := httptest.NewRecorder()
		p.router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("trusted client A request %d: status=%d", i+1, rec.Code)
		}
	}
	limited := loginAbuseRequest(t, p, "127.0.0.1:42000", "198.51.100.81", p.actors["maker"].username, "wrong credential")
	loginAbuseProblem(t, limited, http.StatusTooManyRequests, "RATE_LIMITED")
	other := loginAbuseRequest(t, p, "127.0.0.1:43000", "198.51.100.82", p.actors["maker"].username, hf013nPassword,
		map[string]string{"X-Forwarded-For": "203.0.113.91", "Forwarded": "for=203.0.113.92"})
	if other.Code != http.StatusOK {
		t.Fatalf("trusted client B shared A bucket: status=%d", other.Code)
	}
	var cookie *http.Cookie
	for _, candidate := range other.Result().Cookies() {
		if candidate.Name == "kapsora_session" && candidate.Value != "" {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("successful trusted-client login lacked session cookie")
	}
	var sessionIP, auditIP string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT host(source_ip) FROM iam.session WHERE id_hash=$1`, domain.TokenHash(cookie.Value)).Scan(&sessionIP); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT host(source_ip) FROM audit.event WHERE actor_id=$1 AND action_code='session.login' AND outcome='SUCCESS' ORDER BY occurred_at DESC LIMIT 1`, p.actors["maker"].id).Scan(&auditIP); err != nil {
		t.Fatal(err)
	}
	if sessionIP != "198.51.100.82" || auditIP != sessionIP {
		t.Fatalf("trusted source provenance: session=%s audit=%s", sessionIP, auditIP)
	}
	untrusted := loginAbuseRequest(t, p, "127.0.0.2:43000", "198.51.100.93", p.actors["reader"].username, hf013nPassword,
		map[string]string{"X-Forwarded-For": "203.0.113.93", "Forwarded": "for=203.0.113.94"})
	if untrusted.Code != http.StatusOK {
		t.Fatalf("untrusted peer valid login: status=%d", untrusted.Code)
	}
	var untrustedCookie *http.Cookie
	for _, candidate := range untrusted.Result().Cookies() {
		if candidate.Name == "kapsora_session" && candidate.Value != "" {
			untrustedCookie = candidate
		}
	}
	if untrustedCookie == nil {
		t.Fatal("untrusted peer login lacked session cookie")
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT host(source_ip) FROM iam.session WHERE id_hash=$1`, domain.TokenHash(untrustedCookie.Value)).Scan(&sessionIP); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT host(source_ip) FROM audit.event WHERE actor_id=$1 AND action_code='session.login' AND outcome='SUCCESS' ORDER BY occurred_at DESC LIMIT 1`, p.actors["reader"].id).Scan(&auditIP); err != nil {
		t.Fatal(err)
	}
	if sessionIP != "127.0.0.2" || auditIP != sessionIP {
		t.Fatalf("untrusted source provenance: session=%s audit=%s", sessionIP, auditIP)
	}
}
