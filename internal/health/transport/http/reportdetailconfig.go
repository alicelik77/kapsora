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
	"github.com/celikbros/kapsora/internal/identity"
)

// ReportDetailSchemaRoutes is mounted under /api/v1 by the integration router.
func (h *Handler) ReportDetailSchemaRoutes(r chi.Router, commandMiddleware func(http.Handler) http.Handler) {
	r.Get("/medical-report-detail-schemas", h.ListMedicalReportDetailSchemas)
	r.With(wrap(commandMiddleware)).Post("/medical-report-detail-schemas", h.CreateMedicalReportDetailSchema)
	r.With(wrap(commandMiddleware)).Post("/medical-report-detail-schemas/{id}/activate", h.ActivateMedicalReportDetailSchema)
}

func (h *Handler) ReportDetailSchemaStoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.reportDetailSchemaError(w, r, identity.ErrUnauthenticated)
		return true
	}
	if err := h.svc.ValidateReportDetailSchemaReplay(r.Context(), rc); err != nil {
		h.reportDetailSchemaError(w, r, err)
		return true
	}
	return false
}

func (h *Handler) reportDetailSchemaError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		problem(w, r, 401, "health/report-detail-schema-unauthenticated", "UNAUTHENTICATED", "Oturum gerekli", "")
	case errors.Is(err, identity.ErrStepUpRequired):
		problem(w, r, 403, "health/report-detail-schema-step-up", "STEP_UP_REQUIRED", "Ek doğrulama gerekli", "")
	case errors.Is(err, identity.ErrPermissionDenied):
		problem(w, r, 403, "health/report-detail-schema-permission", "PERMISSION_DENIED", "Yetki yok", "")
	case errors.Is(err, application.ErrReportDetailSchemaStale):
		problem(w, r, 412, "health/report-detail-schema-stale", "ETAG_MISMATCH", "Şema değişti veya etkinleştirilemez", "")
	case errors.Is(err, application.ErrReportDetailSchemaInvalid):
		problem(w, r, 422, "health/report-detail-schema-invalid", "REPORT_DETAIL_SCHEMA_INVALID", "Rapor ayrıntı şeması geçersiz", "")
	default:
		h.logger.Error("report detail schema failed", "error", err)
		problem(w, r, 500, "generic/internal-error", "INTERNAL_ERROR", "Beklenmeyen hata", "")
	}
}

func reportDetailSchemaWire(in application.ReportDetailSchema) kapsorav1.MedicalReportDetailSchema {
	out := kapsorav1.MedicalReportDetailSchema{
		Id: in.ID, ReportType: in.ReportType, ReportSubtype: in.ReportSubtype,
		SchemaVersion: in.Version, AllowedDetailKeys: make([]kapsorav1.MedicalReportDetailSchemaAllowedDetailKeys, 0, len(in.AllowedDetailKeys)),
		AllowedServiceDefinitionIds: in.AllowedServiceDefinitionIDs,
		PreparationTypes:            in.PreparationTypes, SourceRef: in.SourceRef,
		EffectiveFrom: openapi_types.Date{Time: in.EffectiveFrom}, Status: kapsorav1.MedicalReportDetailSchemaStatus(in.Status),
		CreatedAt: in.CreatedAt, ActivatedAt: in.ActivatedAt, RowVersion: in.RowVersion,
	}
	for _, key := range in.AllowedDetailKeys {
		out.AllowedDetailKeys = append(out.AllowedDetailKeys, kapsorav1.MedicalReportDetailSchemaAllowedDetailKeys(key))
	}
	return out
}

func (h *Handler) ListMedicalReportDetailSchemas(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.reportDetailSchemaError(w, r, identity.ErrUnauthenticated)
		return
	}
	var subtype *string
	if _, exists := r.URL.Query()["reportSubtype"]; exists {
		v := strings.TrimSpace(r.URL.Query().Get("reportSubtype"))
		subtype = &v
	}
	includeInactive := r.URL.Query().Get("includeInactive") == "true"
	rows, err := h.svc.ListReportDetailSchemas(r.Context(), rc, strings.TrimSpace(r.URL.Query().Get("reportType")), subtype, includeInactive)
	if err != nil {
		h.reportDetailSchemaError(w, r, err)
		return
	}
	items := make([]kapsorav1.MedicalReportDetailSchema, 0, len(rows))
	for _, row := range rows {
		items = append(items, reportDetailSchemaWire(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) CreateMedicalReportDetailSchema(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.reportDetailSchemaError(w, r, identity.ErrUnauthenticated)
		return
	}
	var body kapsorav1.CreateMedicalReportDetailSchema
	if !decodeJSON(w, r, &body) {
		return
	}
	keys := make([]string, 0, len(body.AllowedDetailKeys))
	for _, key := range body.AllowedDetailKeys {
		keys = append(keys, string(key))
	}
	row, err := h.svc.CreateReportDetailSchema(r.Context(), rc, application.ReportDetailSchema{
		ReportType: body.ReportType, ReportSubtype: body.ReportSubtype, Version: body.SchemaVersion,
		AllowedDetailKeys: keys, AllowedServiceDefinitionIDs: body.AllowedServiceDefinitionIds,
		PreparationTypes: body.PreparationTypes, SourceRef: body.SourceRef, EffectiveFrom: body.EffectiveFrom.Time,
	})
	if err != nil {
		h.reportDetailSchemaError(w, r, err)
		return
	}
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(row.RowVersion, 10)))
	writeJSON(w, http.StatusCreated, reportDetailSchemaWire(row))
}

func (h *Handler) ActivateMedicalReportDetailSchema(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.reportDetailSchemaError(w, r, identity.ErrUnauthenticated)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, r, 404, "health/report-detail-schema-not-found", "NOT_FOUND", "Şema bulunamadı", "")
		return
	}
	match := strings.TrimSpace(r.Header.Get("If-Match"))
	if len(match) < 3 || match[0] != '"' || match[len(match)-1] != '"' {
		problem(w, r, 428, "health/report-detail-schema-precondition", "PRECONDITION_REQUIRED", "If-Match gerekli", "")
		return
	}
	expected, err := strconv.ParseInt(match[1:len(match)-1], 10, 64)
	if err != nil || expected < 1 {
		problem(w, r, 400, "health/report-detail-schema-etag", "INVALID_ETAG", "If-Match geçersiz", "")
		return
	}
	row, err := h.svc.ActivateReportDetailSchema(r.Context(), rc, id, expected)
	if err != nil {
		h.reportDetailSchemaError(w, r, err)
		return
	}
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(row.RowVersion, 10)))
	writeJSON(w, http.StatusOK, reportDetailSchemaWire(row))
}
