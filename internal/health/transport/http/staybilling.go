package healthhttp

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	kapsorav1 "github.com/celikbros/kapsora/api/generated/kapsorav1"
	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func (h *Handler) StayQuantityProfileRoutes(r chi.Router, commandMiddleware func(http.Handler) http.Handler) {
	r.Get("/stay-quantity-profiles", h.ListStayQuantityProfiles)
	r.With(wrap(commandMiddleware)).Post("/stay-quantity-profiles", h.CreateStayQuantityProfile)
	r.Get("/stay-quantity-profiles/{id}", h.GetStayQuantityProfile)
	r.With(wrap(commandMiddleware)).Post("/stay-quantity-profiles/{id}/publish", h.PublishStayQuantityProfile)
}

func (h *Handler) StayQuantityProfileStoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.stayBillingError(w, r, identity.ErrUnauthenticated)
		return true
	}
	if err := h.svc.ValidateReportDetailSchemaReplay(r.Context(), rc); err != nil {
		h.stayBillingError(w, r, err)
		return true
	}
	return false
}

func (h *Handler) StayBillableServiceRoutes(r chi.Router, commandMiddleware func(http.Handler) http.Handler) {
	r.Get("/{stayId}/billable-services", h.GetStayBillableServices)
	r.Get("/{stayId}/quantity-profile-choices", h.GetStayQuantityProfileChoices)
	r.With(wrap(commandMiddleware)).Put("/{stayId}/billable-services", h.PutStayBillableServices)
}

func (h *Handler) GetStayQuantityProfileChoices(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionCaseRead)
	if !ok {
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	id, ok := h.pathUUID(w, r, "stayId", application.ErrStayNotFound)
	if !ok {
		return
	}
	var day *time.Time
	if raw := r.URL.Query().Get("serviceDate"); raw != "" {
		parsed, err := time.Parse("2006-01-02", raw)
		if err != nil || parsed.Format("2006-01-02") != raw {
			h.stayBillingError(w, r, application.ErrStayBillableServicesInvalid)
			return
		}
		day = &parsed
	}
	rows, err := h.svc.StayQuantityProfileChoices(r.Context(), rc, id, day, access)
	if err != nil {
		h.stayBillingError(w, r, err)
		return
	}
	out := kapsorav1.StayQuantityProfileChoicePage{Items: make([]kapsorav1.StayQuantityProfileChoice, 0, len(rows))}
	for _, v := range rows {
		wire := kapsorav1.StayQuantityProfileChoice{ServiceDefinitionId: v.ServiceDefinitionID,
			ProfileId: v.ProfileID, ProfileVersionNo: v.ProfileVersionNo, ServiceCode: v.ServiceCode,
			ServiceName: v.ServiceName, UnitType: v.UnitType, Basis: kapsorav1.StayQuantityProfileChoiceBasis(v.Basis),
			TenantZone: v.TenantZone, EffectiveFrom: openapi_types.Date{Time: v.EffectiveFrom}}
		if v.EffectiveTo != nil {
			wire.EffectiveTo = &openapi_types.Date{Time: *v.EffectiveTo}
		}
		out.Items = append(out.Items, wire)
	}
	writeJSON(w, 200, out)
}

func (h *Handler) StayBillableServiceStoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.stayBillingError(w, r, identity.ErrUnauthenticated)
		return true
	}
	id, err := uuid.Parse(chi.URLParam(r, "stayId"))
	if err != nil {
		h.stayBillingError(w, r, application.ErrStayNotFound)
		return true
	}
	if err := h.svc.ValidateStayBillableServiceReplay(r.Context(), rc, id); err != nil {
		h.stayBillingError(w, r, err)
		return true
	}
	return false
}

