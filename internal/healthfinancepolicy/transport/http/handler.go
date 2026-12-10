package policyhttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

type Handler struct{ Service *application.Service }

func NewHandler(s *application.Service) *Handler { return &Handler{Service: s} }
func (h *Handler) Routes(r chi.Router) {
	r.Route("/batch-eligibility", h.batchEligibilityRoutes)
	r.Route("/batch-monthly-count-exception", h.monthlyCountRoutes)
	r.Get("/registry", h.registry)
	r.Get("/head", h.head)
	r.Get("/schedules", h.schedules)
	r.Get("/schedules/{scheduleId}", h.schedule)
	r.Get("/schedules/{scheduleId}/preview", h.preview)
	r.Get("/contents", h.contents)
	r.Get("/contents/{contentId}", h.content)
	r.Get("/payers", h.payers)
	r.Get("/invoice-activations", h.invoiceActivations)
	r.Post("/invoice-activations/preview", h.previewInvoiceActivation)
	r.Post("/invoice-activations", h.activateInvoiceField)
	r.Get("/admission-activation", h.getAdmissionActivation)
	r.Post("/admission-activation/preview", h.previewAdmissionActivation)
	r.Post("/admission-activation", h.activateAdmission)
	r.Get("/admission-payer-activation", h.getAdmissionPayerActivation)
	r.Post("/admission-payer-activation/preview", h.previewAdmissionPayerActivation)
	r.Post("/admission-payer-activation", h.activateAdmissionPayer)
	r.Get("/batch-count-activation", h.getBatchCountActivation)
	r.Post("/batch-count-activation/preview", h.previewBatchCountActivation)
	r.Post("/batch-count-activation", h.activateBatchCounts)
	r.Get("/finance-activations", h.financeActivations)
	r.Post("/finance-activations/preview", h.previewFinanceActivation)
	r.Post("/finance-activations", h.activateFinanceField)
	r.Post("/contents", h.createContent)
	r.Post("/schedules", h.submit)
	r.Post("/schedules/{scheduleId}/publish", h.publish)
}

