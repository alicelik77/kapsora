package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/identity"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
	"github.com/celikbros/kapsora/internal/provision"
)

func (d routerDeps) provisionHandler(sessions *identityhttp.Middleware) provision.Handler {
	h := provision.Handler{
		Service: &provision.Service{Pool: d.pool, Authorization: d.authorizations,
			Documents: d.documents, RefreshContext: d.ident.currentExportContext,
			RefreshContextTx:  d.ident.currentContextTx,
			TemplateAuthority: identitypg.NewAdmissionConfigAuthority(d.cfg.Session.IdleTimeout)},
		Denier:              sessions,
		GenerateMiddleware:  d.provisionIdempotent("provision.generate", sessions),
		SignatureMiddleware: d.provisionIdempotent("provision.signature", sessions),
	}
	h.TemplateCreateMiddleware = d.idempotentWithCurrentPermission("provision.template.create", "program.manage", sessions, h.TemplateStoredResultGate)
	h.TemplateActivateMiddleware = d.idempotentWithCurrentPermission("provision.template.activate", "program.manage", sessions, h.TemplateStoredResultGate)
	return h
}

// Replays disclose the saved recipient/artifact only while the actor still has
// the command's exact manage scope on its source authorization. The same gate
// runs after a receipt lock wait; a former read grant cannot substitute for it.
func (d routerDeps) provisionIdempotent(command string, sessions *identityhttp.Middleware) func(http.Handler) http.Handler {
	permission := provision.PermissionGenerate
	if command == "provision.signature" {
		permission = provision.PermissionSign
	}
	source := &provision.Service{Pool: d.pool, Authorization: d.authorizations}
	gate := func(w http.ResponseWriter, r *http.Request) bool {
		original, ok := identity.FromContext(r.Context())
		if !ok {
			sessions.Deny(w, r, identity.ErrUnauthenticated, permission)
			return true
		}
		current, err := d.ident.currentExportContext(r.Context(), original)
		if err != nil || (!current.Has(authorizationapp.PermissionManage) && !current.Has(permission)) {
			if err == nil {
				err = identity.ErrPermissionDenied
			}
			sessions.Deny(w, r, err, permission)
			return true
		}
		id, err := uuid.Parse(chi.URLParam(r, "authorizationId"))
		if err == nil && d.authorizations != nil {
			err = source.CheckCommandAuthority(r.Context(), current, id, permission)
		} else {
			err = authorizationapp.ErrAuthorizationNotFound
		}
		if err != nil {
			httpx.WriteProblem(w, r, httpx.Problem{Type: httpx.ProblemTypeBase + "provision/not-found", Title: "Provizyon bulunamadı", Status: http.StatusNotFound, Code: "PROVISION_NOT_FOUND"})
			return true
		}
		return false
	}
	return idempotency.Middleware(d.pool, idempotency.Options{
		CommandCode: command, Scope: idempotencyScope, Logger: d.logger,
		HashHeaders: []string{"If-Match"}, BeforeStoredResult: gate,
		BeforeStoredResponse: func(w http.ResponseWriter, r *http.Request, _ idempotency.StoredResult) bool { return gate(w, r) },
	})
}
