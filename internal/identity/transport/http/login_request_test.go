package identityhttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginRequestRepresentation(t *testing.T) {
	const valid = `{"username":"alice","password":"secret"}`
	cases := []struct {
		name, body   string
		contentTypes []string
		want         int
	}{
		{"json", valid + " \n", []string{"application/json; charset=UTF-8"}, 0},
		{"missing media", valid, nil, http.StatusUnsupportedMediaType},
		{"text media", valid, []string{"text/plain"}, http.StatusUnsupportedMediaType},
		{"duplicate media", valid, []string{"application/json", "application/json"}, http.StatusUnsupportedMediaType},
		{"null", `null`, []string{"application/json"}, http.StatusBadRequest},
		{"array", `[]`, []string{"application/json"}, http.StatusBadRequest},
		{"empty object", `{}`, []string{"application/json"}, http.StatusBadRequest},
		{"missing password", `{"username":"alice"}`, []string{"application/json"}, http.StatusBadRequest},
		{"missing username", `{"password":"secret"}`, []string{"application/json"}, http.StatusBadRequest},
		{"null username", `{"username":null,"password":"secret"}`, []string{"application/json"}, http.StatusBadRequest},
		{"null password", `{"username":"alice","password":null}`, []string{"application/json"}, http.StatusBadRequest},
		{"unknown field", `{"username":"alice","password":"secret","admin":true}`, []string{"application/json"}, http.StatusBadRequest},
		{"second value", valid + ` {}`, []string{"application/json"}, http.StatusBadRequest},
		{"suffix", valid + ` garbage`, []string{"application/json"}, http.StatusBadRequest},
		{"oversized whitespace", valid + strings.Repeat(" ", maxAuthBodyBytes), []string{"application/json"}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://localhost:5181/api/v1/session/login", strings.NewReader(tc.body))
			for _, ct := range tc.contentTypes {
				r.Header.Add("Content-Type", ct)
			}
			w := httptest.NewRecorder()
			in, ok := (&Handler{}).decodeLoginRequest(w, r)
			if tc.want == 0 {
				if !ok || in.Username != "alice" || in.Password != "secret" {
					t.Fatalf("valid login rejected: %d %s", w.Code, w.Body.String())
				}
			} else if ok || w.Code != tc.want {
				t.Fatalf("got ok=%v status=%d, want %d", ok, w.Code, tc.want)
			}
		})
	}
}

func TestLoginOriginMatchesBrowserFacingHost(t *testing.T) {
	cases := []struct {
		name, host, origin, fetch string
		secure                    bool
		want                      bool
	}{
		{"dev port", "localhost:5181", "http://localhost:5181", "same-origin", false, true},
		{"dev wrong port", "localhost:5181", "http://localhost:5182", "same-site", false, false},
		{"TLS proxy", "kapsora.example.com", "https://kapsora.example.com", "same-origin", true, true},
		{"TLS wrong scheme", "kapsora.example.com", "http://kapsora.example.com", "", true, false},
		{"null", "localhost:5181", "null", "", false, false},
		{"path", "localhost:5181", "http://localhost:5181/x", "", false, false},
		{"sibling", "api.example.com", "https://other.example.com", "same-site", true, false},
		{"cross site metadata", "localhost:5181", "http://localhost:5181", "cross-site", false, false},
		{"contradictory none metadata", "localhost:5181", "http://localhost:5181", "none", false, false},
		{"non-browser", "localhost:5181", "", "", false, true},
		{"cross site without origin", "localhost:5181", "", "cross-site", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/api/v1/session/login", nil)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.fetch != "" {
				r.Header.Set("Sec-Fetch-Site", tc.fetch)
			}
			if got := loginOriginAllowed(r, tc.secure); got != tc.want {
				t.Fatalf("allowed=%v, want %v", got, tc.want)
			}
		})
	}
	r := httptest.NewRequest(http.MethodPost, "http://localhost:5181/api/v1/session/login", nil)
	r.Header.Add("Origin", "http://localhost:5181")
	r.Header.Add("Origin", "http://localhost:5181")
	if loginOriginAllowed(r, false) {
		t.Fatal("duplicate origins accepted")
	}
	r.Header.Del("Origin")
	r.Header.Set("Origin", "http://foreign.example")
	r.Header.Set("X-Forwarded-Host", "foreign.example")
	r.Header.Set("X-Forwarded-Proto", "http")
	if loginOriginAllowed(r, false) {
		t.Fatal("forwarded headers authorized foreign origin")
	}
	r = httptest.NewRequest(http.MethodPost, "https://kapsora.example.com/api/v1/session/login", nil)
	r.Header.Set("Origin", "https://kapsora.example.com")
	if !loginOriginAllowed(r, false) {
		t.Fatal("direct TLS request rejected")
	}
	for _, malformed := range []string{"http://localhost:", "http://::1", "http://localhost#", "http://localhost:65536"} {
		if _, ok := parseLoginOrigin(malformed); ok {
			t.Errorf("accepted malformed origin %q", malformed)
		}
	}
	mapped, okMapped := parseLoginOrigin("http://[::ffff:127.0.0.1]")
	v4, okV4 := parseLoginOrigin("http://127.0.0.1")
	if !okMapped || !okV4 || mapped == v4 {
		t.Fatal("IPv4-mapped IPv6 and IPv4 browser origins collapsed")
	}
}