func id(id uuid.UUID) *string {
	if id == uuid.Nil {
		return nil
	}
	s := id.String()
	return &s
}
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, r *http.Request, status int, code, title string) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteProblem(w, r, httpx.Problem{Status: status, Code: code, Title: title, Type: httpx.ProblemTypeBase + "health-finance-policy/" + strings.ToLower(strings.ReplaceAll(code, "_", "-"))})
}
func fail(w http.ResponseWriter, r *http.Request, e error) {
	switch {
	case errors.Is(e, identity.ErrUnauthenticated):
		problem(w, r, 401, "UNAUTHENTICATED", "Kimlik doğrulaması gerekli")
	case errors.Is(e, identity.ErrPermissionDenied):
		problem(w, r, 403, "PERMISSION_DENIED", "Yetki yok")
	case errors.Is(e, identity.ErrStepUpRequired):
		problem(w, r, 403, "STEP_UP_REQUIRED", "Parola doğrulaması gerekli")
	case errors.Is(e, application.ErrNotFound):
		problem(w, r, 404, "NOT_FOUND", "Kayıt bulunamadı")
	case errors.Is(e, application.ErrStale):
		problem(w, r, 412, "ETAG_MISMATCH", "Politika başlığı değişti")
	case errors.Is(e, application.ErrKeyReused):
		problem(w, r, 409, "IDEMPOTENCY_KEY_REUSED", "Anahtar farklı istekte kullanıldı")
	case errors.Is(e, application.ErrMakerCheckerSame):
		problem(w, r, 409, "POLICY_MAKER_CHECKER_CONFLICT", "Hazırlayan ve onaylayan farklı olmalı")
	case errors.Is(e, application.ErrAdmissionAlreadyActive):
		problem(w, r, 409, "ADMISSION_POLICY_ALREADY_ACTIVE", "Admission policy is already active")
	case errors.Is(e, application.ErrAdmissionActivationBlocked):
		problem(w, r, 409, "ADMISSION_POLICY_ACTIVATION_BLOCKED", "Admission policy is not ready")
	case errors.Is(e, application.ErrAdmissionReviewStale):
		problem(w, r, 412, "ADMISSION_POLICY_REVIEW_STALE", "Admission activation review is stale")
	case errors.Is(e, application.ErrAdmissionPayerAlreadyActive):
		problem(w, r, 409, "ADMISSION_PAYER_ALREADY_ACTIVE", "Payer admission context is already active")
	case errors.Is(e, application.ErrAdmissionPayerActivationBlocked):
		problem(w, r, 409, "ADMISSION_PAYER_ACTIVATION_BLOCKED", "Payer admission context is not ready")
	case errors.Is(e, application.ErrAdmissionPayerReviewStale):
		problem(w, r, 412, "ADMISSION_PAYER_REVIEW_STALE", "Payer admission review is stale")
	case errors.Is(e, application.ErrBatchCountsAlreadyActive):
		problem(w, r, 409, "BATCH_COUNT_POLICY_ALREADY_ACTIVE", "Batch count policy is already active")
	case errors.Is(e, application.ErrBatchCountActivationBlocked):
		problem(w, r, 409, "BATCH_COUNT_POLICY_ACTIVATION_BLOCKED", "Batch count policy is not ready")
	case errors.Is(e, application.ErrBatchCountReviewStale):
		problem(w, r, 412, "BATCH_COUNT_POLICY_REVIEW_STALE", "Batch count activation review is stale")
	case errors.Is(e, application.ErrBatchEligibilityAlreadyActive):
		problem(w, r, 409, "BATCH_ELIGIBILITY_ALREADY_ACTIVE", "Batch eligibility is already active")
	case errors.Is(e, application.ErrBatchEligibilityActivationBlocked):
		problem(w, r, 409, "BATCH_ELIGIBILITY_ACTIVATION_BLOCKED", "Batch eligibility activation is blocked")
	case errors.Is(e, application.ErrBatchEligibilityReviewStale):
		problem(w, r, 412, "BATCH_ELIGIBILITY_REVIEW_STALE", "Batch eligibility review is stale")
	case errors.Is(e, application.ErrBatchEligibilityConfiguration):
		problem(w, r, 409, "BATCH_ELIGIBILITY_CONFIGURATION", "Batch eligibility configuration is invalid")
	case errors.Is(e, application.ErrBatchEligibilityWriterUnsupported):
		problem(w, r, 409, "BATCH_ELIGIBILITY_WRITER_UNSUPPORTED", "Client must acknowledge the current batch eligibility schema")
	case errors.Is(e, application.ErrMonthlyCountAlreadyActive):
		problem(w, r, 409, "BATCH_MONTHLY_COUNT_ALREADY_ACTIVE", "Monthly count exception is already active")
	case errors.Is(e, application.ErrMonthlyCountActivationBlocked):
		problem(w, r, 409, "BATCH_MONTHLY_COUNT_ACTIVATION_BLOCKED", "Monthly count exception activation is blocked")
	case errors.Is(e, application.ErrMonthlyCountReviewStale):
		problem(w, r, 412, "BATCH_MONTHLY_COUNT_REVIEW_STALE", "Monthly count activation review is stale")
	case errors.Is(e, application.ErrMonthlyCountConfiguration):
		problem(w, r, 409, "BATCH_MONTHLY_COUNT_CONFIGURATION", "Monthly count exception configuration is invalid")
	case errors.Is(e, application.ErrFinanceAlreadyActive):
		problem(w, r, 409, "FINANCE_POLICY_ALREADY_ACTIVE", "Finance field is already active")
	case errors.Is(e, application.ErrFinanceActivationBlocked):
		problem(w, r, 409, "FINANCE_POLICY_ACTIVATION_BLOCKED", "Finance field is not ready")
	case errors.Is(e, application.ErrFinanceReviewStale):
		problem(w, r, 412, "FINANCE_POLICY_REVIEW_STALE", "Finance activation review is stale")
	case errors.Is(e, application.ErrAlreadyActive):
		problem(w, r, 409, "INVOICE_POLICY_ALREADY_ACTIVE", "Invoice policy is already active")
	case errors.Is(e, application.ErrActivationBlocked):
		problem(w, r, 409, "INVOICE_POLICY_ACTIVATION_BLOCKED", "Invoice policy is not ready")
	case errors.Is(e, application.ErrReviewStale):
		problem(w, r, 412, "INVOICE_POLICY_REVIEW_STALE", "Activation review is stale")
	case errors.Is(e, application.ErrInvalid), errors.Is(e, domain.ErrConfiguration):
		problem(w, r, 422, "HEALTH_FINANCE_POLICY_INVALID", "Geçersiz politika isteği")
	default:
		problem(w, r, 500, "INTERNAL_ERROR", "Beklenmeyen hata")
	}
}
func caller(r *http.Request, write bool, publish bool) (identity.RequestContext, error) {
	permission := identityapp.PermissionHealthFinancePolicyRead
	if write {
		permission = identityapp.PermissionHealthFinancePolicyDraft
	}
	if publish {
		permission = identityapp.PermissionHealthFinancePolicyPublish
	}
	var rc identity.RequestContext
	var e error
	if write {
		rc, e = identity.RequireStepUp(r.Context(), permission)
	} else {
		rc, e = identity.Require(r.Context(), permission)
	}
	if e != nil {
		return rc, e
	}
	if write && !rc.Has(identityapp.PermissionHealthFinancePolicyRead) {
		return rc, identity.ErrPermissionDenied
	}
	return rc, nil
}
func (h *Handler) auth(w http.ResponseWriter, r *http.Request, write, publish bool) (identity.RequestContext, bool) {
	rc, e := caller(r, write, publish)
	if e != nil {
		fail(w, r, e)
		return rc, false
	}
	return rc, true
}
func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, e := uuid.Parse(chi.URLParam(r, name))
	if e != nil || id == uuid.Nil {
		return uuid.Nil, application.ErrNotFound
	}
	return id, nil
}
func pagination(r *http.Request) (uuid.UUID, int, error) {
	q := r.URL.Query()
	if len(q) > 2 {
		return uuid.Nil, 0, application.ErrInvalid
	}
	for k := range q {
		if k != "cursor" && k != "limit" || len(q[k]) != 1 {
			return uuid.Nil, 0, application.ErrInvalid
		}
	}
	n := 50
	if q.Has("limit") {
		var e error
		n, e = strconv.Atoi(q.Get("limit"))
		if e != nil || n < 1 || n > 100 {
			return uuid.Nil, 0, application.ErrInvalid
		}
	}
	var cur uuid.UUID
	if q.Has("cursor") {
		var e error
		cur, e = uuid.Parse(q.Get("cursor"))
		if e != nil || cur == uuid.Nil {
			return uuid.Nil, 0, application.ErrInvalid
		}
	}
	return cur, n, nil
}