func (h *Handler) stayBillingError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		problem(w, r, 401, "health/unauthenticated", "UNAUTHENTICATED", "Oturum gerekli", "")
	case errors.Is(err, identity.ErrStepUpRequired):
		problem(w, r, 403, "health/step-up", "STEP_UP_REQUIRED", "Ek doğrulama gerekli", "")
	case errors.Is(err, identity.ErrPermissionDenied), errors.Is(err, application.ErrProviderScope):
		problem(w, r, 403, "health/permission", "PERMISSION_DENIED", "Yetki yok", "")
	case errors.Is(err, application.ErrStayNotFound), errors.Is(err, application.ErrStayQuantityProfileNotFound):
		problem(w, r, 404, "health/not-found", "NOT_FOUND", "Kayıt bulunamadı", "")
	case errors.Is(err, application.ErrVersionMismatch), errors.Is(err, application.ErrStayQuantityProfileStale):
		problem(w, r, 412, "health/stale", "ETAG_MISMATCH", "Kayıt değişti", "")
	case errors.Is(err, application.ErrStayBillableServicesInvalid), errors.Is(err, application.ErrStayQuantityProfileInvalid):
		problem(w, r, 422, "health/stay-billing-invalid", "STAY_BILLING_INVALID", "Yatış faturalama verisi geçersiz", "")
	case errors.Is(err, application.ErrStayTransitionInvalid):
		problem(w, r, 409, "health/stay-transition", "STAY_TRANSITION_INVALID", "Yatış bu durumda düzenlenemez", "")
	default:
		h.writeError(w, r, err)
	}
}

func stayQuantityProfileWire(v application.StayQuantityProfile) kapsorav1.StayQuantityProfile {
	out := kapsorav1.StayQuantityProfile{Id: v.ID, ProgramId: v.ProgramID, ServiceDefinitionId: v.ServiceDefinitionID,
		Basis: kapsorav1.StayQuantityProfileBasis(v.Basis), TenantZone: v.TenantZone, SourceReference: v.SourceReference,
		EffectiveFrom: openapi_types.Date{Time: v.EffectiveFrom}, Status: kapsorav1.StayQuantityProfileStatus(v.Status),
		VersionNo: v.VersionNo, RowVersion: int(v.RowVersion), CreatedAt: v.CreatedAt, SupersedesProfileId: v.SupersedesProfileID,
		PublishedAt: v.PublishedAt, PublishedBy: v.PublishedBy}
	out.CreatedBy = &v.CreatedBy
	if v.EffectiveTo != nil {
		out.EffectiveTo = &openapi_types.Date{Time: *v.EffectiveTo}
	}
	return out
}

func (h *Handler) ListStayQuantityProfiles(w http.ResponseWriter, r *http.Request) {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.stayBillingError(w, r, identity.ErrUnauthenticated)
		return
	}
	var program, service *uuid.UUID
	if raw := r.URL.Query().Get("programId"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			h.stayBillingError(w, r, application.ErrStayQuantityProfileInvalid)
			return
		}
		program = &id
	}
	if raw := r.URL.Query().Get("serviceDefinitionId"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			h.stayBillingError(w, r, application.ErrStayQuantityProfileInvalid)
			return
		}
		service = &id
	}
	rows, err := h.svc.ListStayQuantityProfiles(r.Context(), rc, program, service)
	if err != nil {
		h.stayBillingError(w, r, err)
		return
	}
	out := kapsorav1.StayQuantityProfilePage{Items: make([]kapsorav1.StayQuantityProfile, 0, len(rows))}
	for _, row := range rows {
		out.Items = append(out.Items, stayQuantityProfileWire(row))
	}
	writeJSON(w, 200, out)
}

func (h *Handler) GetStayQuantityProfile(w http.ResponseWriter, r *http.Request) {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.stayBillingError(w, r, identity.ErrUnauthenticated)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		h.stayBillingError(w, r, application.ErrStayQuantityProfileNotFound)
		return
	}
	row, err := h.svc.GetStayQuantityProfile(r.Context(), rc, id)
	if err != nil {
		h.stayBillingError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(row.RowVersion))
	writeJSON(w, 200, stayQuantityProfileWire(row))
}

func (h *Handler) CreateStayQuantityProfile(w http.ResponseWriter, r *http.Request) {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.stayBillingError(w, r, identity.ErrUnauthenticated)
		return
	}
	var body kapsorav1.CreateStayQuantityProfile
	if !decodeJSON(w, r, &body) {
		return
	}
	var to *time.Time
	if body.EffectiveTo != nil {
		to = &body.EffectiveTo.Time
	}
	row, err := h.svc.CreateStayQuantityProfile(r.Context(), rc, application.CreateStayQuantityProfileInput{
		ProgramID: body.ProgramId, ServiceDefinitionID: body.ServiceDefinitionId, SupersedesProfileID: body.SupersedesProfileId,
		Basis: string(body.Basis), TenantZone: body.TenantZone, SourceReference: body.SourceReference,
		EffectiveFrom: body.EffectiveFrom.Time, EffectiveTo: to})
	if err != nil {
		h.stayBillingError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(row.RowVersion))
	writeJSON(w, 201, stayQuantityProfileWire(row))
}

