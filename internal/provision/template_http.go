package provision

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

// TemplateRoutes mounts below /api/v1/programs, whose ID is the benefit program ID.
func (h Handler) TemplateRoutes(r chi.Router) {
	r.Get("/{programId}/provision-templates", h.listTemplates)
	r.With(provisionWrap(h.TemplateCreateMiddleware)).Post("/{programId}/provision-templates", h.createTemplate)
	r.With(provisionWrap(h.TemplateActivateMiddleware)).Post("/{programId}/provision-templates/{version}/activate", h.activateTemplate)
}

func (h Handler) templateContext(w http.ResponseWriter, r *http.Request) (identity.RequestContext, uuid.UUID, bool) {
	rc, err := identity.Require(r.Context(), "program.manage")
	if err != nil {
		h.Denier.Deny(w, r, err, "program.manage")
		return identity.RequestContext{}, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "programId"))
	if err != nil {
		h.problem(w, r, 404, "PROVISION_TEMPLATE_NOT_FOUND", "")
		return identity.RequestContext{}, uuid.Nil, false
	}
	return rc, id, true
}

func (h Handler) templateFailure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrTemplateNotFound):
		h.problem(w, r, 404, "PROVISION_TEMPLATE_NOT_FOUND", "")
	case errors.Is(err, ErrTemplateStale):
		h.problem(w, r, 412, "ETAG_MISMATCH", "")
	case errors.Is(err, ErrTemplateChecker):
		h.problem(w, r, 409, "CHECKER_REQUIRED", "")
	case errors.Is(err, ErrTemplateInvalid):
		h.problem(w, r, 422, "PROVISION_TEMPLATE_INVALID", "")
	case errors.Is(err, identity.ErrPermissionDenied), errors.Is(err, identity.ErrStepUpRequired), errors.Is(err, identity.ErrUnauthenticated):
		h.Denier.Deny(w, r, err, "program.manage")
	default:
		h.problem(w, r, 500, "PROVISION_INTERNAL_ERROR", "")
	}
}

func (h Handler) TemplateStoredResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, id, ok := h.templateContext(w, r)
	if !ok {
		return true
	}
	if err := h.Service.CheckTemplatePolicyAuthority(r.Context(), rc, id); err != nil {
		h.templateFailure(w, r, err)
		return true
	}
	return false
}

func (h Handler) listTemplates(w http.ResponseWriter, r *http.Request) {
	rc, id, ok := h.templateContext(w, r)
	if !ok {
		return
	}
	rows, err := h.Service.ListTemplatePolicies(r.Context(), rc, id)
	if err != nil {
		h.templateFailure(w, r, err)
		return
	}
	write(w, 200, map[string]any{"items": rows})
}
func (h Handler) createTemplate(w http.ResponseWriter, r *http.Request) {
	rc, id, ok := h.templateContext(w, r)
	if !ok {
		return
	}
	var body struct {
		EffectiveFrom     string `json:"effectiveFrom"`
		RequiresDischarge *bool  `json:"requiresDischarge"`
		SourceRef         string `json:"sourceRef"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		h.problem(w, r, 400, "INVALID_REQUEST_BODY", "")
		return
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		h.problem(w, r, 400, "INVALID_REQUEST_BODY", "")
		return
	}
	if body.RequiresDischarge == nil {
		h.problem(w, r, 422, "PROVISION_TEMPLATE_INVALID", "")
		return
	}
	day, err := time.Parse(time.DateOnly, strings.TrimSpace(body.EffectiveFrom))
	if err != nil {
		h.problem(w, r, 422, "PROVISION_TEMPLATE_INVALID", "")
		return
	}
	v, err := h.Service.CreateTemplatePolicy(r.Context(), rc, id, day, *body.RequiresDischarge, body.SourceRef)
	if err != nil {
		h.templateFailure(w, r, err)
		return
	}
	w.Header().Set("ETag", `"`+strconv.FormatInt(v.RowVersion, 10)+`"`)
	write(w, 201, v)
}
func (h Handler) activateTemplate(w http.ResponseWriter, r *http.Request) {
	rc, id, ok := h.templateContext(w, r)
	if !ok {
		return
	}
	version, err := strconv.Atoi(chi.URLParam(r, "version"))
	if err != nil || version < 1 {
		h.problem(w, r, 404, "PROVISION_TEMPLATE_NOT_FOUND", "")
		return
	}
	expected, err := strconv.ParseInt(strings.Trim(strings.TrimSpace(r.Header.Get("If-Match")), `"`), 10, 64)
	if err != nil || expected < 1 {
		h.problem(w, r, 428, "IF_MATCH_REQUIRED", "")
		return
	}
	v, err := h.Service.ActivateTemplatePolicy(r.Context(), rc, id, version, expected)
	if err != nil {
		h.templateFailure(w, r, err)
		return
	}
	w.Header().Set("ETag", `"`+strconv.FormatInt(v.RowVersion, 10)+`"`)
	write(w, 200, v)
}