var tag = regexp.MustCompile(`^"(none|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})"$`)

func ifMatch(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	values := r.Header.Values("If-Match")
	if len(values) != 1 || !tag.MatchString(values[0]) {
		problem(w, r, 428, "IF_MATCH_REQUIRED", "If-Match başlığı gerekli")
		return uuid.Nil, false
	}
	raw := strings.Trim(values[0], `"`)
	if raw == "none" {
		return uuid.Nil, true
	}
	id, e := uuid.Parse(raw)
	if e != nil || id == uuid.Nil {
		problem(w, r, 428, "IF_MATCH_REQUIRED", "If-Match başlığı gerekli")
		return uuid.Nil, false
	}
	return id, true
}
func commandKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	values := r.Header.Values("Idempotency-Key")
	if len(values) != 1 || len(values[0]) < 16 || len(values[0]) > 128 || strings.TrimSpace(values[0]) != values[0] {
		problem(w, r, 400, "IDEMPOTENCY_KEY_INVALID", "Idempotency-Key geçersiz")
		return "", false
	}
	return values[0], true
}

func checkObject(d *json.Decoder) error {
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return application.ErrInvalid
	}
	seen := map[string]bool{}
	for d.More() {
		t, e = d.Token()
		if e != nil {
			return application.ErrInvalid
		}
		k, ok := t.(string)
		if !ok || seen[k] {
			return application.ErrInvalid
		}
		seen[k] = true
		if e = checkValue(d); e != nil {
			return e
		}
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') {
		return application.ErrInvalid
	}
	return nil
}
func checkValue(d *json.Decoder) error {
	t, e := d.Token()
	if e != nil {
		return application.ErrInvalid
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return application.ErrInvalid
			}
			name, ok := k.(string)
			if !ok || seen[name] {
				return application.ErrInvalid
			}
			seen[name] = true
			if e = checkValue(d); e != nil {
				return e
			}
		}
		_, e = d.Token()
		return e
	case json.Delim('['):
		for d.More() {
			if e = checkValue(d); e != nil {
				return e
			}
		}
		_, e = d.Token()
		return e
	}
	return nil
}
func decode(w http.ResponseWriter, r *http.Request, max int64, out any, required ...string) bool {
	if strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0])) != "application/json" {
		problem(w, r, 415, "UNSUPPORTED_MEDIA_TYPE", "İstek biçimi desteklenmiyor")
		return false
	}
	raw, e := io.ReadAll(io.LimitReader(r.Body, max+1))
	if e != nil {
		fail(w, r, application.ErrInvalid)
		return false
	}
	if int64(len(raw)) > max {
		problem(w, r, 413, "REQUEST_TOO_LARGE", "İstek çok büyük")
		return false
	}
	if !utf8.Valid(raw) {
		fail(w, r, application.ErrInvalid)
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if e = checkObject(d); e != nil || d.Decode(new(any)) != io.EOF {
		fail(w, r, application.ErrInvalid)
		return false
	}
	var fields map[string]json.RawMessage
	if e = json.Unmarshal(raw, &fields); e != nil {
		fail(w, r, application.ErrInvalid)
		return false
	}
	for _, k := range required {
		v, ok := fields[k]
		if !ok || bytes.Equal(v, []byte("null")) && k != "payerId" && k != "currency" && k != "currencySelector" {
			fail(w, r, application.ErrInvalid)
			return false
		}
	}
	if v, ok := fields["sourceEvidence"]; ok && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		fail(w, r, application.ErrInvalid)
		return false
	}
	if v, ok := fields["supportedSourceEvidenceVersion"]; ok && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		fail(w, r, application.ErrInvalid)
		return false
	}
	if v, ok := fields["supportedAdmissionContextVersion"]; ok && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		fail(w, r, application.ErrInvalid)
		return false
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(out); e != nil || d.Decode(new(any)) != io.EOF {
		fail(w, r, application.ErrInvalid)
		return false
	}
	return true
}

