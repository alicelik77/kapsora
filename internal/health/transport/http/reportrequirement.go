package healthhttp

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	kapsorav1 "github.com/celikbros/kapsora/api/generated/kapsorav1"
	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

func (h *Handler) ReportRequirementRoutes(r chi.Router, commandMiddleware func(http.Handler) http.Handler) {
	r.Get("/medical-report-requirements", h.ListMedicalReportRequirements)
	r.With(wrap(commandMiddleware)).Post("/medical-report-requirements", h.CreateMedicalReportRequirement)
	r.With(wrap(commandMiddleware)).Post("/medical-report-requirements/{id}/activate", h.ActivateMedicalReportRequirement)
}

func (h *Handler) ReportRequirementStoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.reportRequirementError(w, r, identity.ErrUnauthenticated)
		return true
	}
	if err := h.svc.ValidateReportRequirementReplay(r.Context(), rc); err != nil {
		h.reportRequirementError(w, r, err)
		return true
	}
	return false
}

func (h *Handler) reportRequirementError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		problem(w, r, 401, "health/report-requirement-auth", "UNAUTHENTICATED", "Oturum gerekli", "")
	case errors.Is(err, identity.ErrStepUpRequired):
		problem(w, r, 403, "health/report-requirement-step-up", "STEP_UP_REQUIRED", "Ek doğrulama gerekli", "")
	case errors.Is(err, identity.ErrPermissionDenied):
		problem(w, r, 403, "health/report-requirement-permission", "PERMISSION_DENIED", "Yetki yok", "")
	case errors.Is(err, application.ErrReportRequirementStale):
		problem(w, r, 412, "health/report-requirement-stale", "ETAG_MISMATCH", "Gereklilik değişti veya etkinleştirilemez", "")
	case errors.Is(err, application.ErrReportRequirementInvalid):
		problem(w, r, 422, "health/report-requirement-invalid", "REPORT_REQUIREMENT_INVALID", "Rapor gerekliliği geçersiz", "")
	case errors.Is(err, application.ErrAccessPurposeRequired):
		problem(w, r, 428, "health/report-requirement-purpose", "ACCESS_PURPOSE_REQUIRED", "Erişim amacı belirtilmeli", "")
	default:
		h.logger.Error("report requirement failed", "error", err)
		problem(w, r, 500, "generic/internal-error", "INTERNAL_ERROR", "Beklenmeyen hata", "")
	}
}

func reportRequirementWire(in application.ReportRequirement) kapsorav1.MedicalReportRequirement {
	out := kapsorav1.MedicalReportRequirement{Id: in.ID, ProgramId: in.ProgramID, ServiceDefinitionId: in.ServiceDefinitionID, SupersedesRequirementId: in.SupersedesRequirementID, SchemaVersion: in.SchemaVersion, Required: in.Required, ReportType: in.ReportType, ReportSubtype: in.ReportSubtype, EffectiveFrom: openapi_types.Date{Time: in.EffectiveFrom}, SourceRef: in.SourceRef, Status: kapsorav1.MedicalReportRequirementStatus(in.Status), CreatedAt: in.CreatedAt, ActivatedAt: in.ActivatedAt, RowVersion: int(in.RowVersion)}
	if in.EffectiveTo != nil {
		out.EffectiveTo = &openapi_types.Date{Time: *in.EffectiveTo}
	}
	return out
}

func (h *Handler) ListMedicalReportRequirements(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.reportRequirementError(w, r, identity.ErrUnauthenticated)
		return
	}
	var fields []domain.FieldError
	programID := queryUUID(r, "programId", &fields)
	serviceID := queryUUID(r, "serviceDefinitionId", &fields)
	if len(fields) > 0 {
		writeValidation(w, r, fields)
		return
	}
	rows, err := h.svc.ListReportRequirements(r.Context(), rc, programID, serviceID, r.URL.Query().Get("includeInactive") == "true")
	if err != nil {
		h.reportRequirementError(w, r, err)
		return
	}
	items := make([]kapsorav1.MedicalReportRequirement, 0, len(rows))
	for _, row := range rows {
		items = append(items, reportRequirementWire(row))
	}
	writeJSON(w, 200, kapsorav1.MedicalReportRequirementPage{Items: items})
}

