package fiscalhttp

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/intake"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

type MailboxHandler struct {
	service        *application.MailboxService
	denier         Denier
	demoEnabled    bool
	sla            *MockSLAHandler
	advanceClockMW func(http.Handler) http.Handler
}

func (h *MailboxHandler) AttachSLA(sla *MockSLAHandler, mw func(http.Handler) http.Handler) {
	h.sla = sla
	h.advanceClockMW = mw
}

func NewMailboxHandler(s *application.MailboxService, d Denier, demoEnabled bool) *MailboxHandler {
	return &MailboxHandler{service: s, denier: d, demoEnabled: demoEnabled}
}

type mailboxDTO struct {
	ID                     uuid.UUID `json:"id"`
	ProviderOrganizationID uuid.UUID `json:"providerOrganizationId"`
	FixtureSet             string    `json:"fixtureSet"`
	FixtureVersion         int       `json:"fixtureVersion"`
	Enabled                bool      `json:"enabled"`
	CommittedSequence      int       `json:"committedSequence"`
	RowVersion             int64     `json:"rowVersion"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

func mailboxView(b application.Mailbox) mailboxDTO {
	return mailboxDTO{b.ID, b.ProviderOrganizationID, b.FixtureSet, b.FixtureVersion, b.Enabled, b.CommittedSequence, b.RowVersion, b.CreatedAt, b.UpdatedAt}
}

type entryDTO struct {
	ID                  uuid.UUID  `json:"id"`
	MailboxID           uuid.UUID  `json:"mailboxId"`
	EnvelopeID          uuid.UUID  `json:"envelopeId"`
	DocumentID          uuid.UUID  `json:"documentId"`
	XMLUUID             uuid.UUID  `json:"xmlUuid"`
	Sequence            int        `json:"sequence"`
	SHA256              string     `json:"sha256"`
	FixtureKey          string     `json:"fixtureKey"`
	Outcome             string     `json:"outcome"`
	AttemptCount        int        `json:"attemptCount"`
	SafeErrorCode       string     `json:"safeErrorCode,omitempty"`
	SyntheticReceivedAt time.Time  `json:"syntheticReceivedAt"`
	NextEligibleAt      *time.Time `json:"nextEligibleAt"`
	InboxID             *uuid.UUID `json:"inboxId"`
}

func entryView(e application.MailboxEntry) entryDTO {
	return entryDTO{ID: e.ID, MailboxID: e.MailboxID, EnvelopeID: e.EnvelopeID, DocumentID: e.DocumentID, XMLUUID: e.ETTN, Sequence: e.Sequence, SHA256: e.SHA256, FixtureKey: e.FixtureKey, Outcome: e.Outcome, AttemptCount: e.AttemptCount, SafeErrorCode: e.SafeErrorCode, SyntheticReceivedAt: e.SyntheticReceivedAt, NextEligibleAt: e.NextEligibleAt, InboxID: e.InboxID}
}

type runDTO struct {
	ID               uuid.UUID  `json:"id"`
	MailboxID        uuid.UUID  `json:"mailboxId"`
	MailboxVersion   int64      `json:"mailboxVersion"`
	PageSize         int        `json:"pageSize"`
	StartingSequence int        `json:"startingSequence"`
	EndingSequence   *int       `json:"endingSequence"`
	Status           string     `json:"status"`
	SafeErrorCode    string     `json:"safeErrorCode,omitempty"`
	LeaseExpiresAt   time.Time  `json:"leaseExpiresAt"`
	CreatedAt        time.Time  `json:"createdAt"`
	FinishedAt       *time.Time `json:"finishedAt"`
}

func runView(r application.MailboxRun) runDTO {
	return runDTO{ID: r.ID, MailboxID: r.MailboxID, MailboxVersion: r.MailboxVersion, PageSize: r.PageSize, StartingSequence: r.StartingSequence, EndingSequence: r.EndingSequence, Status: r.Status, SafeErrorCode: r.SafeErrorCode, LeaseExpiresAt: r.LeaseExpiresAt, CreatedAt: r.CreatedAt, FinishedAt: r.FinishedAt}
}

type eventDTO struct {
	ID                  uuid.UUID  `json:"id"`
	EntryID             *uuid.UUID `json:"entryId,omitempty"`
	EnvelopeID          *uuid.UUID `json:"envelopeId,omitempty"`
	RunID               *uuid.UUID `json:"runId,omitempty"`
	Action              string     `json:"action"`
	PriorState          string     `json:"priorState,omitempty"`
	NewState            string     `json:"newState,omitempty"`
	FixtureSet          string     `json:"fixtureSet"`
	FixtureVersion      int        `json:"fixtureVersion"`
	SHA256              string     `json:"sha256,omitempty"`
	AttemptNo           *int       `json:"attemptNo"`
	ActorID             uuid.UUID  `json:"actorId"`
	ObservedAt          time.Time  `json:"observedAt"`
	SyntheticReceivedAt *time.Time `json:"syntheticReceivedAt"`
}

func eventView(e application.MailboxEvent) eventDTO {
	return eventDTO{ID: e.ID, EntryID: e.EntryID, EnvelopeID: e.EnvelopeID, RunID: e.RunID, Action: e.Action, PriorState: e.PriorState, NewState: e.NewState, FixtureSet: e.FixtureSet, FixtureVersion: e.FixtureVersion, SHA256: e.SHA256, AttemptNo: e.AttemptNo, ActorID: e.ActorID, ObservedAt: e.ObservedAt, SyntheticReceivedAt: e.SyntheticReceivedAt}
}

func (h *MailboxHandler) Routes(r chi.Router, createMW, enrollMW, pollMW, retryMW func(http.Handler) http.Handler) {
	r.Get("/fiscal/mock-capability", h.Capability)
	r.Get("/fiscal/mock-fixtures/{fixtureKey}", h.Fixture)
	r.Route("/fiscal/mock-mailboxes", func(r chi.Router) {
		if h.sla != nil && h.advanceClockMW != nil {
			h.sla.MailboxRoutes(r, h.advanceClockMW)
		}
		r.Get("/", h.List)
		r.With(createMW).Post("/", h.Create)
		r.Get("/{mailboxId}", h.Get)
		r.Patch("/{mailboxId}", h.SetEnabled)
		r.With(enrollMW).Post("/{mailboxId}/entries", h.Enroll)
		r.With(pollMW).Post("/{mailboxId}/runs", h.Poll)
		r.With(retryMW).Post("/{mailboxId}/retry", h.Retry)
		r.Get("/{mailboxId}/history", h.History)
	})
}
func mockProblem(w http.ResponseWriter, r *http.Request, status int, code string) {
	httpx.WriteProblem(w, r, httpx.Problem{Type: httpx.ProblemTypeBase + "fiscal/mock/" + strings.ToLower(code), Status: status, Code: code, Title: code})
}
func (h *MailboxHandler) enabled(w http.ResponseWriter, r *http.Request) bool {
	if !h.demoEnabled || h.service == nil {
		mockProblem(w, r, 404, "FISCAL_MOCK_UNAVAILABLE")
		return false
	}
	return true
}
func (h *MailboxHandler) require(w http.ResponseWriter, r *http.Request) (identity.RequestContext, bool) {
	rc, e := identity.Require(r.Context(), application.PermissionMockManage)
	if e != nil {
		h.denier.Deny(w, r, e, application.PermissionMockManage)
		return rc, false
	}
	return rc, true
}
func (h *MailboxHandler) fail(w http.ResponseWriter, r *http.Request, e error) {
	switch {
	case errors.Is(e, application.ErrForbidden), errors.Is(e, identity.ErrPermissionDenied):
		h.denier.Deny(w, r, identity.ErrPermissionDenied, application.PermissionMockManage)
	case errors.Is(e, application.ErrMockMailbox), errors.Is(e, application.ErrSource):
		mockProblem(w, r, 404, "FISCAL_MOCK_NOT_FOUND")
	case errors.Is(e, application.ErrMockVersion):
		mockProblem(w, r, 412, "ETAG_MISMATCH")
	case errors.Is(e, application.ErrMockBusy):
		w.Header().Set("Retry-After", "2")
		mockProblem(w, r, 409, "FISCAL_MOCK_BUSY")
	case errors.Is(e, application.ErrMockBackoff):
		w.Header().Set("Retry-After", "2")
		mockProblem(w, r, 429, "FISCAL_MOCK_BACKOFF")
	case errors.Is(e, application.ErrMockConflict):
		mockProblem(w, r, 409, "FISCAL_MOCK_CONFLICT")
	case errors.Is(e, application.ErrMockLease):
		mockProblem(w, r, 409, "FISCAL_MOCK_LEASE_LOST")
	case errors.Is(e, mock.ErrUnavailable):
		w.Header().Set("Retry-After", "2")
		mockProblem(w, r, 503, "FISCAL_MOCK_TRANSPORT_UNAVAILABLE")
	case errors.Is(e, intake.ErrLimit):
		mockProblem(w, r, 413, "FISCAL_XML_LIMIT")
	case errors.Is(e, intake.ErrInvalidInvoice):
		mockProblem(w, r, 422, "FISCAL_MOCK_INVALID")
	case errors.Is(e, application.ErrInvalid), errors.Is(e, mock.ErrUnknownFixture):
		mockProblem(w, r, 422, "FISCAL_MOCK_INVALID")
	default:
		mockProblem(w, r, 500, "INTERNAL_ERROR")
	}
}
func mailboxID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, e := uuid.Parse(chi.URLParam(r, "mailboxId"))
	if e != nil || id == uuid.Nil {
		mockProblem(w, r, 400, "INVALID_MAILBOX_ID")
		return uuid.Nil, false
	}
	return id, true
}
func mailboxLimit(w http.ResponseWriter, r *http.Request, def, max int) (int, bool) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return def, true
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 1 || n > max {
		mockProblem(w, r, 400, "INVALID_LIMIT")
		return 0, false
	}
	return n, true
}
func (h *MailboxHandler) Capability(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	if h.service == nil {
		mockProblem(w, r, 404, "FISCAL_MOCK_UNAVAILABLE")
		return
	}
	if e := h.service.CheckCapabilityAccess(r.Context(), rc); e != nil {
		h.fail(w, r, e)
		return
	}
	fixtures := []any{}
	if h.demoEnabled {
		for _, key := range mock.Keys() {
			f, _, e := mock.Lookup(key)
			if e != nil {
				h.fail(w, r, e)
				return
			}
			fixtures = append(fixtures, struct {
				Key                 string    `json:"key"`
				SHA256              string    `json:"sha256"`
				XMLUUID             uuid.UUID `json:"xmlUuid"`
				SyntheticReceivedAt time.Time `json:"syntheticReceivedAt"`
			}{key, f.SHA256, f.ETTN, f.SyntheticReceivedAt})
		}
	}
	write(w, 200, struct {
		Enabled        bool   `json:"enabled"`
		FixtureSet     string `json:"fixtureSet"`
		FixtureVersion int    `json:"fixtureVersion"`
		Fixtures       []any  `json:"fixtures"`
	}{h.demoEnabled, mock.FixtureSet, mock.FixtureVersion, fixtures})
}
func (h *MailboxHandler) Fixture(w http.ResponseWriter, r *http.Request) {
	if !h.enabled(w, r) {
		return
	}
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	if e := h.service.CheckCapabilityAccess(r.Context(), rc); e != nil {
		h.fail(w, r, e)
		return
	}
	key := chi.URLParam(r, "fixtureKey")
	if len(key) > 64 {
		mockProblem(w, r, 404, "FISCAL_MOCK_NOT_FOUND")
		return
	}
	_, raw, e := mock.Lookup(key)
	if e != nil {
		mockProblem(w, r, 404, "FISCAL_MOCK_NOT_FOUND")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+key+".xml\"")
	w.WriteHeader(200)
	_, _ = w.Write(raw) //nolint:gosec // Lookup returns exact-hash checked, embedded fixture bytes from a fixed catalog key.
}
func (h *MailboxHandler) List(w http.ResponseWriter, r *http.Request) {
	if !h.enabled(w, r) {
		return
	}
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	limit, ok := mailboxLimit(w, r, 20, 50)
	if !ok {
		return
	}
	var provider *uuid.UUID
	if s := r.URL.Query().Get("providerOrganizationId"); s != "" {
		v, e := uuid.Parse(s)
		if e != nil || v == uuid.Nil {
			mockProblem(w, r, 400, "INVALID_PROVIDER")
			return
		}
		provider = &v
	}
	page, e := h.service.List(r.Context(), rc, provider, r.URL.Query().Get("cursor"), limit)
	if e != nil {
		h.fail(w, r, e)
		return
	}
	items := make([]mailboxDTO, 0, len(page.Items))
	for _, b := range page.Items {
		items = append(items, mailboxView(b))
	}
	write(w, 200, struct {
		Items      []mailboxDTO `json:"items"`
		NextCursor *string      `json:"nextCursor"`
	}{items, page.NextCursor})
}
func (h *MailboxHandler) Create(w http.ResponseWriter, r *http.Request) {
	if !h.enabled(w, r) {
		return
	}
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	var body struct {
		ProviderOrganizationID uuid.UUID `json:"providerOrganizationId"`
	}
	if !jsonBody(w, r, &body) {
		return
	}
	if body.ProviderOrganizationID == uuid.Nil {
		mockProblem(w, r, 422, "FISCAL_MOCK_INVALID")
		return
	}
	out, e := h.service.Create(r.Context(), rc, body.ProviderOrganizationID)
	if e != nil {
		h.fail(w, r, e)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	write(w, 201, mailboxView(out))
}
func (h *MailboxHandler) Get(w http.ResponseWriter, r *http.Request) {
	if !h.enabled(w, r) {
		return
	}
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := mailboxID(w, r)
	if !ok {
		return
	}
	out, e := h.service.Get(r.Context(), rc, id)
	if e != nil {
		h.fail(w, r, e)
		return
	}
	entries := make([]entryDTO, 0, len(out.Entries))
	for _, v := range out.Entries {
		entries = append(entries, entryView(v))
	}
	var run *runDTO
	if out.ActiveRun != nil {
		v := runView(*out.ActiveRun)
		run = &v
	}
	w.Header().Set("ETag", etag(out.Mailbox.RowVersion))
	write(w, 200, struct {
		Mailbox   mailboxDTO `json:"mailbox"`
		Entries   []entryDTO `json:"entries"`
		ActiveRun *runDTO    `json:"activeRun"`
	}{mailboxView(out.Mailbox), entries, run})
}
func (h *MailboxHandler) SetEnabled(w http.ResponseWriter, r *http.Request) {
	if !h.enabled(w, r) {
		return
	}
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := mailboxID(w, r)
	if !ok {
		return
	}
	version, ok := match(w, r)
	if !ok {
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !jsonBody(w, r, &body) {
		return
	}
	if body.Enabled == nil {
		mockProblem(w, r, 422, "FISCAL_MOCK_INVALID")
		return
	}
	out, e := h.service.SetEnabled(r.Context(), rc, id, version, *body.Enabled)
	if e != nil {
		h.fail(w, r, e)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	write(w, 200, mailboxView(out))
}
func (h *MailboxHandler) Enroll(w http.ResponseWriter, r *http.Request) {
	if !h.enabled(w, r) {
		return
	}
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := mailboxID(w, r)
	if !ok {
		return
	}
	version, ok := match(w, r)
	if !ok {
		return
	}
	var body struct {
		FixtureKey string    `json:"fixtureKey"`
		DocumentID uuid.UUID `json:"documentId"`
	}
	if !jsonBody(w, r, &body) {
		return
	}
	if body.DocumentID == uuid.Nil || len(body.FixtureKey) == 0 || len(body.FixtureKey) > 64 {
		mockProblem(w, r, 422, "FISCAL_MOCK_INVALID")
		return
	}
	entry, e := h.service.Enroll(r.Context(), rc, id, version, body.FixtureKey, body.DocumentID)
	if e != nil {
		h.fail(w, r, e)
		return
	}
	write(w, 200, entryView(entry))
}
func (h *MailboxHandler) run(w http.ResponseWriter, r *http.Request, retry bool) {
	if !h.enabled(w, r) {
		return
	}
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := mailboxID(w, r)
	if !ok {
		return
	}
	version, ok := match(w, r)
	if !ok {
		return
	}
	var body struct {
		PageSize int `json:"pageSize"`
	}
	if !jsonBody(w, r, &body) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	var out application.MailboxRun
	var e error
	if retry {
		out, e = h.service.Retry(r.Context(), rc, id, version, key, body.PageSize)
	} else {
		out, e = h.service.Poll(r.Context(), rc, id, version, key, body.PageSize)
	}
	if e != nil {
		h.fail(w, r, e)
		return
	}
	write(w, 200, runView(out))
}
func (h *MailboxHandler) Poll(w http.ResponseWriter, r *http.Request)  { h.run(w, r, false) }
func (h *MailboxHandler) Retry(w http.ResponseWriter, r *http.Request) { h.run(w, r, true) }
func (h *MailboxHandler) History(w http.ResponseWriter, r *http.Request) {
	if !h.enabled(w, r) {
		return
	}
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := mailboxID(w, r)
	if !ok {
		return
	}
	limit, ok := mailboxLimit(w, r, 25, 50)
	if !ok {
		return
	}
	page, e := h.service.History(r.Context(), rc, id, r.URL.Query().Get("cursor"), limit)
	if e != nil {
		h.fail(w, r, e)
		return
	}
	items := make([]eventDTO, 0, len(page.Items))
	for _, v := range page.Items {
		items = append(items, eventView(v))
	}
	write(w, 200, struct {
		Items      []eventDTO `json:"items"`
		NextCursor *string    `json:"nextCursor"`
	}{items, page.NextCursor})
}

func (h *MailboxHandler) stored(w http.ResponseWriter, r *http.Request, kind string) bool {
	if !h.enabled(w, r) {
		return true
	}
	rc, ok := h.require(w, r)
	if !ok {
		return true
	}
	var e error
	if kind == "create" {
		var b struct {
			ProviderOrganizationID uuid.UUID `json:"providerOrganizationId"`
		}
		if !jsonBody(w, r, &b) {
			return true
		}
		e = h.service.CheckStoredCreateAccess(r.Context(), rc, b.ProviderOrganizationID)
	} else {
		id, valid := mailboxID(w, r)
		if !valid {
			return true
		}
		var source *uuid.UUID
		var submittedSHA string
		if kind == "enroll" {
			var b struct {
				FixtureKey string    `json:"fixtureKey"`
				DocumentID uuid.UUID `json:"documentId"`
			}
			if !jsonBody(w, r, &b) {
				return true
			}
			source = &b.DocumentID
			fixture, _, lookupErr := mock.Lookup(b.FixtureKey)
			if lookupErr != nil {
				mockProblem(w, r, 404, "FISCAL_MOCK_NOT_FOUND")
				return true
			}
			submittedSHA = fixture.SHA256
		}
		e = h.service.CheckStoredResultAccess(r.Context(), rc, id, true, source, submittedSHA)
	}
	if e != nil {
		h.fail(w, r, e)
		return true
	}
	return false
}
func (h *MailboxHandler) StoredCreateResultGate(w http.ResponseWriter, r *http.Request) bool {
	return h.stored(w, r, "create")
}
func (h *MailboxHandler) StoredEnrollResultGate(w http.ResponseWriter, r *http.Request) bool {
	return h.stored(w, r, "enroll")
}
func (h *MailboxHandler) StoredPollResultGate(w http.ResponseWriter, r *http.Request) bool {
	return h.stored(w, r, "poll")
}
