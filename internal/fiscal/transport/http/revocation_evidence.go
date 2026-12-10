package fiscalhttp

import (
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/identity"
)

type RevocationHandler struct {
	service *application.RevocationEvidenceService
	denier  Denier
}

func NewRevocationHandler(service *application.RevocationEvidenceService, denier Denier) *RevocationHandler {
	return &RevocationHandler{service: service, denier: denier}
}
func (h *RevocationHandler) InboxRoutes(r chi.Router, checkMiddleware func(http.Handler) http.Handler) {
	noStore := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, req)
		})
	}
	r.With(noStore).Get("/{inboxId}/revocation-verification", h.Get)
	if checkMiddleware != nil {
		r.With(noStore, checkMiddleware).Post("/{inboxId}/revocation-verification", h.Check)
	}
}
func (h *RevocationHandler) require(w http.ResponseWriter, r *http.Request, verify bool) (identity.RequestContext, bool) {
	permission := application.PermissionRead
	if verify {
		permission = application.PermissionSignatureVerify
	}
	rc, err := identity.Require(r.Context(), permission)
	if err != nil {
		h.denier.Deny(w, r, err, permission)
		return rc, false
	}
	if verify && !rc.Has(application.PermissionRead) {
		h.denier.Deny(w, r, identity.ErrPermissionDenied, application.PermissionRead)
		return rc, false
	}
	return rc, true
}
func (h *RevocationHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, application.ErrRevocationUnavailable):
		problem(w, r, 503, "FISCAL_CRL_UNAVAILABLE", "Sentetik CRL kontrolu kullanilamiyor")
	case errors.Is(err, application.ErrRevocationSignature):
		problem(w, r, 409, "FISCAL_CRL_SIGNATURE_REQUIRED", "Gecerli imza kaniti gerekli")
	case errors.Is(err, application.ErrRevocationLimit):
		problem(w, r, 413, "FISCAL_CRL_LIMIT", "CRL siniri asildi")
	case errors.Is(err, application.ErrRevocationExpired):
		problem(w, r, 422, "FISCAL_CRL_EXPIRED", "CRL test zamanini kapsamiyor")
	case errors.Is(err, application.ErrRevocationUnsupported):
		problem(w, r, 422, "FISCAL_CRL_UNSUPPORTED", "CRL kapsami desteklenmiyor")
	case errors.Is(err, application.ErrRevocationMalformed):
		problem(w, r, 422, "FISCAL_CRL_MALFORMED", "CRL gecersiz")
	case errors.Is(err, application.ErrRevocationMismatch):
		problem(w, r, 422, "FISCAL_CRL_MISMATCH", "CRL test sertifikasi ile uyusmuyor")
	default:
		(&Handler{denier: h.denier}).fail(w, r, err, application.PermissionSignatureVerify)
	}
}
func (h *RevocationHandler) Get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := h.require(w, r, false)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var cursor uuid.UUID
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		var err error
		cursor, err = uuid.Parse(raw)
		if err != nil || cursor == uuid.Nil {
			problem(w, r, 400, "CURSOR_INVALID", "Sayfa isareti gecersiz")
			return
		}
	}
	out, err := h.service.Get(r.Context(), rc, id, cursor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	write(w, 200, out)
}
func (h *RevocationHandler) StoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := h.require(w, r, true)
	if !ok {
		return true
	}
	id, ok := itemID(w, r)
	if !ok {
		return true
	}
	version, ok := match(w, r)
	if !ok {
		return true
	}
	if err := h.service.CheckStoredAccess(r.Context(), rc, id, version); err != nil {
		h.fail(w, r, err)
		return true
	}
	return false
}
func (h *RevocationHandler) Check(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := h.require(w, r, true)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	version, ok := match(w, r)
	if !ok {
		return
	}
	var body struct {
		SignatureEvidenceID uuid.UUID `json:"signatureEvidenceId"`
		CRLDERBase64        string    `json:"crlDerBase64"`
	}
	if !jsonBody(w, r, &body) {
		return
	}
	if len(body.CRLDERBase64) > application.MaxCRLEvidenceBytes*4/3+4 {
		h.fail(w, r, application.ErrRevocationLimit)
		return
	}
	der, err := base64.StdEncoding.Strict().DecodeString(body.CRLDERBase64)
	if err != nil {
		h.fail(w, r, application.ErrRevocationMalformed)
		return
	}
	out, err := h.service.Check(r.Context(), rc, id, version, body.SignatureEvidenceID, der)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	write(w, 200, out)
}
