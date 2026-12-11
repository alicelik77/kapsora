package fiscalhttp

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/identity"
)

type MockSLAHandler struct {
	service *application.MockSLAService
	denier  Denier
}

func NewMockSLAHandler(s *application.MockSLAService, d Denier) *MockSLAHandler {
	return &MockSLAHandler{service: s, denier: d}
}
func (h *MockSLAHandler) InboxRoutes(r chi.Router) { r.Get("/{inboxId}/mock-response-sla", h.Get) }
func (h *MockSLAHandler) MailboxRoutes(r chi.Router, mw func(http.Handler) http.Handler) {
	r.Get("/{mailboxId}/clock", h.Clock)
	r.With(mw).Post("/{mailboxId}/clock/advance", h.Advance)
}
func (h *MockSLAHandler) require(w http.ResponseWriter, r *http.Request) (identity.RequestContext, bool) {
	rc, e := identity.Require(r.Context(), application.PermissionMockManage)
	if e != nil {
		h.denier.Deny(w, r, e, application.PermissionMockManage)
		return rc, false
	}
	if h.service == nil {
		mockProblem(w, r, 404, "FISCAL_MOCK_UNAVAILABLE")
		return rc, false
	}
	return rc, true
}
func (h *MockSLAHandler) fail(w http.ResponseWriter, r *http.Request, e error) {
	switch {
	case errors.Is(e, application.ErrMockClock):
		mockProblem(w, r, 409, "FISCAL_MOCK_CLOCK_CONFLICT")
	case errors.Is(e, application.ErrMockResponse), errors.Is(e, application.ErrMockResponseIneligible), errors.Is(e, application.ErrMockMailbox):
		mockProblem(w, r, 404, "FISCAL_MOCK_NOT_FOUND")
	case errors.Is(e, application.ErrMockVersion), errors.Is(e, application.ErrMockResponseVersion):
		mockProblem(w, r, 412, "ETAG_MISMATCH")
	default:
		(&Handler{denier: h.denier}).fail(w, r, e, application.PermissionMockManage)
	}
}
func (h *MockSLAHandler) Get(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	out, e := h.service.Get(r.Context(), rc, id)
	if e != nil {
		h.fail(w, r, e)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	write(w, 200, out)
}
func (h *MockSLAHandler) Clock(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r)
	if !ok {
		return
	}
	id, ok := mailboxID(w, r)
	if !ok {
		return
	}
	out, e := h.service.GetClock(r.Context(), rc, id)
	if e != nil {
		h.fail(w, r, e)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	write(w, 200, out)
}
func (h *MockSLAHandler) Advance(w http.ResponseWriter, r *http.Request) {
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
		ToUTC time.Time `json:"toUtc"`
	}
	if !jsonBody(w, r, &body) {
		return
	}
	if body.ToUTC.IsZero() {
		mockProblem(w, r, 422, "FISCAL_MOCK_CLOCK_INVALID")
		return
	}
	out, e := h.service.AdvanceClock(r.Context(), rc, id, version, body.ToUTC.UTC())
	if e != nil {
		h.fail(w, r, e)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	write(w, 200, out)
}
func (h *MockSLAHandler) StoredAdvanceResultGate(w http.ResponseWriter, r *http.Request) bool {
	rc, ok := h.require(w, r)
	if !ok {
		return true
	}
	id, ok := mailboxID(w, r)
	if !ok {
		return true
	}
	if e := h.service.AuthorizeClockReplay(r.Context(), rc, id); e != nil {
		h.fail(w, r, e)
		return true
	}
	return false
}
