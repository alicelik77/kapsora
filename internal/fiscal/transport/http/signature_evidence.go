package fiscalhttp

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/signature"
	"github.com/celikbros/kapsora/internal/identity"
)

// SignatureHandler is wired separately from the ordinary fiscal inbox handler.
// Its routes are meaningful only with an explicitly enabled synthetic policy.
type SignatureHandler struct {
	service *application.SignatureEvidenceService
	denier  Denier
}

func NewSignatureHandler(service *application.SignatureEvidenceService, denier Denier) *SignatureHandler {
	return &SignatureHandler{service: service, denier: denier}
}

func (h *SignatureHandler) CapabilityRoutes(r chi.Router) {
	r.Get("/fiscal/signature-capability", h.Capability)
	r.Get("/fiscal/signature-fixtures/signed-invoice-v1", h.SignedInvoice)
	r.Get("/fiscal/signature-fixtures/signed-invoice-v2", h.SignedInvoiceV2)
	r.Get("/fiscal/signature-fixtures/good-crl-v2", h.GoodCRLV2)
	r.Get("/fiscal/signature-fixtures/revoked-crl-v2", h.RevokedCRLV2)
}

func (h *SignatureHandler) InboxRoutes(r chi.Router, checkMiddleware func(http.Handler) http.Handler) {
	r.Get("/{inboxId}/signature-verification", h.Get)
	if checkMiddleware != nil {
		r.With(checkMiddleware).Post("/{inboxId}/signature-verification", h.Check)
	}
}

func (h *SignatureHandler) require(w http.ResponseWriter, r *http.Request) (identity.RequestContext, bool) {
	rc, err := identity.Require(r.Context(), application.PermissionSignatureVerify)
	if err != nil {
		h.denier.Deny(w, r, err, application.PermissionSignatureVerify)
		return rc, false
	}
	if !rc.Has(application.PermissionRead) {
		h.denier.Deny(w, r, identity.ErrPermissionDenied, application.PermissionRead)
		return rc, false
	}
	return rc, true
}

func (h *SignatureHandler) requireRead(w http.ResponseWriter, r *http.Request) (identity.RequestContext, bool) {
	rc, err := identity.Require(r.Context(), application.PermissionRead)
	if err != nil {
		h.denier.Deny(w, r, err, application.PermissionRead)
		return rc, false
	}
	return rc, true
}

func (h *SignatureHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, application.ErrSignatureUnavailable):
		problem(w, r, 503, "FISCAL_SIGNATURE_UNAVAILABLE", "Sentetik imza kontrolu kullanilamiyor")
	case errors.Is(err, application.ErrSignatureBusy):
		w.Header().Set("Retry-After", "2")
		problem(w, r, 429, "FISCAL_SIGNATURE_BUSY", "Imza kontrolu devam ediyor")
	default:
		(&Handler{denier: h.denier}).fail(w, r, err, application.PermissionSignatureVerify)
	}
}

