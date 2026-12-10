package healthhttp

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

var admissionConfigETag = regexp.MustCompile(`^"[0-9a-f]{64}"$`)

// AdmissionConfigRoutes mounts under /api/v1/admin/programs. The integration
// router supplies its ordinary command idempotency middleware for PUT.
func (h *Handler) AdmissionConfigRoutes(r chi.Router, putMiddleware func(http.Handler) http.Handler) {
	r.Get("/{programId}/admission-service", h.GetProgramAdmissionService)
	r.With(wrap(putMiddleware)).Put("/{programId}/admission-service", h.PutProgramAdmissionService)
}

func admissionConfigContext(r *http.Request) (identity.RequestContext, error) {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		return identity.RequestContext{}, identity.ErrUnauthenticated
	}
	if rc.App != identity.AppBackoffice {
		return rc, identity.ErrPermissionDenied
	}
	return rc, nil
}

func (h *Handler) admissionConfigError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		problem(w, r, 401, "health/admission-config-unauthenticated", "UNAUTHENTICATED", "Oturum gerekli", "")
	case errors.Is(err, identity.ErrStepUpRequired):
		problem(w, r, 403, "health/admission-config-step-up", "STEP_UP_REQUIRED", "Parola doğrulaması gerekli", "")
	case errors.Is(err, identity.ErrPermissionDenied):
		problem(w, r, 403, "health/admission-config-permission", "PERMISSION_DENIED", "Yetki yok", "")
	case errors.Is(err, application.ErrAdmissionServiceStale):
		problem(w, r, 412, "health/admission-config-stale", "ETAG_MISMATCH", "Yatış hizmeti ayarı değişti", "")
	case errors.Is(err, application.ErrAdmissionServiceProgramNotFound):
		problem(w, r, 404, "health/admission-config-program-not-found", "PROGRAM_NOT_FOUND", "Program bulunamadı", "")
	case errors.Is(err, application.ErrAdmissionServiceConfiguration), errors.Is(err, application.ErrAdmissionServiceUnknown):
		problem(w, r, 422, "health/admission-config-invalid", "ADMISSION_SERVICE_CONFIGURATION_INVALID", "Yatış hizmeti ayarı geçersiz", "")
	default:
		h.logger.Error("admission config failed", "error", err)
		problem(w, r, 500, "generic/internal-error", "INTERNAL_ERROR", "Beklenmeyen hata", "")
	}
}

func admissionProgramID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "programId"))
	if err != nil || id == uuid.Nil {
		problem(w, r, 404, "health/admission-config-program-not-found", "PROGRAM_NOT_FOUND", "Program bulunamadı", "")
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) GetProgramAdmissionService(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, err := admissionConfigContext(r)
	if err != nil {
		h.admissionConfigError(w, r, err)
		return
	}
	id, ok := admissionProgramID(w, r)
	if !ok {
		return
	}
	view, err := h.svc.ReadProgramAdmissionService(r.Context(), rc, id)
	if err != nil {
		h.admissionConfigError(w, r, err)
		return
	}
	w.Header().Set("ETag", view.ETag)
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) PutProgramAdmissionService(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, err := admissionConfigContext(r)
	if err != nil {
		h.admissionConfigError(w, r, err)
		return
	}
	if !rc.StepUpValid {
		h.admissionConfigError(w, r, identity.ErrStepUpRequired)
		return
	}
	id, ok := admissionProgramID(w, r)
	if !ok {
		return
	}
	match := r.Header.Get("If-Match")
	if !admissionConfigETag.MatchString(match) {
		problem(w, r, 428, "health/admission-config-if-match", "IF_MATCH_REQUIRED", "If-Match gerekli", "")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 16 || len(key) > 128 {
		problem(w, r, 400, "health/admission-config-idempotency", "IDEMPOTENCY_KEY_INVALID", "Idempotency-Key geçersiz", "")
		return
	}
	var body struct {
		ServiceCode                string `json:"serviceCode"`
		RequireReportAdmissionDate *bool  `json:"requireReportAdmissionDate"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	var view application.ProgramAdmissionService
	if body.RequireReportAdmissionDate == nil {
		view, err = h.svc.ConfigureProgramAdmissionService(r.Context(), rc, id, body.ServiceCode, match)
	} else {
		view, err = h.svc.ConfigureProgramAdmissionService(r.Context(), rc, id, body.ServiceCode, match, *body.RequireReportAdmissionDate)
	}
	if err != nil {
		h.admissionConfigError(w, r, err)
		return
	}
	w.Header().Set("ETag", view.ETag)
	writeJSON(w, http.StatusOK, view)
}

// AdmissionConfigStoredResultGate prevents a cached successful PUT from being
// returned after the actor loses its grant or the target program is retired.
func (h *Handler) AdmissionConfigStoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, err := admissionConfigContext(r)
	if err != nil {
		h.admissionConfigError(w, r, err)
		return true
	}
	if !rc.StepUpValid {
		h.admissionConfigError(w, r, identity.ErrStepUpRequired)
		return true
	}
	id, ok := admissionProgramID(w, r)
	if !ok {
		return true
	}
	if err = h.svc.ValidateProgramAdmissionServiceReplay(r.Context(), rc, id); err != nil {
		h.admissionConfigError(w, r, err)
		return true
	}
	return false
}