type fieldJSON struct {
	Key           domain.Key     `json:"key"`
	Kind          domain.Kind    `json:"kind"`
	Scopes        []domain.Scope `json:"scopes"`
	Consumer      string         `json:"consumer"`
	DateBasis     string         `json:"dateBasis"`
	CurrencyBasis string         `json:"currencyBasis"`
	DefaultValue  string         `json:"defaultValue"`
	Minimum       string         `json:"minimum"`
	Maximum       string         `json:"maximum"`
}
type contentJSON struct {
	ContentVersionID string                       `json:"contentVersionId"`
	Key              domain.Key                   `json:"key"`
	Kind             domain.Kind                  `json:"kind"`
	Scope            domain.Scope                 `json:"scope"`
	PayerID          *string                      `json:"payerId"`
	Currency         *string                      `json:"currency"`
	Value            string                       `json:"value"`
	AuthorID         string                       `json:"authorId"`
	SourceEvidence   []application.SourceEvidence `json:"sourceEvidence"`
	SourceCoverage   string                       `json:"sourceCoverage"`
}
type intervalJSON struct {
	contentJSON
	EffectiveFrom string  `json:"effectiveFrom"`
	EffectiveTo   *string `json:"effectiveTo"`
}
type scheduleJSON struct {
	ScheduleRevisionID string         `json:"scheduleRevisionId"`
	ExpectedHeadID     *string        `json:"expectedHeadId"`
	HeadRevisionID     *string        `json:"headRevisionId"`
	AuthorID           string         `json:"authorId"`
	Published          bool           `json:"published"`
	Entries            []intervalJSON `json:"entries"`
}

