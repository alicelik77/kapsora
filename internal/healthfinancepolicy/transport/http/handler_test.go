package policyhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
)

type stubRepository struct{ create, submit, publish, read int }

func (s *stubRepository) CreateContent(_ context.Context, _ identity.RequestContext, _ application.CreateContentCommand) (application.CommandResult, error) {
	s.create++
	return application.CommandResult{ContentVersionID: uuid.New()}, nil
}
func (s *stubRepository) SubmitSchedule(_ context.Context, _ identity.RequestContext, _ application.SubmitScheduleCommand) (application.CommandResult, error) {
	s.submit++
	return application.CommandResult{ScheduleRevisionID: uuid.New()}, nil
}
func (s *stubRepository) PublishSchedule(_ context.Context, _ identity.RequestContext, _ application.PublishScheduleCommand) (application.CommandResult, error) {
	s.publish++
	return application.CommandResult{HeadRevisionID: uuid.New()}, nil
}
func (s *stubRepository) ReadHead(context.Context, identity.RequestContext) (application.ScheduleView, error) {
	s.read++
	return application.ScheduleView{}, application.ErrNotFound
}
func (s *stubRepository) ReadSchedule(context.Context, identity.RequestContext, uuid.UUID) (application.ScheduleView, error) {
	return application.ScheduleView{}, application.ErrNotFound
}
func setup() (http.Handler, *stubRepository) {
	s := &stubRepository{}
	r := chi.NewRouter()
	NewHandler(application.NewService(s)).Routes(r)
	return r, s
}
func request(method, path, body string, permissions ...string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	p := map[string]struct{}{}
	for _, x := range permissions {
		p[x] = struct{}{}
	}
	rc := identity.RequestContext{TenantID: uuid.New(), Principal: identity.Principal{ActorID: uuid.New(), ActorType: identity.ActorHuman}, MembershipID: uuid.New(), Permissions: p, StepUpValid: true}
	r = r.WithContext(identity.WithRequestContext(r.Context(), rc))
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "0123456789abcdef")
	}
	return r
}
func TestRegistryAndEmptyHeadRequireRead(t *testing.T) {
	h, s := setup()
	for _, path := range []string{"/registry", "/head"} {
		prior := s.read
		w := httptest.NewRecorder()
		h.ServeHTTP(w, request("GET", path, ""))
		if w.Code != 403 {
			t.Fatalf("%s denied: %d", path, w.Code)
		}
		if s.read != prior {
			t.Fatal("unauthorized read reached service")
		}
		w = httptest.NewRecorder()
		h.ServeHTTP(w, request("GET", path, "", identityapp.PermissionHealthFinancePolicyRead))
		if w.Code != 200 {
			t.Fatalf("%s allowed: %d %s", path, w.Code, w.Body.String())
		}
		if path == "/head" && (w.Header().Get("ETag") != `"none"` || !strings.Contains(w.Body.String(), `"headRevisionId":null`)) {
			t.Fatal("empty head projection")
		}
	}
}
func TestStrictCommandsAndNullableContent(t *testing.T) {
	h, s := setup()
	read := identityapp.PermissionHealthFinancePolicyRead
	draft := identityapp.PermissionHealthFinancePolicyDraft
	valid := `{"key":"health.inpatient.backdate_days","scope":"tenant","payerId":null,"currency":null,"value":"8","reasonCode":"OPERATING_REQUIREMENT"}`
	cases := []struct {
		body   string
		status int
	}{
		{valid, 201},
		{`{"key":"health.inpatient.backdate_days","key":"health.inpatient.future_days","scope":"tenant","payerId":null,"currency":null,"value":"8","reasonCode":"OPERATING_REQUIREMENT"}`, 422},
		{`{"key":"health.inpatient.backdate_days","scope":"tenant","payerId":null,"currency":null,"value":8,"reasonCode":"OPERATING_REQUIREMENT"}`, 422},
		{`{"key":"health.inpatient.backdate_days","scope":"tenant","payerId":null,"currency":null,"value":"8","reasonCode":"OPERATING_REQUIREMENT","tenantId":"x"}`, 422},
		{`{"key":"health.inpatient.backdate_days","scope":"tenant","currency":null,"value":"8","reasonCode":"OPERATING_REQUIREMENT"}`, 422},
	}
	for i, c := range cases {
		r := request("POST", "/contents", c.body, read, draft)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.status {
			t.Fatalf("case %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if s.create != 1 {
		t.Fatalf("service calls %d", s.create)
	}
	large := request("POST", "/contents", strings.Repeat(" ", 8193), read, draft)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, large)
	if w.Code != 413 {
		t.Fatalf("large: %d", w.Code)
	}
}

func TestSourceEvidenceHTTPRequiresAcknowledgementAndRejectsUnknownFields(t *testing.T) {
	h, s := setup()
	p := []string{identityapp.PermissionHealthFinancePolicyRead, identityapp.PermissionHealthFinancePolicyDraft}
	evidence := `{"sourceId":"MEDIGAP-1.9","title":"Facility guide","revision":"1.9","sha256":"` + strings.Repeat("a", 64) + `","locator":"physical page 19","sourceRuleId":"MED-BATCH-001","basis":"PROJECT_BASELINE"}`
	base := `{"key":"health.inpatient.backdate_days","scope":"tenant","payerId":null,"currency":null,"value":"10","reasonCode":"OPERATING_REQUIREMENT","sourceEvidence":[` + evidence + `]`
	for _, tc := range []struct {
		body   string
		status int
	}{
		{base + `}`, 422},
		{base + `,"supportedSourceEvidenceVersion":1}`, 201},
		{strings.Replace(base, `"basis":"PROJECT_BASELINE"`, `"basis":"PROJECT_BASELINE","approved":true`, 1) + `,"supportedSourceEvidenceVersion":1}`, 422},
		{strings.Replace(base, `"basis":"PROJECT_BASELINE"`, `"basis":"PROJECT_BASELINE","note":null`, 1) + `,"supportedSourceEvidenceVersion":1}`, 422},
		{base + `,"supportedSourceEvidenceVersion":null}`, 422},
		{strings.Replace(base, `"sourceEvidence":[`+evidence+`]`, `"sourceEvidence":null`, 1) + `,"supportedSourceEvidenceVersion":1}`, 422},
		{base + `,"supportedSourceEvidenceVersion":2}`, 422},
		{strings.Replace(base, `"title":"Facility guide"`, `"title":"`+string([]byte{0xff})+`"`, 1) + `,"supportedSourceEvidenceVersion":1}`, 422},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, request("POST", "/contents", tc.body, p...))
		if w.Code != tc.status {
			t.Fatalf("status %d, want %d: %s", w.Code, tc.status, w.Body.String())
		}
	}
	if s.create != 1 {
		t.Fatalf("unexpected create calls: %d", s.create)
	}
}
func TestSubmitNestedStrictnessAndIfMatch(t *testing.T) {
	h, s := setup()
	p := []string{identityapp.PermissionHealthFinancePolicyRead, identityapp.PermissionHealthFinancePolicyDraft}
	sid := uuid.New().String()
	body := `{"entries":[{"contentVersionId":"` + sid + `","effectiveFrom":"2026-01-01","effectiveTo":null}],"reasonCode":"OPERATING_REQUIREMENT"}`
	r := request("POST", "/schedules", body, p...)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 428 {
		t.Fatalf("missing If-Match: %d", w.Code)
	}
	for _, tag := range []string{"*", `W/"none"`, `"none", "none"`} {
		r = request("POST", "/schedules", body, p...)
		r.Header.Set("If-Match", tag)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 428 {
			t.Fatalf("tag %s: %d", tag, w.Code)
		}
	}
	invalid := []string{
		`{"entries":[{"contentVersionId":"` + sid + `","effectiveFrom":"2026-01-01"}],"reasonCode":"OPERATING_REQUIREMENT"}`,
		`{"entries":[{"contentVersionId":"` + sid + `","effectiveFrom":"2026-01-01","effectiveTo":null,"effectiveTo":null}],"reasonCode":"OPERATING_REQUIREMENT"}`,
		`{"entries":[{"contentVersionId":"` + sid + `","effectiveFrom":"2026-01-01","effectiveTo":null,"value":"9"}],"reasonCode":"OPERATING_REQUIREMENT"}`,
	}
	for _, b := range invalid {
		r = request("POST", "/schedules", b, p...)
		r.Header.Set("If-Match", `"none"`)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 422 {
			t.Fatalf("invalid nested: %d %s", w.Code, w.Body.String())
		}
	}
	r = request("POST", "/schedules", body, p...)
	r.Header.Set("If-Match", `"none"`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 201 || s.submit != 1 {
		t.Fatalf("valid submit: %d calls %d", w.Code, s.submit)
	}
}