func (h *SignatureHandler) Capability(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	if err := h.service.CheckCapabilityAccess(r.Context(), rc); err != nil {
		h.fail(w, r, err)
		return
	}
	info, enabled := h.service.Capability()
	_, v2, err := signature.SyntheticPolicyV2()
	if err != nil {
		h.fail(w, r, application.ErrSignatureUnavailable)
		return
	}
	write(w, 200, struct {
		Enabled                 bool                          `json:"enabled"`
		Policy                  signature.SyntheticPolicyInfo `json:"policy"`
		FixtureKey              string                        `json:"fixtureKey"`
		FixtureSHA256           string                        `json:"fixtureSha256"`
		EvaluationTimeIsCurrent bool                          `json:"evaluationTimeIsCurrent"`
		Revocation              struct {
			Enabled          bool                          `json:"enabled"`
			Policy           signature.SyntheticPolicyInfo `json:"policy"`
			FixtureKey       string                        `json:"fixtureKey"`
			FixtureSHA256    string                        `json:"fixtureSha256"`
			EvaluationTime   time.Time                     `json:"evaluationTime"`
			SignedInvoiceURL string                        `json:"signedInvoiceUrl"`
			GoodCRLURL       string                        `json:"goodCRLUrl"`
			RevokedCRLURL    string                        `json:"revokedCRLUrl"`
			MaxCRLBytes      int                           `json:"maxCrlBytes"`
		} `json:"revocation"`
	}{Enabled: enabled, Policy: info, FixtureKey: signature.SyntheticFixtureKey, FixtureSHA256: signature.SyntheticSignedInvoiceSHA256, EvaluationTimeIsCurrent: false, Revocation: struct {
		Enabled          bool                          `json:"enabled"`
		Policy           signature.SyntheticPolicyInfo `json:"policy"`
		FixtureKey       string                        `json:"fixtureKey"`
		FixtureSHA256    string                        `json:"fixtureSha256"`
		EvaluationTime   time.Time                     `json:"evaluationTime"`
		SignedInvoiceURL string                        `json:"signedInvoiceUrl"`
		GoodCRLURL       string                        `json:"goodCRLUrl"`
		RevokedCRLURL    string                        `json:"revokedCRLUrl"`
		MaxCRLBytes      int                           `json:"maxCrlBytes"`
	}{enabled, v2, signature.SyntheticFixtureKeyV2, signature.SyntheticSignedInvoiceV2SHA256, v2.EvaluationTime, "/api/v1/fiscal/signature-fixtures/signed-invoice-v2", "/api/v1/fiscal/signature-fixtures/good-crl-v2", "/api/v1/fiscal/signature-fixtures/revoked-crl-v2", application.MaxCRLEvidenceBytes}})
}

func (h *SignatureHandler) publicV2(w http.ResponseWriter, r *http.Request, contentType, filename string, load func() ([]byte, error)) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	if err := h.service.CheckCapabilityAccess(r.Context(), rc); err != nil {
		h.fail(w, r, err)
		return
	}
	_, enabled := h.service.Capability()
	if !enabled {
		h.fail(w, r, application.ErrSignatureUnavailable)
		return
	}
	b, err := load()
	if err != nil {
		h.fail(w, r, application.ErrSignatureUnavailable)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}
func (h *SignatureHandler) SignedInvoiceV2(w http.ResponseWriter, r *http.Request) {
	h.publicV2(w, r, "application/xml", "synthetic-signed-invoice-v2.xml", signature.SyntheticSignedInvoiceV2)
}
func (h *SignatureHandler) GoodCRLV2(w http.ResponseWriter, r *http.Request) {
	h.publicV2(w, r, "application/pkix-crl", "synthetic-good-v2.crl", func() ([]byte, error) { return signature.SyntheticCRLV2(false) })
}
func (h *SignatureHandler) RevokedCRLV2(w http.ResponseWriter, r *http.Request) {
	h.publicV2(w, r, "application/pkix-crl", "synthetic-revoked-v2.crl", func() ([]byte, error) { return signature.SyntheticCRLV2(true) })
}

func (h *SignatureHandler) SignedInvoice(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	if err := h.service.CheckCapabilityAccess(r.Context(), rc); err != nil {
		h.fail(w, r, err)
		return
	}
	_, enabled := h.service.Capability()
	if !enabled {
		h.fail(w, r, application.ErrSignatureUnavailable)
		return
	}
	b, err := signature.SyntheticSignedInvoice()
	if err != nil {
		h.fail(w, r, application.ErrSignatureUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("Content-Disposition", "attachment; filename=synthetic-signed-invoice-v1.xml")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (h *SignatureHandler) Get(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.requireRead(w, r)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	out, err := h.service.Get(r.Context(), rc, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

// StoredResultGate executes before an idempotency receipt is disclosed.
func (h *SignatureHandler) StoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := h.require(w, r)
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

func (h *SignatureHandler) Check(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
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
	var body struct{}
	if !jsonBody(w, r, &body) {
		return
	}
	out, err := h.service.Check(r.Context(), rc, id, version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	write(w, 200, out)
}