func contentBody(c application.ContentView) contentJSON {
	r := c.Record
	f, _ := domain.Lookup(r.Key)
	evidence := c.SourceEvidence
	if evidence == nil {
		evidence = []application.SourceEvidence{}
	}
	return contentJSON{ContentVersionID: r.ContentVersionID.String(), Key: r.Key, Kind: f.Kind, Scope: r.Scope, PayerID: id(r.PayerID), Currency: nullable(r.Currency), Value: r.Value, AuthorID: c.AuthorID.String(), SourceEvidence: evidence, SourceCoverage: application.SourceCoverage(evidence)}
}
func scheduleBody(v application.ScheduleView) scheduleJSON {
	out := scheduleJSON{ScheduleRevisionID: v.Schedule.RevisionID.String(), ExpectedHeadID: id(v.ExpectedHeadID), HeadRevisionID: id(v.HeadRevisionID), AuthorID: v.AuthorID.String(), Published: v.Published, Entries: []intervalJSON{}}
	for _, r := range v.Schedule.Records {
		out.Entries = append(out.Entries, intervalJSON{contentJSON: contentBody(application.ContentView{Record: r}), EffectiveFrom: r.From, EffectiveTo: nullable(r.To)})
	}
	return out
}

// Schedule records do not carry content authors; hydrate them through the authorized content read.
func (h *Handler) scheduleBody(v application.ScheduleView) scheduleJSON {
	out := scheduleBody(v)
	for i := range out.Entries {
		if i < len(v.ContentAuthors) {
			out.Entries[i].AuthorID = v.ContentAuthors[i].String()
		}
		if i < len(v.ContentEvidence) {
			out.Entries[i].SourceEvidence = v.ContentEvidence[i]
			if out.Entries[i].SourceEvidence == nil {
				out.Entries[i].SourceEvidence = []application.SourceEvidence{}
			}
			out.Entries[i].SourceCoverage = application.SourceCoverage(out.Entries[i].SourceEvidence)
		}
	}
	return out
}
func (h *Handler) registry(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	_, e := h.Service.ReadHead(r.Context(), rc)
	if e != nil && !errors.Is(e, application.ErrNotFound) {
		fail(w, r, e)
		return
	}
	fields := []fieldJSON{}
	for _, f := range domain.Registry() {
		fields = append(fields, fieldJSON{f.Key, f.Kind, f.Scopes, f.Consumer, f.DateBasis, f.CurrencyBasis, f.Default, f.Minimum, f.Maximum})
	}
	respond(w, 200, map[string]any{"fields": fields})
}
func (h *Handler) head(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	v, e := h.Service.ReadHead(r.Context(), rc)
	if errors.Is(e, application.ErrNotFound) {
		w.Header().Set("ETag", `"none"`)
		respond(w, 200, map[string]any{"headRevisionId": nil, "schedule": nil})
		return
	}
	if e != nil {
		fail(w, r, e)
		return
	}
	body := h.scheduleBody(v)
	w.Header().Set("ETag", `"`+v.HeadRevisionID.String()+`"`)
	respond(w, 200, map[string]any{"headRevisionId": v.HeadRevisionID.String(), "schedule": body})
}
func (h *Handler) schedule(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	scheduleID, e := pathID(r, "scheduleId")
	if e != nil {
		fail(w, r, e)
		return
	}
	v, e := h.Service.ReadSchedule(r.Context(), rc, scheduleID)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, h.scheduleBody(v))
}
func (h *Handler) content(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	contentID, e := pathID(r, "contentId")
	if e != nil {
		fail(w, r, e)
		return
	}
	c, e := h.Service.ReadContent(r.Context(), rc, contentID)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, contentBody(c))
}
func (h *Handler) schedules(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	before, limit, e := pagination(r)
	if e != nil {
		fail(w, r, e)
		return
	}
	page, e := h.Service.ListSchedules(r.Context(), rc, before, limit)
	if e != nil {
		fail(w, r, e)
		return
	}
	items := []any{}
	for _, x := range page.Items {
		items = append(items, map[string]any{"scheduleRevisionId": x.ID.String(), "expectedHeadId": id(x.ExpectedHeadID), "authorId": x.AuthorID.String(), "published": x.Published, "entryCount": x.EntryCount, "createdAt": x.CreatedAt})
	}
	respond(w, 200, map[string]any{"items": items, "nextCursor": id(page.NextCursor)})
}
func (h *Handler) contents(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	before, limit, e := pagination(r)
	if e != nil {
		fail(w, r, e)
		return
	}
	page, e := h.Service.ListContents(r.Context(), rc, before, limit)
	if e != nil {
		fail(w, r, e)
		return
	}
	items := []contentJSON{}
	for _, c := range page.Items {
		items = append(items, contentBody(c))
	}
	respond(w, 200, map[string]any{"items": items, "nextCursor": id(page.NextCursor)})
}
func (h *Handler) payers(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	before, limit, e := pagination(r)
	if e != nil {
		fail(w, r, e)
		return
	}
	page, e := h.Service.ListPayers(r.Context(), rc, before, limit)
	if e != nil {
		fail(w, r, e)
		return
	}
	items := []any{}
	for _, p := range page.Items {
		items = append(items, map[string]any{"payerId": p.ID.String(), "displayName": p.DisplayName})
	}
	respond(w, 200, map[string]any{"items": items, "nextCursor": id(page.NextCursor)})
}
func (h *Handler) preview(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	sid, e := pathID(r, "scheduleId")
	if e != nil {
		fail(w, r, e)
		return
	}
	q := r.URL.Query()
	for k, v := range q {
		if k != "businessDate" && k != "currency" && k != "payerId" || len(v) != 1 {
			fail(w, r, application.ErrInvalid)
			return
		}
	}
	if q.Has("payerId") && q.Get("payerId") == "" {
		fail(w, r, application.ErrInvalid)
		return
	}
	c := domain.Context{TenantID: rc.TenantID, BusinessDate: q.Get("businessDate"), Currency: q.Get("currency")}
	if raw := q.Get("payerId"); raw != "" {
		c.PayerID, e = uuid.Parse(raw)
		if e != nil || c.PayerID == uuid.Nil {
			fail(w, r, application.ErrInvalid)
			return
		}
	}
	decisions, e := h.Service.PreviewSchedule(r.Context(), rc, sid, c)
	if e != nil {
		fail(w, r, e)
		return
	}
	items := []any{}
	for _, d := range decisions {
		p := d.Provenance
		items = append(items, map[string]any{"key": d.Key, "kind": d.Value.Kind, "value": d.Value.String(), "currency": nullable(d.Value.Currency), "scope": p.Scope, "origin": p.Origin, "contentVersionId": id(p.ContentVersionID), "effectiveFrom": nullable(p.EffectiveFrom), "effectiveTo": nullable(p.EffectiveTo), "businessDate": p.BusinessDate, "payerId": id(p.PayerID)})
	}
	respond(w, 200, map[string]any{"scheduleRevisionId": sid.String(), "decisions": items})
}

