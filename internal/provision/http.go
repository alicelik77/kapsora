package provision

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	authapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

type Denier interface {
	Deny(http.ResponseWriter, *http.Request, error, string)
}
type Handler struct {
	Service                    *Service
	Denier                     Denier
	GenerateMiddleware         func(http.Handler) http.Handler
	SignatureMiddleware        func(http.Handler) http.Handler
	TemplateCreateMiddleware   func(http.Handler) http.Handler
	TemplateActivateMiddleware func(http.Handler) http.Handler
}

// Routes mounts below /authorizations. POST generation requires If-Match and
// permission provenance; read routes reuse authorization's own scoped Get.
func (h Handler) Routes(r chi.Router) {
	r.Get("/{authorizationId}/provisions", h.list)
	r.With(provisionWrap(h.GenerateMiddleware)).Post("/{authorizationId}/provisions", h.generate)
	r.Get("/{authorizationId}/provisions/{revision}", h.get)
	r.Get("/{authorizationId}/provisions/{revision}/download", h.download)
	r.With(provisionWrap(h.SignatureMiddleware)).Post("/{authorizationId}/provisions/{revision}/signatures", h.signature)
}
func provisionWrap(m func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	if m == nil {
		return func(h http.Handler) http.Handler { return h }
	}
	return m
}
func (h Handler) require(w http.ResponseWriter, r *http.Request, write bool) (identity.RequestContext, bool) {
	permissions := []string{authapp.PermissionManage, authapp.PermissionRequestRead, authapp.PermissionRecord}
	if write {
		permissions = []string{authapp.PermissionManage, PermissionGenerate, PermissionSign}
	}
	for _, p := range permissions {
		rc, err := identity.Require(r.Context(), p)
		if err == nil {
			return rc, true
		}
	}
	h.Denier.Deny(w, r, identity.ErrPermissionDenied, permissions[0])
	return identity.RequestContext{}, false
}
func (h Handler) requireOperation(w http.ResponseWriter, r *http.Request, permission string) (identity.RequestContext, bool) {
	for _, candidate := range []string{authapp.PermissionManage, permission} {
		rc, err := identity.Require(r.Context(), candidate)
		if err == nil {
			return rc, true
		}
	}
	h.Denier.Deny(w, r, identity.ErrPermissionDenied, permission)
	return identity.RequestContext{}, false
}
func (h Handler) params(w http.ResponseWriter, r *http.Request) (uuid.UUID, int, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "authorizationId"))
	if err != nil {
		h.problem(w, r, http.StatusNotFound, "PROVISION_NOT_FOUND", "")
		return uuid.Nil, 0, false
	}
	rev := 0
	if raw := chi.URLParam(r, "revision"); raw != "" {
		rev, err = strconv.Atoi(raw)
		if err != nil || rev < 1 {
			h.problem(w, r, http.StatusNotFound, "PROVISION_NOT_FOUND", "")
			return uuid.Nil, 0, false
		}
	}
	return id, rev, true
}
func (h Handler) problem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	httpx.WriteProblem(w, r, httpx.Problem{Type: httpx.ProblemTypeBase + "provision/" + strings.ToLower(code), Title: code, Status: status, Code: code, Detail: detail})
}
func (h Handler) failure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, authapp.ErrAuthorizationNotFound):
		h.problem(w, r, 404, "PROVISION_NOT_FOUND", "")
	case errors.Is(err, ErrStale):
		h.problem(w, r, 412, "ETAG_MISMATCH", "Yetki kaydı değişti")
	case errors.Is(err, ErrDischargeRequired):
		h.problem(w, r, 409, "PROVISION_DISCHARGE_REQUIRED", "Taburcu bilgisi tamamlanmalı")
	case errors.Is(err, ErrSignatureDocument):
		h.problem(w, r, 422, "PROVISION_SIGNATURE_EVIDENCE_INVALID", "")
	case errors.Is(err, ErrSignatureExists):
		h.problem(w, r, 409, "PROVISION_SIGNATURE_EXISTS", "")
	case errors.Is(err, identity.ErrPermissionDenied):
		h.Denier.Deny(w, r, err, authapp.PermissionManage)
	default:
		h.problem(w, r, 500, "PROVISION_INTERNAL_ERROR", "")
	}
}
func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func (h Handler) list(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, false)
	if !ok {
		return
	}
	id, _, ok := h.params(w, r)
	if !ok {
		return
	}
	a, err := h.Service.List(r.Context(), rc, id)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	write(w, 200, map[string]any{"items": a})
}
func (h Handler) get(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, false)
	if !ok {
		return
	}
	id, rev, ok := h.params(w, r)
	if !ok {
		return
	}
	a, err := h.Service.Get(r.Context(), rc, id, rev)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	write(w, 200, a)
}
func (h Handler) generate(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.requireOperation(w, r, PermissionGenerate)
	if !ok {
		return
	}
	id, _, ok := h.params(w, r)
	if !ok {
		return
	}
	raw := strings.Trim(strings.TrimSpace(r.Header.Get("If-Match")), `"`)
	version, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || version < 1 {
		h.problem(w, r, 428, "IF_MATCH_REQUIRED", "")
		return
	}
	a, err := h.Service.Generate(r.Context(), rc, id, version)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	w.Header().Set("Location", fmt.Sprintf("%s/%d", strings.TrimSuffix(r.URL.Path, "/"), a.Revision))
	write(w, 201, a)
}
func (h Handler) download(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, false)
	if !ok {
		return
	}
	id, rev, ok := h.params(w, r)
	if !ok {
		return
	}
	body, a, err := h.Service.Download(r.Context(), rc, id, rev)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	defer func() { _ = body.Close() }()
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="provizyon-%s-r%d.pdf"`, id, rev))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", `"`+a.ContentSHA256+`"`)
	_, _ = io.Copy(w, body)
}
func (h Handler) signature(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.requireOperation(w, r, PermissionSign)
	if !ok {
		return
	}
	id, rev, ok := h.params(w, r)
	if !ok {
		return
	}
	var body struct {
		RecipientName    string          `json:"recipientName"`
		CollectedAt      json.RawMessage `json:"collectedAt"`
		SignedDocumentID *uuid.UUID      `json:"signedDocumentId"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		h.problem(w, r, 400, "INVALID_REQUEST_BODY", "")
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		h.problem(w, r, 400, "INVALID_REQUEST_BODY", "")
		return
	}
	var collectedAt *time.Time
	if body.CollectedAt != nil {
		if bytes.Equal(bytes.TrimSpace(body.CollectedAt), []byte("null")) {
			h.problem(w, r, 400, "INVALID_REQUEST_BODY", "collectedAt cannot be null")
			return
		}
		var parsed time.Time
		if err := json.Unmarshal(body.CollectedAt, &parsed); err != nil {
			h.problem(w, r, 400, "INVALID_REQUEST_BODY", "collectedAt must be a timestamp")
			return
		}
		collectedAt = &parsed
	}
	sig, err := h.Service.RecordSignature(r.Context(), rc, id, rev, body.RecipientName, collectedAt, body.SignedDocumentID)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	write(w, 201, sig)
}
