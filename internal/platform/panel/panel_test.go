package panel

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAddressRequiresPanelBinding(t *testing.T) {
	t.Setenv("HOST", "127.0.0.1")
	t.Setenv("PORT", "48080")
	if got, err := Address(); err != nil || got != "127.0.0.1:48080" {
		t.Fatalf("address %q: %v", got, err)
	}
	for _, tc := range []struct{ host, port string }{{"0.0.0.0", "48080"}, {"localhost", "48080"}, {"127.0.0.1", ""}, {"127.0.0.1", "0"}, {"127.0.0.1", "65536"}} {
		t.Setenv("HOST", tc.host)
		t.Setenv("PORT", tc.port)
		if _, err := Address(); err == nil {
			t.Fatalf("accepted %q:%q", tc.host, tc.port)
		}
	}
}

func TestProxyHeadersOnlyTrustsLoopback(t *testing.T) {
	h := ProxyHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Client", r.Header.Get("X-Real-IP"))
		w.Header().Set("Proto", r.Header.Get("X-Forwarded-Proto"))
		w.Header().Set("Forwarded", r.Header.Get("X-Forwarded-For"))
	}))
	for _, tc := range []struct{ peer, xff, proto, wantIP, wantProto string }{
		{"127.0.0.1:42", "203.0.113.1", "https", "203.0.113.1", "https"},
		{"127.0.0.1:42", "203.0.113.1, 127.0.0.1", "https", "", "https"},
		{"192.0.2.1:42", "203.0.113.1", "https", "", ""},
	} {
		r := httptest.NewRequest("GET", "http://example.test/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Forwarded-For", tc.xff)
		r.Header.Set("X-Forwarded-Proto", tc.proto)
		r.Header.Set("X-Real-IP", "198.51.100.1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Header().Get("Client") != tc.wantIP || w.Header().Get("Proto") != tc.wantProto || w.Header().Get("Forwarded") != "" {
			t.Fatalf("%+v: headers %v", tc, w.Header())
		}
	}
}
