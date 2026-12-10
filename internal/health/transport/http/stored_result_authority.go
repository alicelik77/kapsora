package healthhttp

import (
	"net/http"

	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// StoredClinicalReceiptAccessGate applies the ordinary clinical-header parser
// and purpose reference validation to a cached clinical response. It reports
// whether it wrote an error; the caller separately checks original resource
// grants before releasing the stored bytes.
func (h *Handler) StoredClinicalReceiptAccessGate(w http.ResponseWriter, r *http.Request, sensitive bool) bool {
	if h == nil || h.svc == nil {
		httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
			Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
		return true
	}
	req, ok := h.accessRequest(w, r)
	if !ok {
		return true
	}
	if req.FinancialOnly {
		h.writeError(w, r, application.ErrClinicalReadRequired)
		return true
	}
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.writeError(w, r, identity.ErrUnauthenticated)
		return true
	}
	if sensitive && req.PurposeCode == "" {
		h.writeError(w, r, application.ErrAccessPurposeRequired)
		return true
	}
	if err := h.svc.ValidateStoredReceiptPurpose(r.Context(), rc, req); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}