type createRequest struct {
	Key                              *domain.Key                  `json:"key"`
	Scope                            *domain.Scope                `json:"scope"`
	PayerID                          *string                      `json:"payerId"`
	Currency                         *string                      `json:"currency"`
	Value                            *string                      `json:"value"`
	ReasonCode                       *string                      `json:"reasonCode"`
	SourceEvidence                   []application.SourceEvidence `json:"sourceEvidence"`
	SupportedSourceEvidenceVersion   *int                         `json:"supportedSourceEvidenceVersion"`
	SupportedAdmissionContextVersion *int                         `json:"supportedAdmissionContextVersion"`
}
type submitEntry struct {
	ContentVersionID *string         `json:"contentVersionId"`
	EffectiveFrom    *string         `json:"effectiveFrom"`
	EffectiveTo      json.RawMessage `json:"effectiveTo"`
}
type submitRequest struct {
	Entries                          *[]submitEntry `json:"entries"`
	ReasonCode                       *string        `json:"reasonCode"`
	SupportedAdmissionContextVersion *int           `json:"supportedAdmissionContextVersion"`
}
type publishRequest struct {
	ReasonCode                       *string `json:"reasonCode"`
	SupportedSourceEvidenceVersion   *int    `json:"supportedSourceEvidenceVersion"`
	SupportedAdmissionContextVersion *int    `json:"supportedAdmissionContextVersion"`
}