func (h *Handler) CreateMedicalReportRequirement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.reportRequirementError(w, r, identity.ErrUnauthenticated)
		return
	}
	var body kapsorav1.CreateMedicalReportRequirement
	if !decodeJSON(w, r, &body) {
		return
	}
	row, err := h.svc.CreateReportRequirement(r.Context(), rc, application.ReportRequirement{ProgramID: body.ProgramId, ServiceDefinitionID: body.ServiceDefinitionId, SupersedesRequirementID: body.SupersedesRequirementId, SchemaVersion: body.SchemaVersion, Required: body.Required, ReportType: body.ReportType, ReportSubtype: body.ReportSubtype, EffectiveFrom: body.EffectiveFrom.Time, EffectiveTo: timePtr(body.EffectiveTo), SourceRef: body.SourceRef})
	if err != nil {
		h.reportRequirementError(w, r, err)
		return
	}
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(row.RowVersion, 10)))
	writeJSON(w, 201, reportRequirementWire(row))
}

func (h *Handler) ActivateMedicalReportRequirement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.reportRequirementError(w, r, identity.ErrUnauthenticated)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, r, 404, "health/report-requirement-not-found", "NOT_FOUND", "Gereklilik bulunamadı", "")
		return
	}
	match := strings.TrimSpace(r.Header.Get("If-Match"))
	if len(match) < 3 || match[0] != '"' || match[len(match)-1] != '"' {
		problem(w, r, 428, "health/report-requirement-precondition", "PRECONDITION_REQUIRED", "If-Match gerekli", "")
		return
	}
	expected, err := strconv.ParseInt(match[1:len(match)-1], 10, 64)
	if err != nil || expected < 1 {
		problem(w, r, 400, "health/report-requirement-etag", "INVALID_ETAG", "If-Match geçersiz", "")
		return
	}
	row, err := h.svc.ActivateReportRequirement(r.Context(), rc, id, expected)
	if err != nil {
		h.reportRequirementError(w, r, err)
		return
	}
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(row.RowVersion, 10)))
	writeJSON(w, 200, reportRequirementWire(row))
}

func (h *Handler) ListRequiredMedicalReportCandidates(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := h.require(w, r, PermissionCaseRead)
	if !ok {
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	var fields []domain.FieldError
	programID := queryUUID(r, "programId", &fields)
	personID := queryUUID(r, "personId", &fields)
	serviceID := queryUUID(r, "serviceDefinitionId", &fields)
	caseID := queryUUID(r, "caseId", &fields)
	providerID := queryUUID(r, "providerOrganizationId", &fields)
	day := queryDate(r, "serviceDate", &fields)
	if programID == nil || personID == nil || serviceID == nil || day == nil {
		fields = append(fields, domain.FieldError{Field: "required", Code: "REQUIRED", Message: "programId, personId, serviceDefinitionId ve serviceDate gerekli"})
	}
	if len(fields) > 0 {
		writeValidation(w, r, fields)
		return
	}
	rows, err := h.svc.ListRequiredReportCandidates(r.Context(), rc, application.RequiredReportRequest{TenantID: rc.TenantID, ProgramID: *programID, PersonID: *personID, ServiceDefinitionID: *serviceID, ServiceDate: *day, CaseID: caseID, ProviderOrganizationID: providerID}, access)
	if err != nil {
		h.reportRequirementError(w, r, err)
		return
	}
	items := make([]kapsorav1.RequiredMedicalReportCandidate, 0, len(rows))
	for _, row := range rows {
		items = append(items, kapsorav1.RequiredMedicalReportCandidate{Id: row.ID, Reference: row.Reference, VersionNo: row.VersionNo, ValidFrom: openapi_types.Date{Time: row.ValidFrom}, ValidTo: openapi_types.Date{Time: row.ValidTo}})
	}
	writeJSON(w, 200, kapsorav1.RequiredMedicalReportCandidatePage{Items: items})
}
