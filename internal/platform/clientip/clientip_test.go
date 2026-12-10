package clientip

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestMiddlewareTrustsOneLiteralOnlyFromConfiguredPeer(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	cases := []struct {
		name   string
		peer   string
		header []string
		trust  bool
		want   string
	}{
		{"default ignores header", "127.0.0.1:1234", []string{"203.0.113.1"}, false, "127.0.0.1"},
		{"IPv4 trusted", "127.0.0.1:1234", []string{"203.0.113.1"}, true, "203.0.113.1"},
		{"mapped IPv4 peer", "[::ffff:127.0.0.1]:1234", []string{"203.0.113.1"}, true, "203.0.113.1"},
		{"IPv6 trusted", "[::1]:1234", []string{"2001:db8::9"}, true, "2001:db8::9"},
		{"mapped client", "[::1]:1234", []string{"::ffff:203.0.113.7"}, true, "203.0.113.7"},
		{"untrusted peer", "198.51.100.2:1234", []string{"203.0.113.1"}, true, "198.51.100.2"},
		{"missing header", "127.0.0.1:1234", nil, true, "127.0.0.1"},
		{"two headers", "127.0.0.1:1234", []string{"203.0.113.1", "203.0.113.2"}, true, "127.0.0.1"},
		{"comma list", "127.0.0.1:1234", []string{"203.0.113.1, 203.0.113.2"}, true, "127.0.0.1"},
		{"port", "127.0.0.1:1234", []string{"203.0.113.1:9"}, true, "127.0.0.1"},
		{"zone", "127.0.0.1:1234", []string{"fe80::1%eth0"}, true, "127.0.0.1"},
		{"space", "127.0.0.1:1234", []string{" 203.0.113.1"}, true, "127.0.0.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.peer
			for _, v := range tc.header {
				req.Header.Add("X-Real-IP", v)
			}
			req.Header.Set("X-Forwarded-For", "192.0.2.9")
			req.Header.Set("Forwarded", "for=192.0.2.8")
			var got netip.Addr
			useTrust := trusted
			if !tc.trust {
				useTrust = nil
			}
			h := Middleware(useTrust)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got, _ = FromRequest(r)
				if r.RemoteAddr != tc.peer {
					t.Fatalf("RemoteAddr changed to %q", r.RemoteAddr)
				}
			}))
			h.ServeHTTP(httptest.NewRecorder(), req)
			if got.String() != tc.want {
				t.Fatalf("client = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestInvalidPeerCannotTrustHeader(t *testing.T) {
	for _, peer := range []string{"", "not-an-ip:1234", "[fe80::1%eth0]:1234"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Real-IP", "203.0.113.1")
		h := Middleware([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if addr, ok := FromRequest(r); ok {
				t.Errorf("invalid peer %q resolved to %s", peer, addr)
			}
		}))
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}
