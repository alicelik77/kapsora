package identityhttp_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/domain"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
)

func TestRequireCSRFMethodGating(t *testing.T) {
	const sessionID = "synthetic-session-one"
	key := []byte("synthetic-signing-key-for-csrf-test")
	correctToken := domain.DeriveCSRFToken(key, sessionID)
	otherSessionToken := domain.DeriveCSRFToken(key, "synthetic-session-two")
	session := identity.Session{ID: sessionID, CSRFToken: correctToken}

	calls := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	})
	var middleware identityhttp.Middleware
	handler := middleware.RequireCSRF(next)

	testRequest := func(method, token string, withSession bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/", nil)
		if token != "" {
			req.Header.Set(identityhttp.CSRFHeader, token)
		}
		if withSession {
			req = req.WithContext(identity.WithSession(req.Context(), session))
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	writeMethods := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	invalidTokens := []struct {
		name  string
		token string
	}{
		{name: "missing"},
		{name: "wrong", token: "wrong-token"},
		{name: "another-session", token: otherSessionToken},
	}
	for _, method := range writeMethods {
		for _, tc := range invalidTokens {
			t.Run(method+"/"+tc.name, func(t *testing.T) {
				before := calls
				rec := testRequest(method, tc.token, true)
				if rec.Code != http.StatusForbidden || decodeBody(t, rec)["code"] != "CSRF_TOKEN_INVALID" {
					t.Fatalf("got status %d body %q, want 403 CSRF_TOKEN_INVALID", rec.Code, rec.Body.String())
				}
				if calls != before {
					t.Fatalf("handler called %d times, want 0", calls-before)
				}
			})
		}

		t.Run(method+"/correct", func(t *testing.T) {
			before := calls
			rec := testRequest(method, correctToken, true)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("got status %d, want 204", rec.Code)
			}
			if calls != before+1 {
				t.Fatalf("handler call count delta is %d, want 1", calls-before)
			}
		})
	}

	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		t.Run(method+"/session-without-token", func(t *testing.T) {
			before := calls
			rec := testRequest(method, "", true)
			if rec.Code != http.StatusNoContent || calls != before+1 {
				t.Fatalf("got status %d and handler call delta %d, want 204 and 1", rec.Code, calls-before)
			}
		})
	}

	t.Run("anonymous-write-continues", func(t *testing.T) {
		before := calls
		rec := testRequest(http.MethodPost, "", false)
		if rec.Code != http.StatusNoContent || calls != before+1 {
			t.Fatalf("got status %d and handler call delta %d, want 204 and 1", rec.Code, calls-before)
		}
	})
}
