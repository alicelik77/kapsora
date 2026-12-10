package api

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// idempotentWithCurrentPermission guards an existing receipt after the claim's
// possible lock wait. The execute path retains the command handler's own checks.
// Commands opted into this wrapper use this additional replay gate.
func (d routerDeps) idempotentWithCurrentPermission(commandCode, permission string, sessions *identityhttp.Middleware, resourceGate func(http.ResponseWriter, *http.Request) bool) func(http.Handler) http.Handler {
	return d.idempotentWithCurrentPermissions(commandCode, []string{permission}, sessions, resourceGate)
}

// idempotentWithCurrentPermissions supports commands whose alternative grants
// must each be resolved freshly and independently before a stored receipt is shown.
func (d routerDeps) idempotentWithCurrentPermissions(commandCode string, permissions []string, sessions *identityhttp.Middleware, resourceGate func(http.ResponseWriter, *http.Request) bool) func(http.Handler) http.Handler {
	return d.idempotentWithCurrentPermissionsOption(commandCode, permissions, sessions, resourceGate, false)
}

// Optional keys still protect a stored receipt when present. A no-key request
// remains a fresh command and receives its ordinary handler authorization.
func (d routerDeps) idempotentOptionalWithCurrentPermission(commandCode, permission string, sessions *identityhttp.Middleware, resourceGate func(http.ResponseWriter, *http.Request) bool) func(http.Handler) http.Handler {
	return d.idempotentWithCurrentPermissionsOption(commandCode, []string{permission}, sessions, resourceGate, true)
}

func (d routerDeps) idempotentWithCurrentPermissionsOption(commandCode string, permissions []string, sessions *identityhttp.Middleware, resourceGate func(http.ResponseWriter, *http.Request) bool, optional bool) func(http.Handler) http.Handler {
	return d.idempotentWithCurrentPermissionsResponseOption(commandCode, permissions, sessions, resourceGate, optional, nil)
}

func (d routerDeps) idempotentWithCurrentPermissionsResponseOption(commandCode string, permissions []string, sessions *identityhttp.Middleware, resourceGate func(http.ResponseWriter, *http.Request) bool, optional bool, responseGate func(http.ResponseWriter, *http.Request, idempotency.StoredResult) bool) func(http.Handler) http.Handler {
	if len(permissions) == 0 {
		panic("stored-result permissions unavailable")
	}
	permission := permissions[0]
	return idempotency.Middleware(d.pool, idempotency.Options{
		CommandCode:          commandCode,
		Scope:                idempotencyScope,
		Logger:               d.logger,
		Optional:             optional,
		BeforeStoredResponse: responseGate,
		BeforeStoredResult: func(w http.ResponseWriter, r *http.Request) bool {
			deny := func(request *http.Request, err error) bool {
				if sessions != nil {
					sessions.Deny(w, request, err, permission)
				} else {
					identityhttp.WriteAuthError(w, request, err, d.logger)
				}
				return true
			}
			if sessions == nil || d.ident.service == nil || d.ident.authz == nil {
				return deny(r, errors.New("stored-result authority unavailable"))
			}
			original, ok := identity.FromContext(r.Context())
			if !ok || original.SessionID == "" || original.TenantID == uuid.Nil || original.Principal.ActorID == uuid.Nil {
				return deny(r, identity.ErrUnauthenticated)
			}
			// A request context was resolved before generic idempotency claimed the key.
			// Re-read the session and grants now: another transaction may have revoked
			// them while that claim waited on an in-progress command.
			session, err := d.ident.service.LoadSession(r.Context(), original.SessionID)
			if err != nil {
				if errors.Is(err, identity.ErrSessionNotFound) {
					err = identity.ErrUnauthenticated
				}
				return deny(r, err)
			}
			if session.ActorID != original.Principal.ActorID {
				return deny(r, identity.ErrUnauthenticated)
			}
			current, err := d.ident.authz.ResolveTenantContext(r.Context(), session, original.TenantID, original.App, original.RequestID)
			if err != nil {
				return deny(r, err)
			}
			if current.SessionID != original.SessionID || current.Principal.ActorID != original.Principal.ActorID || current.TenantID != original.TenantID {
				return deny(r, identity.ErrUnauthenticated)
			}
			freshRequest := r.WithContext(identity.WithRequestContext(r.Context(), current))
			var permissionErr error
			allowed := false
			for _, candidate := range permissions {
				if _, permissionErr = identity.Require(freshRequest.Context(), candidate); permissionErr == nil {
					allowed = true
					break
				}
			}
			if !allowed {
				return deny(freshRequest, permissionErr)
			}
			if resourceGate == nil {
				return deny(freshRequest, errors.New("stored-result resource gate unavailable"))
			}
			if resourceGate(w, freshRequest) {
				return true
			}
			return false
		},
	})
}