func commandResult(w http.ResponseWriter, status int, out application.CommandResult) {
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, status, map[string]any{"contentVersionId": id(out.ContentVersionID), "scheduleRevisionId": id(out.ScheduleRevisionID), "headRevisionId": id(out.HeadRevisionID)})
}
func (h *Handler) createContent(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, true, false)
	if !ok {
		return
	}
	key, ok := commandKey(w, r)
	if !ok {
		return
	}
	var in createRequest
	if !decode(w, r, 8192, &in, "key", "scope", "payerId", "currency", "value", "reasonCode") {
		return
	}
	if in.Key == nil || in.Scope == nil || in.Value == nil || in.ReasonCode == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	c := application.ContentInput{Key: *in.Key, Scope: *in.Scope, Value: *in.Value, SourceEvidence: in.SourceEvidence}
	if in.Currency != nil {
		c.Currency = *in.Currency
	}
	if in.PayerID != nil {
		var e error
		c.PayerID, e = uuid.Parse(*in.PayerID)
		if e != nil || c.PayerID == uuid.Nil {
			fail(w, r, application.ErrInvalid)
			return
		}
	}
	out, e := h.Service.CreateContent(r.Context(), rc, application.CreateContentCommand{Content: c, Key: key, ReasonCode: *in.ReasonCode, SupportedSourceEvidenceVersion: in.SupportedSourceEvidenceVersion, SupportedAdmissionContextVersion: in.SupportedAdmissionContextVersion})
	if e != nil {
		fail(w, r, e)
		return
	}
	commandResult(w, 201, out)
}
func (h *Handler) submit(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, true, false)
	if !ok {
		return
	}
	expected, ok := ifMatch(w, r)
	if !ok {
		return
	}
	key, ok := commandKey(w, r)
	if !ok {
		return
	}
	var in submitRequest
	if !decode(w, r, 262144, &in, "entries", "reasonCode") {
		return
	}
	if in.Entries == nil || in.ReasonCode == nil || len(*in.Entries) > 1000 {
		fail(w, r, application.ErrInvalid)
		return
	}
	entries := make([]application.IntervalInput, 0, len(*in.Entries))
	for _, x := range *in.Entries {
		if x.ContentVersionID == nil || x.EffectiveFrom == nil || len(x.EffectiveTo) == 0 {
			fail(w, r, application.ErrInvalid)
			return
		}
		id, e := uuid.Parse(*x.ContentVersionID)
		if e != nil || id == uuid.Nil {
			fail(w, r, application.ErrInvalid)
			return
		}
		item := application.IntervalInput{ContentVersionID: id, From: *x.EffectiveFrom}
		if !bytes.Equal(x.EffectiveTo, []byte("null")) {
			if e = json.Unmarshal(x.EffectiveTo, &item.To); e != nil {
				fail(w, r, application.ErrInvalid)
				return
			}
		}
		entries = append(entries, item)
	}
	out, e := h.Service.SubmitSchedule(r.Context(), rc, application.SubmitScheduleCommand{ExpectedHeadID: expected, Entries: entries, Key: key, ReasonCode: *in.ReasonCode, SupportedAdmissionContextVersion: in.SupportedAdmissionContextVersion})
	if e != nil {
		fail(w, r, e)
		return
	}
	commandResult(w, 201, out)
}
func (h *Handler) publish(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, true, true)
	if !ok {
		return
	}
	sid, e := pathID(r, "scheduleId")
	if e != nil {
		fail(w, r, e)
		return
	}
	expected, ok := ifMatch(w, r)
	if !ok {
		return
	}
	key, ok := commandKey(w, r)
	if !ok {
		return
	}
	var in publishRequest
	if !decode(w, r, 8192, &in, "reasonCode") {
		return
	}
	if in.ReasonCode == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, e := h.Service.PublishSchedule(r.Context(), rc, application.PublishScheduleCommand{ScheduleID: sid, ExpectedHeadID: expected, Key: key, ReasonCode: *in.ReasonCode, SupportedSourceEvidenceVersion: in.SupportedSourceEvidenceVersion, SupportedAdmissionContextVersion: in.SupportedAdmissionContextVersion})
	if e != nil {
		fail(w, r, e)
		return
	}
	commandResult(w, 200, out)
}