func (h *Handler) PublishStayQuantityProfile(w http.ResponseWriter, r *http.Request) {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.stayBillingError(w, r, identity.ErrUnauthenticated)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		h.stayBillingError(w, r, application.ErrStayQuantityProfileNotFound)
		return
	}
	expected, ok := requireIfMatch(w, r)
	if !ok {
		return
	}
	row, err := h.svc.PublishStayQuantityProfile(r.Context(), rc, id, expected)
	if err != nil {
		h.stayBillingError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(row.RowVersion))
	writeJSON(w, 200, stayQuantityProfileWire(row))
}

func stayBillableWire(v application.StayBillableService) kapsorav1.StayBillableService {
	out := kapsorav1.StayBillableService{Id: v.ID, ServiceDefinitionId: v.ServiceDefinitionID,
		ProfileId: v.ProfileID, ProfileVersionNo: v.ProfileVersionNo, UnitType: v.UnitType,
		Basis: kapsorav1.StayBillableServiceBasis(v.Basis), TenantZone: v.TenantZone,
		BillingQuantity: v.BillingQuantity, EntitlementQuantity: v.EntitlementQuantity,
		AuthorizationId: v.AuthorizationID, State: kapsorav1.StayBillableServiceState(v.State),
		SourceRevision: int(v.SourceRevision), SourceHash: v.SourceHash, FrozenAt: v.FrozenAt}
	if v.StartDate != nil {
		out.StartDate = &openapi_types.Date{Time: *v.StartDate}
	}
	if v.EndDate != nil {
		out.EndDate = &openapi_types.Date{Time: *v.EndDate}
	}
	return out
}

func (h *Handler) GetStayBillableServices(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionCaseRead)
	if !ok {
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	id, ok := h.pathUUID(w, r, "stayId", application.ErrStayNotFound)
	if !ok {
		return
	}
	page, err := h.svc.GetStayBillableServices(r.Context(), rc, id, access)
	if err != nil {
		h.stayBillingError(w, r, err)
		return
	}
	out := kapsorav1.StayBillableServicePage{Items: make([]kapsorav1.StayBillableService, 0, len(page.Items)), StayRowVersion: int(page.StayRowVersion)}
	for _, v := range page.Items {
		out.Items = append(out.Items, stayBillableWire(v))
	}
	w.Header().Set("ETag", etag(page.StayRowVersion))
	writeJSON(w, 200, out)
}

func (h *Handler) PutStayBillableServices(w http.ResponseWriter, r *http.Request) {
	rc, id, expected, ok := h.stayCommand(w, r)
	if !ok {
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	var body kapsorav1.PutStayBillableServices
	if !decodeJSON(w, r, &body) {
		return
	}
	in := make([]application.StayBillableServiceInput, 0, len(body.Items))
	for _, item := range body.Items {
		v := application.StayBillableServiceInput{ServiceDefinitionID: item.ServiceDefinitionId,
			ExplicitQuantity: item.ExplicitQuantity, AuthorizationID: item.AuthorizationId}
		if item.StartDate != nil {
			x := item.StartDate.Format("2006-01-02")
			v.StartDate = &x
		}
		if item.EndDate != nil {
			x := item.EndDate.Format("2006-01-02")
			v.EndDate = &x
		}
		in = append(in, v)
	}
	page, err := h.svc.PutStayBillableServices(r.Context(), rc, id, expected, in, access)
	if err != nil {
		h.stayBillingError(w, r, err)
		return
	}
	out := kapsorav1.StayBillableServicePage{Items: make([]kapsorav1.StayBillableService, 0, len(page.Items)), StayRowVersion: int(page.StayRowVersion)}
	for _, v := range page.Items {
		out.Items = append(out.Items, stayBillableWire(v))
	}
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(page.StayRowVersion, 10)))
	writeJSON(w, 200, out)
}
