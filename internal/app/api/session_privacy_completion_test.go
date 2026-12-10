package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/celikbros/kapsora/internal/identity/domain"
)

// Exercises the public router against a disposable PostgreSQL database. The two
// sessions belong only to this fixture; no shared acceptance account is changed.
func TestSessionPasswordAndTenantLifecycleCompletion(t *testing.T) {
	p := newHF013nPilot(t)
	baseRouter := p.router
	loginAttempt := 0
	p.router = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/session/login" {
			loginAttempt++
			r.RemoteAddr = "198.51.100." + string(rune('0'+loginAttempt)) + ":1234"
		}
		baseRouter.ServeHTTP(w, r)
	})
	a := p.actors["reader"]
	firstCookie := a.cookie
	firstCSRF := a.csrf

	// A second browser signs in without sending the first browser's cookie.
	code, body, headers := p.request("", http.MethodPost, "/api/v1/session/login",
		map[string]any{"username": a.username, "password": hf013nPassword}, nil)
	if code != http.StatusOK {
		t.Fatalf("second login: status=%d code=%v", code, body["code"])
	}
	var secondCookie *http.Cookie
	for _, c := range (&http.Response{Header: headers}).Cookies() {
		if c.Name == firstCookie.Name {
			secondCookie = c
		}
	}
	if secondCookie == nil || secondCookie.Value == firstCookie.Value {
		t.Fatal("second login did not create an independent session")
	}
	secondCSRF, _ := body["csrfToken"].(string)
	if secondCSRF == "" || secondCSRF == firstCSRF {
		t.Fatal("second session did not get an independent CSRF token")
	}
	second := "readerSecond"
	p.actors[second] = &hf013nActor{id: a.id, member: a.member, username: a.username, cookie: secondCookie, csrf: secondCSRF}
	if code, body, _ := p.request(second, http.MethodPost, "/api/v1/session/switch-tenant",
		map[string]any{"tenantId": p.tenant.String()}, nil); code != http.StatusOK {
		t.Fatalf("second session select tenant: status=%d code=%v", code, body["code"])
	}
	if code, body, _ := p.request(second, http.MethodGet, "/api/v1/session", nil, nil); code != http.StatusOK || body["activeTenantId"] != p.tenant.String() {
		t.Fatalf("second session active tenant: status=%d active=%v", code, body["activeTenantId"])
	}

	const next = "Distinct secure password 2026!"
	if code, body, _ := p.request("reader", http.MethodPost, "/api/v1/session/password",
		map[string]any{"currentPassword": "wrong password", "newPassword": next}, nil); code != http.StatusUnauthorized || body["code"] != "INVALID_CREDENTIALS" {
		t.Fatalf("incorrect current password: status=%d code=%v", code, body["code"])
	}
	if code, body, _ := p.request("reader", http.MethodPost, "/api/v1/session/password",
		map[string]any{"currentPassword": hf013nPassword, "newPassword": next}, nil); code != http.StatusNoContent {
		t.Fatalf("password change: status=%d code=%v", code, body["code"])
	}
	if code, _, _ := p.request("reader", http.MethodGet, "/api/v1/session", nil, nil); code != http.StatusOK {
		t.Fatalf("caller session lost after password change: %d", code)
	}
	if code, body, _ := p.request(second, http.MethodGet, "/api/v1/session", nil, nil); code != http.StatusUnauthorized || body["code"] != "UNAUTHENTICATED" {
		t.Fatalf("other session survived password change: status=%d code=%v", code, body["code"])
	}
	if code, body, _ := p.request("", http.MethodPost, "/api/v1/session/login",
		map[string]any{"username": a.username, "password": hf013nPassword}, nil); code != http.StatusUnauthorized || body["code"] != "INVALID_CREDENTIALS" {
		t.Fatalf("old password accepted: status=%d code=%v", code, body["code"])
	}
	if code, _, _ := p.request("", http.MethodPost, "/api/v1/session/login",
		map[string]any{"username": a.username, "password": next}, nil); code != http.StatusOK {
		t.Fatalf("new password rejected: %d", code)
	}

	// Switching uses actual membership, not a caller supplied tenant header.
	if code, body, _ := p.request("reader", http.MethodPost, "/api/v1/session/switch-tenant",
		map[string]any{"tenantId": p.other.String()}, nil); code != http.StatusForbidden || body["code"] != "TENANT_ACCESS_DENIED" {
		t.Fatalf("unjoined tenant switch: status=%d code=%v", code, body["code"])
	}
	otherMember := p.h.CreateMembership(p.other, a.id)
	p.grant(p.other, otherMember, "SESSION_OTHER_READER", []string{"health_finance_policy.read"})
	if code, body, _ := p.request("reader", http.MethodPost, "/api/v1/session/switch-tenant",
		map[string]any{"tenantId": p.other.String()}, nil); code != http.StatusOK {
		t.Fatalf("joined tenant switch: status=%d code=%v", code, body["code"])
	}
	if code, body, _ := p.request("reader", http.MethodGet, "/api/v1/session", nil, nil); code != http.StatusOK || body["activeTenantId"] != p.other.String() {
		t.Fatalf("switched session tenant: status=%d active=%v", code, body["activeTenantId"])
	}
	if code, body, _ := p.request("reader", http.MethodGet, hf013nBase, nil, nil); code != http.StatusForbidden || body["code"] != "TENANT_MISMATCH" {
		t.Fatalf("old tenant header after switch: status=%d code=%v", code, body["code"])
	}
	if code, _, _ := p.request("reader", http.MethodGet, "/api/v1/session", nil, nil); code != http.StatusOK {
		t.Fatalf("session lost after tenant switch: %d", code)
	}
	if code, body, _ := p.request("reader", http.MethodPost, "/api/v1/session/logout", nil, nil); code != http.StatusNoContent {
		t.Fatalf("logout: status=%d code=%v", code, body["code"])
	}
	if code, body, _ := p.request("reader", http.MethodGet, "/api/v1/session", nil, nil); code != http.StatusUnauthorized || body["code"] != "UNAUTHENTICATED" {
		t.Fatalf("logged out session active: status=%d code=%v", code, body["code"])
	}
	var remaining int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM iam.session WHERE id_hash=$1`, domain.TokenHash(firstCookie.Value)).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatal("logout left session row")
	}
}
