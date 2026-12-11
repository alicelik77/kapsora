package policyhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
)

// The real repository's authority, transaction and CAS behavior is covered by its
// database tests. This fake checks that the transport preserves its typed results.
type contractRepository struct {
	tenant, scheduleID, contentID, authorID, contentAuthorID, headID uuid.UUID
	denied                                                           bool
	publication                                                      *application.CommandResult
}

func (f *contractRepository) authorized(rc identity.RequestContext) error {
	if f.denied {
		return identity.ErrPermissionDenied
	}
	if rc.TenantID != f.tenant {
		return application.ErrNotFound
	}
	return nil
}
func (f *contractRepository) view() application.ScheduleView {
	return application.ScheduleView{
		Schedule: domain.Schedule{TenantID: f.tenant, RevisionID: f.scheduleID, Records: []domain.Record{{
			TenantID: f.tenant, ContentVersionID: f.contentID, Key: domain.BackdateDays,
			Scope: domain.Tenant, Value: "8", From: "2026-01-01", To: "2026-02-01",
		}}}, AuthorID: f.authorID, ContentAuthors: []uuid.UUID{f.contentAuthorID}, HeadRevisionID: f.headID,
	}
}
func (f *contractRepository) CreateContent(context.Context, identity.RequestContext, application.CreateContentCommand) (application.CommandResult, error) {
	return application.CommandResult{}, application.ErrInvalid
}
func (f *contractRepository) SubmitSchedule(context.Context, identity.RequestContext, application.SubmitScheduleCommand) (application.CommandResult, error) {
	return application.CommandResult{}, application.ErrInvalid
}
func (f *contractRepository) PublishSchedule(_ context.Context, rc identity.RequestContext, c application.PublishScheduleCommand) (application.CommandResult, error) {
	if err := f.authorized(rc); err != nil {
		return application.CommandResult{}, err
	}
	if f.publication != nil {
		out := *f.publication
		out.Replayed = true
		return out, nil
	}
	if rc.Principal.ActorID == f.authorID || rc.Principal.ActorID == f.contentAuthorID {
		return application.CommandResult{}, application.ErrMakerCheckerSame
	}
	if c.ExpectedHeadID != f.headID {
		return application.CommandResult{}, application.ErrStale
	}
	out := application.CommandResult{ScheduleRevisionID: f.scheduleID, HeadRevisionID: f.scheduleID}
	f.publication = &out
	f.headID = f.scheduleID
	return out, nil
}
func (f *contractRepository) ReadHead(_ context.Context, rc identity.RequestContext) (application.ScheduleView, error) {
	if err := f.authorized(rc); err != nil {
		return application.ScheduleView{}, err
	}
	if f.headID == uuid.Nil {
		return application.ScheduleView{}, application.ErrNotFound
	}
	v := f.view()
	v.Published = true
	return v, nil
}
func (f *contractRepository) ReadSchedule(_ context.Context, rc identity.RequestContext, id uuid.UUID) (application.ScheduleView, error) {
	if err := f.authorized(rc); err != nil {
		return application.ScheduleView{}, err
	}
	if id != f.scheduleID {
		return application.ScheduleView{}, application.ErrNotFound
	}
	return f.view(), nil
}
func (f *contractRepository) ReadContent(_ context.Context, rc identity.RequestContext, id uuid.UUID) (application.ContentView, error) {
	if err := f.authorized(rc); err != nil {
		return application.ContentView{}, err
	}
	if id != f.contentID {
		return application.ContentView{}, application.ErrNotFound
	}
	return application.ContentView{Record: f.view().Schedule.Records[0], AuthorID: f.contentAuthorID}, nil
}
func (f *contractRepository) ListContents(_ context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (application.Page[application.ContentView], error) {
	if err := f.authorized(rc); err != nil {
		return application.Page[application.ContentView]{}, err
	}
	if before != uuid.Nil {
		return application.Page[application.ContentView]{Items: []application.ContentView{}}, nil
	}
	c, _ := f.ReadContent(context.Background(), rc, f.contentID)
	return application.Page[application.ContentView]{Items: []application.ContentView{c}, NextCursor: f.contentID}, nil
}
func (f *contractRepository) ListSchedules(_ context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (application.Page[application.ScheduleSummary], error) {
	if err := f.authorized(rc); err != nil {
		return application.Page[application.ScheduleSummary]{}, err
	}
	if before != uuid.Nil {
		return application.Page[application.ScheduleSummary]{Items: []application.ScheduleSummary{}}, nil
	}
	return application.Page[application.ScheduleSummary]{Items: []application.ScheduleSummary{{ID: f.scheduleID, AuthorID: f.authorID, EntryCount: 1, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}}, NextCursor: f.scheduleID}, nil
}
func (f *contractRepository) ListPayers(_ context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (application.Page[application.PayerOption], error) {
	if err := f.authorized(rc); err != nil {
		return application.Page[application.PayerOption]{}, err
	}
	return application.Page[application.PayerOption]{Items: []application.PayerOption{}}, nil
}
func (f *contractRepository) PreviewSchedule(_ context.Context, rc identity.RequestContext, id uuid.UUID, c domain.Context) ([]domain.Decision, error) {
	if err := f.authorized(rc); err != nil {
		return nil, err
	}
	if id != f.scheduleID {
		return nil, application.ErrNotFound
	}
	if c.PayerID != uuid.Nil {
		return nil, application.ErrNotFound
	}
	return f.view().Schedule.Resolve(c, domain.BackdateDays)
}

func contractSetup() (http.Handler, *contractRepository, identity.RequestContext) {
	f := &contractRepository{tenant: uuid.New(), scheduleID: uuid.New(), contentID: uuid.New(), authorID: uuid.New(), contentAuthorID: uuid.New()}
	r := chi.NewRouter()
	NewHandler(application.NewService(f)).Routes(r)
	rc := identity.RequestContext{TenantID: f.tenant, Principal: identity.Principal{ActorID: uuid.New(), ActorType: identity.ActorHuman}, MembershipID: uuid.New(), Permissions: map[string]struct{}{
		identityapp.PermissionHealthFinancePolicyRead: {}, identityapp.PermissionHealthFinancePolicyDraft: {}, identityapp.PermissionHealthFinancePolicyPublish: {},
	}, StepUpValid: true}
	return r, f, rc
}
func contractRequest(method, path, body string, rc identity.RequestContext) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(identity.WithRequestContext(context.Background(), rc))
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "0123456789abcdef")
	}
	return r
}
func contractServe(t *testing.T, h http.Handler, r *http.Request, status int) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: status %d, want %d: %s", r.Method, r.URL.Path, w.Code, status, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	return w
}
func contractJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestContractReadProjectionAndTenantIsolation(t *testing.T) {
	h, f, rc := contractSetup()
	for _, path := range []string{"/registry", "/head", "/schedules", "/contents", "/payers", "/schedules/" + f.scheduleID.String(), "/contents/" + f.contentID.String(), "/schedules/" + f.scheduleID.String() + "/preview?businessDate=2026-01-31&currency=TRY"} {
		contractServe(t, h, contractRequest("GET", path, "", rc), 200)
	}
	head := contractJSON(t, contractServe(t, h, contractRequest("GET", "/head", "", rc), 200))
	if head["headRevisionId"] != nil {
		t.Fatal("empty head must project null")
	}
	if w := contractServe(t, h, contractRequest("GET", "/head", "", rc), 200); w.Header().Get("ETag") != `"none"` {
		t.Fatal("empty head ETag")
	}
	schedule := contractJSON(t, contractServe(t, h, contractRequest("GET", "/schedules/"+f.scheduleID.String(), "", rc), 200))
	entries := schedule["entries"].([]any)
	entry := entries[0].(map[string]any)
	if entry["authorId"] != f.contentAuthorID.String() || entry["effectiveTo"] != "2026-02-01" {
		t.Fatalf("interval projection: %v", entry)
	}
	for _, path := range []string{"/schedules/" + uuid.New().String(), "/contents/" + uuid.New().String(), "/schedules/" + uuid.New().String() + "/preview?businessDate=2026-01-31&currency=TRY"} {
		contractServe(t, h, contractRequest("GET", path, "", rc), 404)
	}
	foreign := rc
	foreign.TenantID = uuid.New()
	for _, path := range []string{"/schedules/" + f.scheduleID.String(), "/contents/" + f.contentID.String()} {
		contractServe(t, h, contractRequest("GET", path, "", foreign), 404)
	}
	f.denied = true
	for _, path := range []string{"/registry", "/head", "/schedules", "/contents", "/payers", "/schedules/" + f.scheduleID.String(), "/contents/" + f.contentID.String()} {
		contractServe(t, h, contractRequest("GET", path, "", rc), 403)
	}
}

