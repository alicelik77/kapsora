package fiscalhttp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/intake"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

type Denier interface {
	Deny(http.ResponseWriter, *http.Request, error, string)
}
type Handler struct {
	service *application.Service
	denier  Denier
	xml     *application.XMLValidationService
}

func NewHandler(s *application.Service, d Denier, validators ...*application.XMLValidationService) *Handler {
	h := &Handler{service: s, denier: d}
	if len(validators) > 0 {
		h.xml = validators[0]
	}
	return h
}
func (h *Handler) Routes(r chi.Router, importMiddleware func(http.Handler) http.Handler) {
	r.Get("/", h.List)
	r.With(importMiddleware).Post("/", h.Import)
	r.Get("/{inboxId}", h.Get)
	r.Get("/{inboxId}/invoice-candidates", h.InvoiceCandidates)
	r.Put("/{inboxId}/invoice", h.Link)
	r.Delete("/{inboxId}/invoice", h.Unlink)
}

// StoredImportResultGate runs before an idempotency receipt is returned. The
// request body is replayable through r.GetBody, supplied by the middleware.
func (h *Handler) StoredImportResultGate(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || h.service == nil {
		problem(w, r, 500, "INTERNAL_ERROR", "Islem tamamlanamadi")
		return true
	}
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.denier.Deny(w, r, identity.ErrUnauthenticated, application.PermissionImport)
		return true
	}
	var body struct {
		DocumentID             uuid.UUID `json:"documentId"`
		ProviderOrganizationID uuid.UUID `json:"providerOrganizationId"`
	}
	if !jsonBody(w, r, &body) {
		return true
	}
	if err := h.service.CheckStoredImportResultAccess(r.Context(), rc, body.DocumentID, body.ProviderOrganizationID); err != nil {
		h.fail(w, r, err, application.PermissionImport)
		return true
	}
	return false
}
func (h *Handler) require(w http.ResponseWriter, r *http.Request, p string) (identity.RequestContext, bool) {
	rc, err := identity.Require(r.Context(), p)
	if err != nil {
		h.denier.Deny(w, r, err, p)
		return rc, false
	}
	return rc, true
}
func problem(w http.ResponseWriter, r *http.Request, status int, code, title string) {
	httpx.WriteProblem(w, r, httpx.Problem{Type: httpx.ProblemTypeBase + "fiscal/inbox/" + strings.ToLower(code), Status: status, Code: code, Title: title})
}
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error, p string) {
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, application.ErrForbidden):
		h.denier.Deny(w, r, identity.ErrPermissionDenied, p)
	case errors.Is(err, identity.ErrPermissionDenied), errors.Is(err, identity.ErrUnauthenticated):
		h.denier.Deny(w, r, err, p)
	case errors.Is(err, application.ErrNotFound), errors.Is(err, application.ErrSource):
		problem(w, r, 404, "FISCAL_INBOX_NOT_FOUND", "Belge bulunamadi")
	case errors.Is(err, application.ErrVersion):
		problem(w, r, 412, "ETAG_MISMATCH", "Surum degisti")
	case errors.Is(err, application.ErrValidationBusy):
		w.Header().Set("Retry-After", "2")
		problem(w, r, 429, "FISCAL_XML_BUSY", "XML kontrolu devam ediyor")
	case errors.Is(err, billingapp.ErrFiscalCandidateCursor):
		problem(w, r, 400, "CURSOR_INVALID", "Sayfa isareti gecersiz")
	case errors.Is(err, billingapp.ErrFiscalCandidateStale):
		problem(w, r, 412, "ETAG_MISMATCH", "Belge surumu degisti")
	case errors.Is(err, billingapp.ErrFiscalCandidateAuthority):
		h.denier.Deny(w, r, identity.ErrPermissionDenied, billingapp.PermissionRead)
	case errors.Is(err, application.ErrConflict), errors.Is(err, application.ErrInvoice):
		problem(w, r, 409, "FISCAL_INBOX_CONFLICT", "Belge eslestirilemiyor")
	case errors.Is(err, application.ErrInvalid), errors.Is(err, intake.ErrInvalidInvoice):
		problem(w, r, 422, "FISCAL_INBOX_INVALID", "Belge bilgileri gecersiz")
	case errors.Is(err, intake.ErrLimit):
		problem(w, r, 413, "FISCAL_XML_LIMIT", "XML siniri asildi")
	case errors.As(err, &pg) && pg.Code == "23505":
		problem(w, r, 409, "FISCAL_INBOX_CONFLICT", "Belge eslestirilemiyor")
	default:
		problem(w, r, 500, "INTERNAL_ERROR", "Islem tamamlanamadi")
	}
}
func jsonBody(w http.ResponseWriter, r *http.Request, out any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		problem(w, r, 400, "INVALID_REQUEST_BODY", "Istek gecersiz")
		return false
	}
	keys := json.NewDecoder(strings.NewReader(string(data)))
	first, err := keys.Token()
	if err != nil || first != json.Delim('{') {
		problem(w, r, 400, "INVALID_REQUEST_BODY", "Istek gecersiz")
		return false
	}
	seen := map[string]bool{}
	for keys.More() {
		key, err := keys.Token()
		if err != nil {
			problem(w, r, 400, "INVALID_REQUEST_BODY", "Istek gecersiz")
			return false
		}
		name, ok := key.(string)
		if !ok || seen[name] {
			problem(w, r, 400, "INVALID_REQUEST_BODY", "Istek gecersiz")
			return false
		}
		seen[name] = true
		var value json.RawMessage
		if err = keys.Decode(&value); err != nil {
			problem(w, r, 400, "INVALID_REQUEST_BODY", "Istek gecersiz")
			return false
		}
	}
	if _, err = keys.Token(); err != nil {
		problem(w, r, 400, "INVALID_REQUEST_BODY", "Istek gecersiz")
		return false
	}
	var extra any
	if !errors.Is(keys.Decode(&extra), io.EOF) {
		problem(w, r, 400, "INVALID_REQUEST_BODY", "Istek gecersiz")
		return false
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err = dec.Decode(out); err != nil {
		problem(w, r, 400, "INVALID_REQUEST_BODY", "Istek gecersiz")
		return false
	}
	return true
}
func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func itemID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "inboxId"))
	if err != nil || id == uuid.Nil {
		problem(w, r, 400, "INVALID_INBOX_ID", "Belge kimligi gecersiz")
		return uuid.Nil, false
	}
	return id, true
}
func match(w http.ResponseWriter, r *http.Request) (int64, bool) {
	v := strings.TrimSpace(r.Header.Get("If-Match"))
	if v == "" {
		problem(w, r, 428, "IF_MATCH_REQUIRED", "Surum gerekli")
		return 0, false
	}
	if len(v) < 3 || v[0] != '"' || v[len(v)-1] != '"' {
		problem(w, r, 400, "IF_MATCH_INVALID", "Surum gecersiz")
		return 0, false
	}
	v = v[1 : len(v)-1]
	n, err := application.ParseVersion(v)
	if err != nil {
		problem(w, r, 400, "IF_MATCH_INVALID", "Surum gecersiz")
		return 0, false
	}
	return n, true
}
func etag(n int64) string { return `"` + strconv.FormatInt(n, 10) + `"` }
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, application.PermissionRead)
	if !ok {
		return
	}
	q := r.URL.Query()
	var provider *uuid.UUID
	if raw := q.Get("providerOrganizationId"); raw != "" {
		v, e := uuid.Parse(raw)
		if e != nil || v == uuid.Nil {
			problem(w, r, 400, "INVALID_PROVIDER", "Saglayici gecersiz")
			return
		}
		provider = &v
	}
	limit := 50
	if raw := q.Get("limit"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 100 {
			problem(w, r, 400, "INVALID_LIMIT", "Sayfa boyutu gecersiz")
			return
		}
		limit = n
	}
	out, err := h.service.List(r.Context(), rc, application.Filter{ProviderOrganizationID: provider, ReviewStatus: q.Get("reviewStatus"), Cursor: q.Get("cursor"), Limit: limit})
	if err != nil {
		h.fail(w, r, err, application.PermissionRead)
		return
	}
	write(w, 200, out)
}
func (h *Handler) Import(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, application.PermissionImport)
	if !ok {
		return
	}
	var body struct {
		DocumentID             uuid.UUID `json:"documentId"`
		ProviderOrganizationID uuid.UUID `json:"providerOrganizationId"`
	}
	if !jsonBody(w, r, &body) {
		return
	}
	if body.DocumentID == uuid.Nil || body.ProviderOrganizationID == uuid.Nil {
		problem(w, r, 422, "FISCAL_INBOX_INVALID", "Belge bilgileri gecersiz")
		return
	}
	out, created, err := h.service.Import(r.Context(), rc, body.DocumentID, body.ProviderOrganizationID)
	if err != nil {
		h.fail(w, r, err, application.PermissionImport)
		return
	}
	w.Header().Set("ETag", etag(out.RowVersion))
	status := 200
	if created {
		status = 201
	}
	write(w, status, out)
}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, application.PermissionRead)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	out, err := h.service.Get(r.Context(), rc, id)
	if err != nil {
		h.fail(w, r, err, application.PermissionRead)
		return
	}
	w.Header().Set("ETag", etag(out.Item.RowVersion))
	write(w, 200, out)
}
func (h *Handler) InvoiceCandidates(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, application.PermissionRead)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	if !rc.Has(application.PermissionMatch) {
		h.denier.Deny(w, r, identity.ErrPermissionDenied, application.PermissionMatch)
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 50 {
			problem(w, r, 400, "INVALID_LIMIT", "Sayfa boyutu gecersiz")
			return
		}
		limit = n
	}
	out, err := h.service.ListInvoiceCandidates(r.Context(), rc, id, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		h.fail(w, r, err, application.PermissionMatch)
		return
	}
	write(w, 200, out)
}
func (h *Handler) Link(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, application.PermissionMatch)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	expected, ok := match(w, r)
	if !ok {
		return
	}
	var body struct {
		InvoiceID              uuid.UUID `json:"invoiceId"`
		InvoiceVersion         int64     `json:"invoiceVersion"`
		PreviousInvoiceVersion *int64    `json:"previousInvoiceVersion"`
	}
	if !jsonBody(w, r, &body) {
		return
	}
	out, err := h.service.Link(r.Context(), rc, id, expected, body.InvoiceID, body.InvoiceVersion, body.PreviousInvoiceVersion)
	if err != nil {
		h.fail(w, r, err, application.PermissionMatch)
		return
	}
	w.Header().Set("ETag", etag(out.Item.RowVersion))
	write(w, 200, out)
}
func (h *Handler) Unlink(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, application.PermissionMatch)
	if !ok {
		return
	}
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	expected, ok := match(w, r)
	if !ok {
		return
	}
	version, err := application.ParseVersion(r.URL.Query().Get("invoiceVersion"))
	if err != nil {
		problem(w, r, 400, "INVOICE_VERSION_INVALID", "Fatura surumu gecersiz")
		return
	}
	out, err := h.service.Unlink(r.Context(), rc, id, expected, version)
	if err != nil {
		h.fail(w, r, err, application.PermissionMatch)
		return
	}
	w.Header().Set("ETag", etag(out.Item.RowVersion))
	write(w, 200, out)
}
