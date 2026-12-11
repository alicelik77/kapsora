package fiscalhttp

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/outbox"
)

type MockResponseHandler struct {
	service *application.MockResponseService
	denier  Denier
	enabled bool
}

func NewMockResponseHandler(s *application.MockResponseService, d Denier, enabled bool) *MockResponseHandler {
	return &MockResponseHandler{service: s, denier: d, enabled: enabled}
}

type MockResponseMiddlewares struct {
	Create, Edit, Submit, Return, Cancel, Approve, Retry func(http.Handler) http.Handler
}

type mockResponseDTO struct {
	ID                     uuid.UUID  `json:"id"`
	InboxID                uuid.UUID  `json:"inboxId"`
	MailboxID              uuid.UUID  `json:"mailboxId"`
	EntryID                uuid.UUID  `json:"entryId"`
	ProviderOrganizationID uuid.UUID  `json:"providerOrganizationId"`
	SourceSHA256           string     `json:"sourceSha256"`
	FixtureSet             string     `json:"fixtureSet"`
	FixtureVersion         int        `json:"fixtureVersion"`
	PolicyVersion          int        `json:"policyVersion"`
	Status                 string     `json:"status"`
	Decision               string     `json:"decision"`
	ReasonCode             string     `json:"reasonCode,omitempty"`
	ReasonText             string     `json:"reasonText,omitempty"`
	ContentRevision        int        `json:"contentRevision"`
	SubmittedRevision      *int       `json:"submittedRevision"`
	CreatorID              uuid.UUID  `json:"creatorId"`
	SubmitterID            *uuid.UUID `json:"submitterId"`
	CheckerID              *uuid.UUID `json:"checkerId"`
	ApprovedSHA256         string     `json:"approvedSha256,omitempty"`
	RowVersion             int64      `json:"rowVersion"`
	CreatedAt              time.Time  `json:"createdAt"`
	UpdatedAt              time.Time  `json:"updatedAt"`
	ReceiptID              *uuid.UUID `json:"receiptId"`
	AcknowledgedAt         *time.Time `json:"acknowledgedAt"`
	AttemptCount           int        `json:"attemptCount"`
	NextEligibleAt         *time.Time `json:"nextEligibleAt"`
	SafeErrorCode          string     `json:"safeErrorCode,omitempty"`
}

func responseView(r application.MockResponse) mockResponseDTO {
	return mockResponseDTO{ID: r.ID, InboxID: r.InboxID, MailboxID: r.MailboxID, EntryID: r.EntryID, ProviderOrganizationID: r.ProviderOrganizationID, SourceSHA256: r.SourceSHA256, FixtureSet: r.FixtureSet, FixtureVersion: r.FixtureVersion, PolicyVersion: r.PolicyVersion, Status: r.Status, Decision: r.Decision, ReasonCode: r.ReasonCode, ReasonText: r.ReasonText, ContentRevision: r.ContentRevision, SubmittedRevision: r.SubmittedRevision, CreatorID: r.CreatorID, SubmitterID: r.SubmitterID, CheckerID: r.CheckerID, ApprovedSHA256: r.ApprovedSHA256, RowVersion: r.RowVersion, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ReceiptID: r.ReceiptID, AcknowledgedAt: r.AcknowledgedAt, AttemptCount: r.AttemptCount, NextEligibleAt: r.NextEligibleAt, SafeErrorCode: r.SafeErrorCode}
}

type mockResponseEventDTO struct {
	ID              uuid.UUID  `json:"id"`
	Action          string     `json:"action"`
	PriorStatus     string     `json:"priorStatus,omitempty"`
	NewStatus       string     `json:"newStatus"`
	SafeCode        string     `json:"safeCode,omitempty"`
	ContentRevision int        `json:"contentRevision"`
	ActorID         uuid.UUID  `json:"actorId"`
	OccurredAt      time.Time  `json:"occurredAt"`
	ReceiptID       *uuid.UUID `json:"receiptId"`
}

