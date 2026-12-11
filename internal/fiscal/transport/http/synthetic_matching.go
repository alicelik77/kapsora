package fiscalhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/matching"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// SyntheticMatchHandler exposes only the catalogued simulation. It has no
// billing mutation port, user-supplied target truth, or arbitrary XML endpoint.
type SyntheticMatchHandler struct {
	service *application.SyntheticMatchService
	denier  Denier
	cursors *httpx.CursorCodec
}

func NewSyntheticMatchHandler(s *application.SyntheticMatchService, d Denier, cursors *httpx.CursorCodec) *SyntheticMatchHandler {
	return &SyntheticMatchHandler{service: s, denier: d, cursors: cursors}
}

type SyntheticMatchMiddlewares struct {
	Create, Enroll, Seal, Run func(http.Handler) http.Handler
}

func (h *SyntheticMatchHandler) Routes(r chi.Router, mw SyntheticMatchMiddlewares) {
	r.Get("/fiscal/mock-match-catalog", h.Catalog)
	r.Get("/fiscal/mock-match-fixtures/{scenarioKey}/{sequence}", h.Fixture)
	r.Route("/fiscal/mock-match-cohorts", func(r chi.Router) {
		r.Get("/", h.List)
		r.With(mw.Create).Post("/", h.Create)
		r.Get("/{cohortId}", h.Get)
		r.With(mw.Enroll).Post("/{cohortId}/sources", h.Enroll)
		r.With(mw.Seal).Post("/{cohortId}/seal", h.Seal)
		r.With(mw.Run).Post("/{cohortId}/runs", h.Run)
	})
	r.Get("/fiscal/mock-match-runs/{runId}", h.GetRun)
	r.Get("/fiscal/mock-match-runs/{runId}/traces", h.Traces)
}

