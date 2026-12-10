package panel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Address accepts only CelikPanel's mandatory private binding contract.
func Address() (string, error) {
	host := os.Getenv("HOST")
	if host != "127.0.0.1" {
		return "", errors.New("HOST must be 127.0.0.1")
	}
	port, err := strconv.Atoi(os.Getenv("PORT"))
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("PORT must be an integer from 1 to 65535")
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// CheckRuntimeRole permits the panel database owner, while rejecting privileged
// role attributes that could bypass row security globally.
func CheckRuntimeRole(ctx context.Context, pool *pgxpool.Pool) error {
	var privileged bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_roles r WHERE (r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication)
		AND pg_has_role(current_user, r.oid, 'MEMBER')
	)`).Scan(&privileged)
	if err != nil {
		return fmt.Errorf("check runtime database role: %w", err)
	}
	if privileged {
		return errors.New("runtime database role must not hold privileged role attributes")
	}
	return nil
}

// ProxyHeaders trusts one overwritten X-Forwarded-For and Proto value only
// from the local CelikPanel proxy. X-Real-IP is the existing API's audit input.
func ProxyHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, _, err := net.SplitHostPort(r.RemoteAddr)
		loopback := err == nil && peer == "127.0.0.1"
		if loopback {
			values := r.Header.Values("X-Forwarded-For")
			if len(values) == 1 && !strings.Contains(values[0], ",") {
				if ip, e := netip.ParseAddr(strings.TrimSpace(values[0])); e == nil && ip.IsValid() && ip.Zone() == "" {
					r.Header.Set("X-Real-IP", ip.Unmap().String())
				} else {
					r.Header.Del("X-Real-IP")
				}
			} else {
				r.Header.Del("X-Real-IP")
			}
			proto := r.Header.Values("X-Forwarded-Proto")
			if len(proto) != 1 || proto[0] != "https" {
				r.Header.Del("X-Forwarded-Proto")
			}
		} else {
			r.Header.Del("X-Real-IP")
			r.Header.Del("X-Forwarded-Proto")
		}
		r.Header.Del("X-Forwarded-For")
		r.Header.Del("Forwarded")
		r.Header.Del("X-Forwarded-Host")
		next.ServeHTTP(w, r)
	})
}
