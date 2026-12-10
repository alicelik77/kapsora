package fiscalhttp

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/celikbros/kapsora/internal/fiscal/application"
)

func (h *Handler) XMLValidationRoutes(r chi.Router, middleware func(http.Handler) http.Handler) {
	if h.xml == nil || middleware == nil {
		return
	}
	r.Get("/{inboxId}/xml-validation", h.GetXMLValidation)
	r.With(middleware).Post("/{inboxId}/xml-validation", h.CheckXMLValidation)
}

func (h *Handler) StoredXMLResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := h.require(w, r, application.PermissionImport)
	if !ok {
		return true
	}
	id, ok := itemID(w, r)
	if !ok {
		return true
	}
	if h.xml == nil {
		problem(w, r, 503, "FISCAL_XML_UNAVAILABLE", "XML kontrolu kullanilamiyor")
		return true
	}
	if err := h.xml.CheckStoredAccess(r.Context(), rc, id); err != nil {
		h.fail(w, r, err, application.PermissionImport)
		return true
	}
	return false
}

func (h *Handler) GetXMLValidation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, application.PermissionRead)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	out, err := h.xml.Get(r.Context(), rc, id)
	if err != nil {
		h.fail(w, r, err, application.PermissionRead)
		return
	}
	write(w, 200, out)
}

func (h *Handler) CheckXMLValidation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, application.PermissionImport)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct{}
	if !jsonBody(w, r, &body) {
		return
	}
	out, err := h.xml.Check(r.Context(), rc, id)
	if err != nil {
		h.fail(w, r, err, application.PermissionImport)
		return
	}
	write(w, 200, out)
}
