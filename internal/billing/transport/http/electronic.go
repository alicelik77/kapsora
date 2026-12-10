package billinghttp

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func (h *Handler) ElectronicCapabilityStoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.deny.Deny(w, r, identity.ErrUnauthenticated, "provider.manage")
		return true
	}
	id, ok := h.providerID(w, r)
	if !ok {
		return true
	}
	if err := h.svc.CheckElectronicCapabilityAuthority(r.Context(), rc, id); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}

func (h *Handler) GetElectronicNumber(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionRead)
	if !ok {
		return
	}
	id, ok := h.invoiceID(w, r)
	if !ok {
		return
	}
	rec, err := h.svc.GetElectronicNumber(r.Context(), rc, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(rec.RowVersion))
	writeJSON(w, http.StatusOK, rec)
}
func (h *Handler) PutElectronicNumber(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionManage)
	if !ok {
		return
	}
	id, ok := h.invoiceID(w, r)
	if !ok {
		return
	}
	version, ok := requireIfMatch(w, r)
	if !ok {
		return
	}
	var body struct {
		Number string `json:"number"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := h.svc.PutElectronicNumber(r.Context(), rc, id, version, body.Number)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(rec.RowVersion))
	writeJSON(w, http.StatusOK, rec)
}

// ElectronicCapabilityRoutes mounts under /api/v1/providers. Maker/checker
// controls use the existing provider.manage grant with step-up.
func (h *Handler) ElectronicCapabilityRoutes(r chi.Router, create, activate func(http.Handler) http.Handler) {
	r.Get("/{providerId}/einvoice-capabilities", h.ListElectronicCapabilities)
	r.With(wrap(create)).Post("/{providerId}/einvoice-capabilities", h.CreateElectronicCapability)
	r.With(wrap(activate)).Post("/{providerId}/einvoice-capabilities/{capabilityId}/activate", h.ActivateElectronicCapability)
}
func (h *Handler) providerID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "providerId"))
	if err != nil {
		h.writeError(w, r, application.ErrProviderUnknown)
		return uuid.Nil, false
	}
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.deny.Deny(w, r, identity.ErrUnauthenticated, "provider.manage")
		return uuid.Nil, false
	}
	organizationID, err := h.svc.ResolveProviderProfileOrganization(r.Context(), rc, id)
	if err != nil {
		h.writeError(w, r, err)
		return uuid.Nil, false
	}
	return organizationID, true
}
func (h *Handler) ListElectronicCapabilities(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, "provider.manage")
	if !ok {
		return
	}
	id, ok := h.providerID(w, r)
	if !ok {
		return
	}
	rows, err := h.svc.ListElectronicCapabilities(r.Context(), rc, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": rows})
}
func (h *Handler) CreateElectronicCapability(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, "provider.manage")
	if !ok {
		return
	}
	id, ok := h.providerID(w, r)
	if !ok {
		return
	}
	var body struct {
		EffectiveFrom string `json:"effectiveFrom"`
		CopyOnSubmit  *bool  `json:"copyOnSubmit"`
		SourceRef     string `json:"sourceRef"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.CopyOnSubmit == nil {
		problem(w, r, http.StatusUnprocessableEntity, "invoices/invalid-capability", "INVALID_REQUEST_BODY", "Otomatik numara kopyalama seçimi gerekli", "copyOnSubmit")
		return
	}
	day, err := time.Parse("2006-01-02", strings.TrimSpace(body.EffectiveFrom))
	if err != nil {
		h.writeError(w, r, application.ErrElectronicCapabilityRequired)
		return
	}
	rec, err := h.svc.CreateElectronicCapability(r.Context(), rc, id, day, *body.CopyOnSubmit, body.SourceRef)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(rec.RowVersion))
	writeJSON(w, http.StatusCreated, rec)
}
func (h *Handler) ActivateElectronicCapability(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, "provider.manage")
	if !ok {
		return
	}
	provider, ok := h.providerID(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "capabilityId"))
	if err != nil {
		h.writeError(w, r, application.ErrElectronicCapabilityNotFound)
		return
	}
	version, ok := requireIfMatch(w, r)
	if !ok {
		return
	}
	rec, err := h.svc.ActivateElectronicCapability(r.Context(), rc, provider, id, version)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(rec.RowVersion))
	writeJSON(w, http.StatusOK, rec)
}
