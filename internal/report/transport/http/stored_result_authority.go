package reporthttp

import (
	"net/http"

	kapsorav1 "github.com/celikbros/kapsora/api/generated/kapsorav1"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/report/application"
)

// StoredCreateExportResultGate runs after the session and grants have been
// refreshed, including after a lock wait on the idempotency key.
func (h *Handler) StoredCreateExportResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.deny.Deny(w, r, identity.ErrUnauthenticated, application.PermissionExport)
		return true
	}
	var body kapsorav1.CreateExport
	if !decodeJSON(w, r, &body) {
		return true
	}
	if err := h.svc.CheckCreateExportStoredResultAccess(rc, body.ProviderOrganizationId, string(body.Kind)); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}

// StoredDownloadExportResultGate verifies the stored export before a cached
// download response can be returned. It never creates a fresh URL on replay.
func (h *Handler) StoredDownloadExportResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.deny.Deny(w, r, identity.ErrUnauthenticated, application.PermissionExport)
		return true
	}
	id, ok := h.pathUUID(w, r, "exportId", application.ErrExportNotFound)
	if !ok {
		return true
	}
	if err := h.svc.CheckDownloadExportStoredResultAccess(r.Context(), rc, id); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}
