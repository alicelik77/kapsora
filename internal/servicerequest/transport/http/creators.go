package servicerequesthttp

import (
	"errors"
	"net/http"

	"github.com/celikbros/kapsora/internal/platform/creatorsearch"
)

func (h *Handler) ListCreators(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionRead)
	if !ok {
		return
	}
	page, err := h.svc.ListCreators(r.Context(), rc, r.URL.Query().Get("q"), r.URL.Query().Get("cursor"), queryLimit(r))
	if err != nil {
		if errors.Is(err, creatorsearch.ErrInvalidQuery) {
			problem(w, r, 422, "service-requests/creator-query-invalid", "CREATOR_QUERY_INVALID", "Oluşturan araması geçersiz", "")
			return
		}
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, 200, page)
}
