package identityhttp

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
)

type MemberInvitationHandler struct {
	repo       *identitypg.InvitationRepository
	middleware *Middleware
	logger     *slog.Logger
}

func NewMemberInvitationHandler(repo *identitypg.InvitationRepository, middleware *Middleware, logger *slog.Logger) *MemberInvitationHandler {
	return &MemberInvitationHandler{repo: repo, middleware: middleware, logger: logger}
}

// Mount under /api/v1/admin. The parent router applies browser authentication,
// tenant resolution and CSRF exactly as it does for ordinary invitation commands.
func (h *MemberInvitationHandler) Routes(r chi.Router) {
	r.With(invitationNoStore).Get("/member-invitation-options", h.Options)
	r.With(invitationNoStore).Get("/member-invitations", h.List)
	r.With(invitationNoStore).Post("/member-invitations", h.Create)
	r.With(invitationNoStore).Get("/member-invitations/{invitationId}", h.Get)
	r.With(invitationNoStore).Post("/member-invitations/{invitationId}/approve", h.Approve)
	r.With(invitationNoStore).Post("/member-invitations/{invitationId}/handoff", h.Handoff)
	r.With(invitationNoStore).Post("/member-invitations/{invitationId}/cancel", h.Cancel)
}

func (h *MemberInvitationHandler) rc(w http.ResponseWriter, r *http.Request, command bool) (identity.RequestContext, bool) {
	var rc identity.RequestContext
	var err error
	if command {
		rc, err = identity.RequireStepUp(r.Context(), "identity.user.manage")
	} else {
		rc, err = identity.Require(r.Context(), "identity.user.manage")
	}
	if err != nil {
		h.middleware.Deny(w, r, err, "identity.user.manage")
		return rc, false
	}
	return rc, true
}
func (h *MemberInvitationHandler) key(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := invitationKey(r); !ok {
		problem(w, r, http.StatusBadRequest, "generic/idempotency-key-required", "IDEMPOTENCY_KEY_REQUIRED", "Idempotency-Key gerekli", "")
		return false
	}
	return true
}
func (h *MemberInvitationHandler) version(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	v, err := strconv.ParseInt(strings.Trim(raw, `"`), 10, 64)
	if err != nil || v < 1 || raw != directoryETag(v) {
		problem(w, r, http.StatusPreconditionRequired, "generic/precondition-required", "IF_MATCH_REQUIRED", "If-Match gerekli", "")
		return 0, false
	}
	return v, true
}
func (h *MemberInvitationHandler) id(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "invitationId"))
	if err != nil {
		problem(w, r, http.StatusNotFound, "identity/invitation-not-found", "INVITATION_NOT_FOUND", "Davet bulunamadı", "")
		return id, false
	}
	return id, true
}
func (h *MemberInvitationHandler) empty(w http.ResponseWriter, r *http.Request) bool {
	b, err := io.ReadAll(io.LimitReader(r.Body, 1))
	if err != nil || len(b) > 0 {
		problem(w, r, http.StatusBadRequest, "generic/invalid-request-body", "INVALID_REQUEST_BODY", "Boş gövde gerekli", "")
		return false
	}
	return true
}
func (h *MemberInvitationHandler) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, identity.ErrPermissionDenied), errors.Is(err, identity.ErrStepUpRequired), errors.Is(err, identity.ErrUnauthenticated):
		h.middleware.Deny(w, r, err, "identity.user.manage")
	case errors.Is(err, application.ErrInvitationNotFound), errors.Is(err, application.ErrInvitationUnavailable):
		problem(w, r, 404, "identity/invitation-unavailable", "INVITATION_UNAVAILABLE", "Davet kullanılamıyor", "")
	case errors.Is(err, application.ErrInvitationVersionConflict):
		problem(w, r, 412, "generic/etag-mismatch", "ETAG_MISMATCH", "Davet değişti", "")
	case errors.Is(err, application.ErrInvitationKeyReused):
		problem(w, r, 409, "generic/idempotency-key-reused", "IDEMPOTENCY_KEY_REUSED", "Komut anahtarı değişen istekle kullanıldı", "")
	case errors.Is(err, application.ErrInvitationPendingExists):
		problem(w, r, 409, "identity/invitation-pending-exists", "INVITATION_PENDING_EXISTS", "Bekleyen davet var", "")
	case errors.Is(err, application.ErrInvitationStateConflict), errors.Is(err, application.ErrMemberInvitationConflict), errors.Is(err, application.ErrMemberRoleInvalid):
		problem(w, r, 409, "identity/invitation-state-conflict", "INVITATION_STATE_CONFLICT", "Davet artık uygun değil", "")
	case errors.Is(err, application.ErrInvitationDeliveryDisabled):
		problem(w, r, 503, "identity/invitation-delivery-disabled", "INVITATION_DELIVERY_DISABLED", "Elle teslim etkin değil", "")
	case errors.Is(err, application.ErrInvitationInvalidEmail), errors.Is(err, application.ErrMemberInvitationInvalid):
		problem(w, r, 400, "generic/invalid-request-body", "INVALID_REQUEST_BODY", "Geçersiz istek gövdesi", "")
	default:
		h.logger.Error("member invitation operation failed")
		problem(w, r, 500, "generic/internal-error", "INTERNAL_ERROR", "Beklenmeyen hata", "")
	}
}
func (h *MemberInvitationHandler) Options(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.rc(w, r, false)
	if !ok {
		return
	}
	out, err := h.repo.MemberOptions(r.Context(), rc, r.URL.Query().Get("q"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, out)
}
func (h *MemberInvitationHandler) List(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.rc(w, r, false)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	switch status {
	case "", "AWAITING_APPROVAL", "PENDING", "ACCEPTED", "CANCELLED", "EXPIRED":
	default:
		h.writeErr(w, r, application.ErrMemberInvitationInvalid)
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			h.writeErr(w, r, application.ErrMemberInvitationInvalid)
			return
		}
		limit = n
	}
	cursor := uuid.Nil
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		var err error
		cursor, err = uuid.Parse(raw)
		if err != nil {
			h.writeErr(w, r, application.ErrMemberInvitationInvalid)
			return
		}
	}
	items, next, err := h.repo.ListMembers(r.Context(), rc, status, limit, cursor)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, struct {
		Items      []application.MemberInvitationSummary `json:"items"`
		NextCursor *string                               `json:"nextCursor"`
	}{items, next})
}
func (h *MemberInvitationHandler) Create(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.rc(w, r, true)
	if !ok || !h.key(w, r) {
		return
	}
	var in application.MemberInvitationCreate
	if !strictInvitationJSON(w, r, &in) {
		return
	}
	out, err := h.repo.CreateMember(r.Context(), rc, in, r.Header.Get("Idempotency-Key"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	w.Header().Set("ETag", directoryETag(out.RowVersion))
	writeJSON(w, out)
}
func (h *MemberInvitationHandler) Get(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.rc(w, r, false)
	if !ok {
		return
	}
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	out, err := h.repo.GetMember(r.Context(), rc, id)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	w.Header().Set("ETag", directoryETag(out.RowVersion))
	writeJSON(w, out)
}
func (h *MemberInvitationHandler) Approve(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.rc(w, r, true)
	if !ok || !h.key(w, r) {
		return
	}
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.version(w, r)
	if !ok {
		return
	}
	var body struct {
		Verification application.MemberVerification `json:"verification"`
	}
	if !strictInvitationJSON(w, r, &body) {
		return
	}
	out, err := h.repo.ApproveMember(r.Context(), rc, id, v, body.Verification, r.Header.Get("Idempotency-Key"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	w.Header().Set("ETag", directoryETag(out.RowVersion))
	writeJSON(w, out)
}
func (h *MemberInvitationHandler) Handoff(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.rc(w, r, true)
	if !ok || !h.key(w, r) {
		return
	}
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.version(w, r)
	if !ok || !h.empty(w, r) {
		return
	}
	out, err := h.repo.HandoffMember(r.Context(), rc, id, v, r.Header.Get("Idempotency-Key"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	w.Header().Set("ETag", directoryETag(out.RowVersion))
	writeJSON(w, out)
}
func (h *MemberInvitationHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.rc(w, r, true)
	if !ok || !h.key(w, r) {
		return
	}
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.version(w, r)
	if !ok || !h.empty(w, r) {
		return
	}
	out, err := h.repo.CancelMember(r.Context(), rc, id, v, r.Header.Get("Idempotency-Key"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	w.Header().Set("ETag", directoryETag(out.RowVersion))
	writeJSON(w, out)
}