func TestContractPublishConflictAndAuthorizedReplayAfterHeadAdvance(t *testing.T) {
	h, f, rc := contractSetup()
	body := `{"reasonCode":"OPERATING_REQUIREMENT"}`
	path := "/schedules/" + f.scheduleID.String() + "/publish"
	makeRequest := func(actor uuid.UUID) *http.Request {
		who := rc
		who.Principal.ActorID = actor
		r := contractRequest("POST", path, body, who)
		r.Header.Set("If-Match", `"none"`)
		return r
	}
	contractServe(t, h, makeRequest(f.authorID), 409)
	contractServe(t, h, makeRequest(f.contentAuthorID), 409)
	first := contractServe(t, h, makeRequest(rc.Principal.ActorID), 200)
	if first.Header().Get("Idempotent-Replayed") != "" {
		t.Fatal("first publication marked replay")
	}
	result := contractJSON(t, first)
	f.headID = uuid.New() // exact receipt retry remains valid after another publication
	replay := contractServe(t, h, makeRequest(rc.Principal.ActorID), 200)
	if replay.Header().Get("Idempotent-Replayed") != "true" || contractJSON(t, replay)["headRevisionId"] != result["headRevisionId"] {
		t.Fatal("original receipt not preserved")
	}
	f.denied = true
	contractServe(t, h, makeRequest(rc.Principal.ActorID), 403)
}