func responseEventView(v application.MockResponseEvent) mockResponseEventDTO {
	return mockResponseEventDTO{v.ID, v.Action, v.PriorStatus, v.NewStatus, v.SafeCode, v.ContentRevision, v.ActorID, v.OccurredAt, v.ReceiptID}
}

func (h *MockResponseHandler) InboxRoutes(r chi.Router, mw MockResponseMiddlewares) {
	r.Get("/{inboxId}/mock-response", h.Get)
	r.With(mw.Create).Post("/{inboxId}/mock-response", h.Create)
	r.With(mw.Edit).Put("/{inboxId}/mock-response/{responseId}", h.Edit)
	r.With(mw.Submit).Post("/{inboxId}/mock-response/{responseId}/submit", h.Submit)
	r.With(mw.Return).Post("/{inboxId}/mock-response/{responseId}/return", h.Return)
	r.With(mw.Cancel).Post("/{inboxId}/mock-response/{responseId}/cancel", h.Cancel)
	r.With(mw.Approve).Post("/{inboxId}/mock-response/{responseId}/approve", h.Approve)
	r.With(mw.Retry).Post("/{inboxId}/mock-response/{responseId}/retry", h.Retry)
	r.Get("/{inboxId}/mock-response/{responseId}/history", h.History)
}
func responseProblem(w http.ResponseWriter, r *http.Request, status int, code string) {
	httpx.WriteProblem(w, r, httpx.Problem{Type: httpx.ProblemTypeBase + "fiscal/mock-response/" + strings.ToLower(code), Status: status, Code: code, Title: code})
}
func (h *MockResponseHandler) available(w http.ResponseWriter, r *http.Request) bool {
	if !h.enabled || h.service == nil {
		responseProblem(w, r, 404, "FISCAL_MOCK_RESPONSE_UNAVAILABLE")
		return false
	}
	return true
}
func (h *MockResponseHandler) require(w http.ResponseWriter, r *http.Request, permission string) (identity.RequestContext, bool) {
	rc, e := identity.Require(r.Context(), permission)
	if e != nil {
		h.denier.Deny(w, r, e, permission)
		return rc, false
	}
	return rc, true
}
func (h *MockResponseHandler) fail(w http.ResponseWriter, r *http.Request, e error, permission string) {
	switch {
	case errors.Is(e, application.ErrMockDeadline):
		responseProblem(w, r, 409, "FISCAL_MOCK_RESPONSE_DEADLINE")
	case errors.Is(e, application.ErrForbidden), errors.Is(e, identity.ErrPermissionDenied), errors.Is(e, application.ErrMockResponseSeparation):
		h.denier.Deny(w, r, identity.ErrPermissionDenied, permission)
	case errors.Is(e, application.ErrMockResponse), errors.Is(e, application.ErrSource), errors.Is(e, application.ErrMockResponseIneligible):
		responseProblem(w, r, 404, "FISCAL_MOCK_RESPONSE_NOT_FOUND")
	case errors.Is(e, application.ErrMockResponseVersion):
		responseProblem(w, r, 412, "ETAG_MISMATCH")
	case errors.Is(e, application.ErrMockResponseBackoff):
		w.Header().Set("Retry-After", "2")
		responseProblem(w, r, 429, "FISCAL_MOCK_RESPONSE_BACKOFF")
	case errors.Is(e, application.ErrMockResponseConflict):
		responseProblem(w, r, 409, "FISCAL_MOCK_RESPONSE_CONFLICT")
	case errors.Is(e, application.ErrInvalid):
		responseProblem(w, r, 422, "FISCAL_MOCK_RESPONSE_INVALID")
	case errors.Is(e, application.ErrMockResponseDelivery):
		w.Header().Set("Retry-After", "2")
		responseProblem(w, r, 503, "FISCAL_MOCK_RESPONSE_DELIVERY_UNAVAILABLE")
	default:
		if outbox.KindOf(e) == outbox.KindSecurity {
			h.denier.Deny(w, r, identity.ErrPermissionDenied, permission)
		} else {
			responseProblem(w, r, 500, "INTERNAL_ERROR")
		}
	}
}
func responseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, e := uuid.Parse(chi.URLParam(r, "responseId"))
	if e != nil || id == uuid.Nil {
		responseProblem(w, r, 400, "INVALID_RESPONSE_ID")
		return uuid.Nil, false
	}
	return id, true
}
func responseInboxID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, e := uuid.Parse(chi.URLParam(r, "inboxId"))
	if e != nil || id == uuid.Nil {
		responseProblem(w, r, 400, "INVALID_INBOX_ID")
		return uuid.Nil, false
	}
	return id, true
}
func (h *MockResponseHandler) target(w http.ResponseWriter, r *http.Request, rc identity.RequestContext) (uuid.UUID, bool) {
	inbox, ok := responseInboxID(w, r)
	if !ok {
		return uuid.Nil, false
	}
	id, ok := responseID(w, r)
	if !ok {
		return uuid.Nil, false
	}
	current, e := h.service.Get(r.Context(), rc, id)
	if e != nil {
		h.fail(w, r, e, application.PermissionRead)
		return uuid.Nil, false
	}
	if current.InboxID != inbox {
		responseProblem(w, r, 404, "FISCAL_MOCK_RESPONSE_NOT_FOUND")
		return uuid.Nil, false
	}
	return id, true
}
func (h *MockResponseHandler) Get(w http.ResponseWriter, r *http.Request) {
	if !h.available(w, r) {
		return
	}
	rc, ok := h.require(w, r, application.PermissionRead)
	if !ok {
		return
	}
	id, ok := responseInboxID(w, r)
	if !ok {
		return
	}
	v, e := h.service.InspectInbox(r.Context(), rc, id)
	if e != nil {
		h.fail(w, r, e, application.PermissionRead)
		return
	}
	var response *mockResponseDTO
	if v.Response != nil {
		r := responseView(*v.Response)
		response = &r
		w.Header().Set("ETag", etag(r.RowVersion))
	}
	write(w, 200, struct {
		Eligible   bool             `json:"eligible"`
		ReasonCode string           `json:"reasonCode,omitempty"`
		Response   *mockResponseDTO `json:"response"`
	}{v.Eligible, v.ReasonCode, response})
}
func responseBody(w http.ResponseWriter, r *http.Request) (application.MockResponseContent, bool) {
	var b struct {
		Decision   string `json:"decision"`
		ReasonCode string `json:"reasonCode"`
		ReasonText string `json:"reasonText"`
	}
	if !jsonBody(w, r, &b) {
		return application.MockResponseContent{}, false
	}
	return application.MockResponseContent{Decision: b.Decision, ReasonCode: b.ReasonCode, ReasonText: b.ReasonText}, true
}
func (h *MockResponseHandler) Create(w http.ResponseWriter, r *http.Request) {
	if !h.available(w, r) {
		return
	}
	rc, ok := h.require(w, r, application.PermissionMockResponsePrepare)
	if !ok {
		return
	}
	inbox, ok := responseInboxID(w, r)
	if !ok {
		return
	}
	version, ok := match(w, r)
	if !ok {
		return
	}
	body, ok := responseBody(w, r)
	if !ok {
		return
	}
	out, e := h.service.CreateAtInboxVersion(r.Context(), rc, inbox, version, body)
	if e != nil {
		h.fail(w, r, e, application.PermissionMockResponsePrepare)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	write(w, 201, responseView(out))
}
func (h *MockResponseHandler) Edit(w http.ResponseWriter, r *http.Request) {
	if !h.available(w, r) {
		return
	}
	rc, ok := h.require(w, r, application.PermissionMockResponsePrepare)
	if !ok {
		return
	}
	id, ok := h.target(w, r, rc)
	if !ok {
		return
	}
	version, ok := match(w, r)
	if !ok {
		return
	}
	body, ok := responseBody(w, r)
	if !ok {
		return
	}
	out, e := h.service.Edit(r.Context(), rc, id, version, body)
	if e != nil {
		h.fail(w, r, e, application.PermissionMockResponsePrepare)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	write(w, 200, responseView(out))
}
func (h *MockResponseHandler) command(w http.ResponseWriter, r *http.Request, action string) {
	if !h.available(w, r) {
		return
	}
	permission := application.PermissionMockResponsePrepare
	if action == "approve" || action == "return" || action == "retry" {
		permission = application.PermissionMockResponseApprove
	}
	rc, ok := h.require(w, r, permission)
	if !ok {
		return
	}
	id, ok := h.target(w, r, rc)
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
	var out application.MockResponse
	var e error
	switch action {
	case "submit":
		out, e = h.service.Submit(r.Context(), rc, id, version)
	case "return":
		out, e = h.service.Return(r.Context(), rc, id, version)
	case "cancel":
		out, e = h.service.Cancel(r.Context(), rc, id, version)
	case "approve":
		out, e = h.service.Approve(r.Context(), rc, id, version)
	case "retry":
		out, e = h.service.RetryDelivery(r.Context(), rc, id, version)
	}
	if e != nil {
		h.fail(w, r, e, permission)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	write(w, 200, responseView(out))
}
func (h *MockResponseHandler) Submit(w http.ResponseWriter, r *http.Request) {
	h.command(w, r, "submit")
}
func (h *MockResponseHandler) Return(w http.ResponseWriter, r *http.Request) {
	h.command(w, r, "return")
}
func (h *MockResponseHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	h.command(w, r, "cancel")
}
func (h *MockResponseHandler) Approve(w http.ResponseWriter, r *http.Request) {
	h.command(w, r, "approve")
}
func (h *MockResponseHandler) Retry(w http.ResponseWriter, r *http.Request) { h.command(w, r, "retry") }
func (h *MockResponseHandler) History(w http.ResponseWriter, r *http.Request) {
	if !h.available(w, r) {
		return
	}
	rc, ok := h.require(w, r, application.PermissionRead)
	if !ok {
		return
	}
	id, ok := h.target(w, r, rc)
	if !ok {
		return
	}
	events, e := h.service.History(r.Context(), rc, id)
	if e != nil {
		h.fail(w, r, e, application.PermissionRead)
		return
	}
	items := make([]mockResponseEventDTO, 0, len(events))
	for _, v := range events {
		items = append(items, responseEventView(v))
	}
	write(w, 200, struct {
		Items []mockResponseEventDTO `json:"items"`
	}{items})
}

// StoredResultGate rechecks the current aggregate, source and operation grant.
// The route path is immutable and binds the stored body to this inbox/response.
func (h *MockResponseHandler) StoredResultGate(permission string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if !h.available(w, r) {
			return true
		}
		rc, ok := h.require(w, r, permission)
		if !ok {
			return true
		}
		inbox, ok := responseInboxID(w, r)
		if !ok {
			return true
		}
		var id uuid.UUID
		if chi.URLParam(r, "responseId") != "" {
			id, ok = responseID(w, r)
			if !ok {
				return true
			}
		} else {
			v, e := h.service.InspectInbox(r.Context(), rc, inbox)
			if e != nil || v.Response == nil {
				h.fail(w, r, application.ErrMockResponse, permission)
				return true
			}
			id = v.Response.ID
		}
		current, e := h.service.Get(r.Context(), rc, id)
		if e != nil || current.InboxID != inbox {
			h.fail(w, r, application.ErrMockResponse, permission)
			return true
		}
		if e = h.service.CheckStoredResultAccess(r.Context(), rc, id, permission); e != nil {
			h.fail(w, r, e, permission)
			return true
		}
		return false
	}
}