func (h *SyntheticMatchHandler) require(w http.ResponseWriter, r *http.Request) (identity.RequestContext, bool) {
	rc, err := identity.Require(r.Context(), application.PermissionMockManage)
	if err != nil {
		h.denier.Deny(w, r, err, application.PermissionMockManage)
		return rc, false
	}
	if h.service == nil || h.cursors == nil {
		mockProblem(w, r, 404, "FISCAL_MATCH_UNAVAILABLE")
		return rc, false
	}
	return rc, true
}
func (h *SyntheticMatchHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, application.ErrSyntheticMatchUnavailable):
		mockProblem(w, r, 404, "FISCAL_MATCH_UNAVAILABLE")
	case errors.Is(err, application.ErrSyntheticMatchConflict):
		mockProblem(w, r, 409, "FISCAL_MATCH_CONFLICT")
	case errors.Is(err, application.ErrSyntheticMatchBusy):
		w.Header().Set("Retry-After", "300")
		mockProblem(w, r, 409, "FISCAL_MATCH_BUSY")
	case errors.Is(err, httpx.ErrInvalidCursor):
		mockProblem(w, r, 400, "CURSOR_INVALID")
	case errors.Is(err, matching.ErrSource):
		mockProblem(w, r, 422, "FISCAL_MATCH_INVALID")
	default:
		(&Handler{denier: h.denier}).fail(w, r, err, application.PermissionMatch)
	}
}
func syntheticMatchID(w http.ResponseWriter, r *http.Request, key string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, key))
	if err != nil || id == uuid.Nil {
		mockProblem(w, r, 400, "INVALID_MATCH_ID")
		return uuid.Nil, false
	}
	return id, true
}
func (h *SyntheticMatchHandler) Catalog(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	out, err := h.service.Catalog(r.Context(), rc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	write(w, 200, struct {
		Items []matching.ScenarioInfo `json:"items"`
	}{out})
}
func (h *SyntheticMatchHandler) Fixture(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	sequence, err := strconv.Atoi(chi.URLParam(r, "sequence"))
	if err != nil || sequence < 0 || sequence >= matching.CorpusSize {
		mockProblem(w, r, 400, "INVALID_SEQUENCE")
		return
	}
	f, err := h.service.Fixture(r.Context(), rc, chi.URLParam(r, "scenarioKey"), sequence)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("Content-Disposition", `attachment; filename="synthetic-match-`+strconv.Itoa(sequence)+`.xml"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Content-SHA256", f.SHA256)
	w.WriteHeader(200)
	_, _ = w.Write(f.XML)
}

type syntheticMatchCreate struct {
	ProviderOrganizationID uuid.UUID `json:"providerOrganizationId"`
	ScenarioKey            string    `json:"scenarioKey"`
}
type syntheticMatchEnroll struct {
	Sequence   int       `json:"sequence"`
	DocumentID uuid.UUID `json:"documentId"`
	InboxID    uuid.UUID `json:"inboxId"`
}

func writeMatchCohort(w http.ResponseWriter, status int, v application.SyntheticMatchCohort) {
	w.Header().Set("ETag", etag(v.RowVersion))
	write(w, status, v)
}
func (h *SyntheticMatchHandler) Create(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	var body syntheticMatchCreate
	if !jsonBody(w, r, &body) {
		return
	}
	out, err := h.service.Create(r.Context(), rc, body.ProviderOrganizationID, body.ScenarioKey)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeMatchCohort(w, 201, out)
}
func (h *SyntheticMatchHandler) Get(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := syntheticMatchID(w, r, "cohortId")
	if !ok {
		return
	}
	out, err := h.service.Get(r.Context(), rc, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeMatchCohort(w, 200, out)
}
func (h *SyntheticMatchHandler) Enroll(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := syntheticMatchID(w, r, "cohortId")
	if !ok {
		return
	}
	version, ok := match(w, r)
	if !ok {
		return
	}
	var body syntheticMatchEnroll
	if !jsonBody(w, r, &body) {
		return
	}
	out, err := h.service.Enroll(r.Context(), rc, id, version, body.Sequence, body.DocumentID, body.InboxID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeMatchCohort(w, 200, out)
}
func (h *SyntheticMatchHandler) Seal(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := syntheticMatchID(w, r, "cohortId")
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
	out, err := h.service.Seal(r.Context(), rc, id, version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeMatchCohort(w, 200, out)
}
func (h *SyntheticMatchHandler) Run(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := syntheticMatchID(w, r, "cohortId")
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
	out, err := h.service.Run(r.Context(), rc, id, version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	write(w, 200, out)
}
func (h *SyntheticMatchHandler) GetRun(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := syntheticMatchID(w, r, "runId")
	if !ok {
		return
	}
	out, err := h.service.GetRun(r.Context(), rc, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

type syntheticMatchCursor struct {
	Kind                 string `json:"kind"`
	Tenant, Actor, Scope uuid.UUID
	Filter               string    `json:"filter"`
	Limit                int       `json:"limit"`
	AfterID              uuid.UUID `json:"afterId"`
	AfterSequence        int       `json:"afterSequence"`
	ExpiresAt            int64     `json:"expiresAt"`
}

func (h *SyntheticMatchHandler) cursor(raw string, want syntheticMatchCursor) (syntheticMatchCursor, error) {
	if raw == "" {
		return want, nil
	}
	if len(raw) > 6000 {
		return want, httpx.ErrInvalidCursor
	}
	b, err := h.cursors.DecodeBound(raw)
	if err != nil {
		return want, err
	}
	var got syntheticMatchCursor
	if json.Unmarshal(b, &got) != nil || got.Kind != want.Kind || got.Tenant != want.Tenant || got.Actor != want.Actor || got.Scope != want.Scope || got.Filter != want.Filter || got.Limit != want.Limit || got.ExpiresAt <= time.Now().Unix() {
		return want, httpx.ErrInvalidCursor
	}
	if got.Kind == "synthetic-match-list-v1" && got.AfterID == uuid.Nil || got.Kind == "synthetic-match-traces-v1" && (got.AfterSequence < 0 || got.AfterSequence >= matching.CorpusSize) {
		return want, httpx.ErrInvalidCursor
	}
	return got, nil
}
func (h *SyntheticMatchHandler) encodeCursor(c syntheticMatchCursor) string {
	c.ExpiresAt = time.Now().Add(time.Hour).Unix()
	b, _ := json.Marshal(c)
	return h.cursors.EncodeBound(b)
}
func (h *SyntheticMatchHandler) List(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	provider, err := uuid.Parse(r.URL.Query().Get("providerOrganizationId"))
	if err != nil || provider == uuid.Nil {
		mockProblem(w, r, 400, "INVALID_PROVIDER_ID")
		return
	}
	limit, ok := mailboxLimit(w, r, 25, 50)
	if !ok {
		return
	}
	c, err := h.cursor(r.URL.Query().Get("cursor"), syntheticMatchCursor{Kind: "synthetic-match-list-v1", Tenant: rc.TenantID, Actor: rc.Principal.ActorID, Scope: provider, Limit: limit})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items, next, err := h.service.List(r.Context(), rc, provider, limit, c.AfterID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var nextCursor *string
	if next != nil {
		c.AfterID = *next
		v := h.encodeCursor(c)
		nextCursor = &v
	}
	write(w, 200, struct {
		Items      []application.SyntheticMatchCohort `json:"items"`
		NextCursor *string                            `json:"nextCursor"`
	}{items, nextCursor})
}
func (h *SyntheticMatchHandler) Traces(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	run, ok := syntheticMatchID(w, r, "runId")
	if !ok {
		return
	}
	limit, ok := mailboxLimit(w, r, 25, 100)
	if !ok {
		return
	}
	filter := r.URL.Query().Get("outcome")
	switch filter {
	case "", matching.Matched, matching.Ambiguous, matching.UnknownProvider, matching.Unmatched, matching.InvalidSource:
	default:
		mockProblem(w, r, 400, "INVALID_OUTCOME")
		return
	}
	c, err := h.cursor(r.URL.Query().Get("cursor"), syntheticMatchCursor{Kind: "synthetic-match-traces-v1", Tenant: rc.TenantID, Actor: rc.Principal.ActorID, Scope: run, Filter: filter, Limit: limit, AfterSequence: -1})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	page, err := h.service.Traces(r.Context(), rc, run, c.AfterSequence, limit, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var nextCursor *string
	if page.NextSequence != nil {
		c.AfterSequence = *page.NextSequence
		v := h.encodeCursor(c)
		nextCursor = &v
	}
	write(w, 200, struct {
		Items      []application.SyntheticMatchTrace `json:"items"`
		NextCursor *string                           `json:"nextCursor"`
	}{page.Items, nextCursor})
}
func (h *SyntheticMatchHandler) StoredResultGate(action string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		rc, ok := h.require(w, r)
		if !ok {
			return true
		}
		var err error
		if action == "create" {
			var body syntheticMatchCreate
			if !jsonBody(w, r, &body) {
				return true
			}
			err = h.service.CheckStoredCreateAccess(r.Context(), rc, body.ProviderOrganizationID, body.ScenarioKey)
		} else {
			id, ok := syntheticMatchID(w, r, "cohortId")
			if !ok {
				return true
			}
			if action == "enroll" {
				var body syntheticMatchEnroll
				if !jsonBody(w, r, &body) {
					return true
				}
				err = h.service.CheckStoredEnrollAccess(r.Context(), rc, id, body.Sequence, body.DocumentID, body.InboxID)
			} else {
				err = h.service.CheckStoredAccess(r.Context(), rc, id)
			}
		}
		if err != nil {
			h.fail(w, r, err)
			return true
		}
		return false
	}
}
