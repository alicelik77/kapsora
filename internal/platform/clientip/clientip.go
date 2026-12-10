// Package clientip resolves a request's client address at the trusted ingress boundary.
package clientip

import (
	"context"
	"net"
	"net/http"
	"net/netip"
)

type contextKey struct{}

// Middleware records one client address for downstream rate limiting and audit metadata.
// A proxy header is considered only when the original TCP peer is explicitly trusted.
func Middleware(trusted []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			addr, ok := resolve(r, trusted)
			if ok {
				r = r.WithContext(context.WithValue(r.Context(), contextKey{}, addr))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// FromRequest returns the resolved client address, or the socket peer for requests
// outside the middleware (such as isolated handler tests).
func FromRequest(r *http.Request) (netip.Addr, bool) {
	if addr, ok := r.Context().Value(contextKey{}).(netip.Addr); ok {
		return addr, true
	}
	return peerAddr(r.RemoteAddr)
}

func resolve(r *http.Request, trusted []netip.Prefix) (netip.Addr, bool) {
	peer, ok := peerAddr(r.RemoteAddr)
	if !ok {
		return netip.Addr{}, false
	}
	allowed := false
	for _, prefix := range trusted {
		if prefix.Contains(peer) {
			allowed = true
			break
		}
	}
	if !allowed {
		return peer, true
	}
	values := r.Header.Values("X-Real-IP")
	if len(values) != 1 {
		return peer, true
	}
	client, err := netip.ParseAddr(values[0])
	if err != nil || client.Zone() != "" {
		return peer, true
	}
	return client.Unmap(), true
}

func peerAddr(remote string) (netip.Addr, bool) {
	host := remote
	if split, _, err := net.SplitHostPort(remote); err == nil {
		host = split
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}
