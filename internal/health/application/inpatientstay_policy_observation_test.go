package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/health/application"
	healthgw "github.com/celikbros/kapsora/internal/health/infrastructure/gateway"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	healthhttp "github.com/celikbros/kapsora/internal/health/transport/http"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policydomain "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	policyrepo "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

type admissionPolicyAuthority struct{}

func (admissionPolicyAuthority) CheckTx(context.Context, pgx.Tx, identity.RequestContext, string) error {
	return nil
}

func publishAdmissionWindow(t *testing.T, f *stayFixture, backdate, future int) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	service := policyapp.NewService(policyrepo.NewPublicationRepository(f.pool, admissionPolicyAuthority{}))
	suffix := uuid.NewString()[:8]
	makerActor := f.h.CreateActor("stay-policy-maker-"+suffix, "Stay Policy Maker")
	checkerActor := f.h.CreateActor("stay-policy-checker-"+suffix, "Stay Policy Checker")
	maker := identity.RequestContext{TenantID: f.tenant, Principal: identity.Principal{ActorID: makerActor}, MembershipID: f.h.CreateMembership(f.tenant, makerActor)}
	checker := identity.RequestContext{TenantID: f.tenant, Principal: identity.Principal{ActorID: checkerActor}, MembershipID: f.h.CreateMembership(f.tenant, checkerActor)}
	values := []struct {
		key   policydomain.Key
		value int
	}{{policydomain.BackdateDays, backdate}, {policydomain.FutureDays, future}}
	entries := make([]policyapp.IntervalInput, 0, len(values))
	for _, item := range values {
		result, err := service.CreateContent(ctx, maker, policyapp.CreateContentCommand{
			Content: policyapp.ContentInput{Key: item.key, Scope: policydomain.Tenant, Value: fmtInt(item.value)},
			Key:     uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatalf("policy content: %v", err)
		}
		entries = append(entries, policyapp.IntervalInput{ContentVersionID: result.ContentVersionID, From: "2026-01-01"})
	}
	var expected uuid.UUID
	if head, err := service.ReadHead(ctx, maker); err == nil {
		expected = head.HeadRevisionID
	}
	proposal, err := service.SubmitSchedule(ctx, maker, policyapp.SubmitScheduleCommand{ExpectedHeadID: expected, Entries: entries, Key: uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatalf("policy schedule: %v", err)
	}
	published, err := service.PublishSchedule(ctx, checker, policyapp.PublishScheduleCommand{ScheduleID: proposal.ScheduleRevisionID, ExpectedHeadID: expected, Key: uuid.NewString(), ReasonCode: "CORRECT_CONFIGURATION"})
	if err != nil {
		t.Fatalf("policy publish: %v", err)
	}
	return published.HeadRevisionID
}

func fmtInt(n int) string { return strconv.Itoa(n) }

func createAuditDetail(t *testing.T, f *stayFixture, stayID uuid.UUID) map[string]any {
	t.Helper()
	var raw []byte
	err := f.h.Admin.QueryRow(context.Background(), `SELECT detail_json FROM audit.event WHERE tenant_id=$1 AND action_code='inpatient_stay.create' AND resource_id=$2`, f.tenant, stayID).Scan(&raw)
	if err != nil {
		t.Fatalf("create audit: %v", err)
	}
	var detail map[string]any
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	return detail
}

func TestStayAdmissionShadowUsesRealPolicyAndLocalDate(t *testing.T) {
	f := newStayFixture(t)
	peer := &stayFixture{h: f.h, pool: f.pool, health: f.health, requests: f.requests, authorizations: f.authorizations, now: f.now}
	peer.seed(t)
	f.mu.Lock()
	f.now = time.Date(2026, 6, 15, 23, 30, 0, 0, time.UTC)
	f.mu.Unlock()
	peer.mu.Lock()
	peer.now = f.clock()
	peer.mu.Unlock()
	revision := publishAdmissionWindow(t, f, 2, 5)
	peerRevision := publishAdmissionWindow(t, peer, 4, 5)
	caseID := f.newCase(t, f.provider)
	view, err := f.createStay(t, caseID, 2, time.Date(2026, 6, 12, 20, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("legacy accepted admission: %v", err)
	}
	detail := createAuditDetail(t, f, view.Stay.ID)
	for key, want := range map[string]any{
		"policy_shadow_consumer":              "inpatient_stay.create",
		"policy_shadow_mode":                  "shadow",
		"policy_shadow_status":                "compared",
		"policy_shadow_revision_id":           revision.String(),
		"policy_shadow_actual_accepted":       true,
		"policy_shadow_local_actual_accepted": false,
		"policy_shadow_policy_accepted":       false,
		"policy_shadow_date_outcome_equal":    false,
	} {
		if got := detail[key]; got != want {
			t.Errorf("audit %s = %v, want %v", key, got, want)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1 AND id=$2`, f.tenant, view.Stay.ServiceRequestID); n != 1 {
		t.Errorf("request count = %d", n)
	}
	peerCase := peer.newCase(t, peer.provider)
	peerView, err := peer.createStay(t, peerCase, 2, time.Date(2026, 6, 12, 20, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("peer legacy accepted admission: %v", err)
	}
	peerDetail := createAuditDetail(t, peer, peerView.Stay.ID)
	if peerDetail["policy_shadow_revision_id"] != peerRevision.String() || peerDetail["policy_shadow_policy_accepted"] != true {
		t.Errorf("peer tenant policy result: %v", peerDetail)
	}
}

func TestStayAdmissionShadowUnavailableCannotChangeLegacyDecision(t *testing.T) {
	f := newStayFixture(t)
	f.h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Local' WHERE id=$1`, f.tenant)
	caseID := f.newCase(t, f.provider)
	view, err := f.createStay(t, caseID, 2, f.clock())
	if err != nil {
		t.Fatalf("legacy valid stay with invalid shadow zone: %v", err)
	}
	detail := createAuditDetail(t, f, view.Stay.ID)
	if detail["policy_shadow_status"] != "unavailable" {
		t.Fatalf("shadow status: %v", detail)
	}

	rejectedCase := f.newCase(t, f.provider)
	createAuditsBefore := f.count(t, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='inpatient_stay.create'`, f.tenant)
	requestsBefore := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1`, f.tenant)
	_, err = f.createStay(t, rejectedCase, 2, f.clock().AddDate(0, 0, -4))
	if !errors.Is(err, application.ErrAdmissionOutOfWindow) {
		t.Fatalf("legacy rejection: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1 AND case_id=$2`, f.tenant, rejectedCase); n != 0 {
		t.Errorf("rejected stay count = %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='inpatient_stay.create'`, f.tenant); n != createAuditsBefore {
		t.Errorf("create audit count changed after rejection: %d -> %d", createAuditsBefore, n)
	}
	if n := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1`, f.tenant); n != requestsBefore {
		t.Errorf("request count changed after rejection: %d -> %d", requestsBefore, n)
	}
}

func TestStayAdmissionPreservesSensitiveAndNullLegacySettings(t *testing.T) {
	f := newStayFixture(t)
	publishAdmissionWindow(t, f, 3, 30)
	f.h.AdminExec(`INSERT INTO platform.tenant_setting (tenant_id, setting_key, value_json, is_sensitive)
		VALUES ($1, $2, '1'::jsonb, true)`, f.tenant, application.SettingBackdateDays)
	caseID := f.newCase(t, f.provider)
	view, err := f.createStay(t, caseID, 2, f.clock().AddDate(0, 0, -1))
	if err != nil {
		t.Fatalf("sensitive legacy setting did not authorize: %v", err)
	}
	detail := createAuditDetail(t, f, view.Stay.ID)
	if _, exposed := detail["policy_shadow_backdate_equal"]; exposed {
		t.Errorf("sensitive field equality exposed: %v", detail)
	}
	if _, exposed := detail["policy_shadow_backdate_legacy_observed_matches_actual"]; exposed {
		t.Errorf("sensitive source comparison exposed: %v", detail)
	}
	if _, exposed := detail["policy_shadow_actual_backdate_days"]; exposed {
		t.Errorf("actual scalar exposed: %v", detail)
	}

	f.h.AdminExec(`UPDATE platform.tenant_setting SET value_json='null'::jsonb WHERE tenant_id=$1 AND setting_key=$2`, f.tenant, application.SettingBackdateDays)
	rejectedCase := f.newCase(t, f.provider)
	_, err = f.createStay(t, rejectedCase, 2, f.clock())
	if err == nil {
		t.Fatal("legacy SQL null unexpectedly accepted")
	}
	if n := f.count(t, `SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1 AND case_id=$2`, f.tenant, rejectedCase); n != 0 {
		t.Errorf("null setting stay count = %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1 AND person_id=$2`, f.tenant, f.person); n != 1 {
		t.Errorf("request count after null setting = %d", n)
	}
}

type admissionFailAudit struct{ audit.Recorder }

func (a admissionFailAudit) Record(ctx context.Context, tx pgx.Tx, event audit.Event) error {
	if event.ActionCode == "inpatient_stay.create" {
		return errors.New("synthetic stay audit failure")
	}
	return a.Recorder.Record(ctx, tx, event)
}

func TestStayAdmissionAuditFailureRollsBackRequestAndStay(t *testing.T) {
	f := newStayFixture(t)
	service, err := application.New(application.Deps{
		Pool: f.pool, Repo: healthpg.New(), Reports: healthpg.NewReports(), StayRepo: healthpg.NewStays(),
		Requests: healthgw.NewRequests(f.requests), Authorizations: healthgw.NewAuthorizations(f.authorizations),
		AdmissionObserver: policyrepo.AdmissionObserver{}, Audit: admissionFailAudit{auditpg.New()}, Now: f.clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	caseID := f.newCase(t, f.provider)
	_, err = service.CreateStay(context.Background(), f.rc(), application.NewStayInput{CaseID: caseID, ProviderOrganizationID: f.provider, AdmissionAt: f.clock(), EstimatedDays: 2}, application.AccessRequest{})
	if err == nil {
		t.Fatal("expected audit failure")
	}
	if n := f.count(t, `SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1 AND case_id=$2`, f.tenant, caseID); n != 0 {
		t.Errorf("stay count = %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1 AND person_id=$2`, f.tenant, f.person); n != 0 {
		t.Errorf("request count = %d", n)
	}
}

type countingAdmissionObserver struct {
	calls atomic.Int32
	inner policyapp.AdmissionObserver
}

type admissionDeny struct{}

func (admissionDeny) Deny(w http.ResponseWriter, _ *http.Request, _ error, _ string) {
	w.WriteHeader(http.StatusForbidden)
}

func (o *countingAdmissionObserver) ObserveAdmission(ctx context.Context, observation policyapp.AdmissionObservation) (policyapp.AdmissionComparison, error) {
	o.calls.Add(1)
	return o.inner.ObserveAdmission(ctx, observation)
}

func TestStayAdmissionHTTPReplayKeepsOriginalObservation(t *testing.T) {
	f := newStayFixture(t)
	counting := &countingAdmissionObserver{inner: policyrepo.AdmissionObserver{}}
	service, err := application.New(application.Deps{
		Pool: f.pool, Repo: healthpg.New(), Reports: healthpg.NewReports(), StayRepo: healthpg.NewStays(),
		Requests: healthgw.NewRequests(f.requests), Authorizations: healthgw.NewAuthorizations(f.authorizations),
		AdmissionObserver: counting, Audit: auditpg.New(), Now: f.clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := healthhttp.NewHandler(service, admissionDeny{}, logger)
	create := idempotency.Middleware(f.pool, idempotency.Options{
		CommandCode: "inpatient_stay.create",
		Scope: func(r *http.Request) (idempotency.Scope, bool) {
			rc, ok := identity.FromContext(r.Context())
			return idempotency.Scope{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, ok
		},
		Logger: logger,
	})(http.HandlerFunc(handler.CreateInpatientStay))
	firstRevision := publishAdmissionWindow(t, f, 3, 30)
	caseID := f.newCase(t, f.provider)
	body := `{"caseId":"` + caseID.String() + `","providerOrganizationId":"` + f.provider.String() + `","admissionAt":"` + f.clock().Format(time.RFC3339) + `","estimatedDays":2}`
	key := uuid.NewString()
	call := func() *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/inpatient-stays/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		req = req.WithContext(identity.WithRequestContext(req.Context(), f.rc()))
		res := httptest.NewRecorder()
		create.ServeHTTP(res, req)
		return res
	}
	first := call()
	if first.Code != http.StatusCreated {
		t.Fatalf("first HTTP status %d: %s", first.Code, first.Body.String())
	}
	if counting.calls.Load() != 1 {
		t.Fatalf("first observer calls = %d", counting.calls.Load())
	}
	publishAdmissionWindow(t, f, 0, 0)
	replay := call()
	if replay.Code != first.Code || replay.Body.String() != first.Body.String() {
		t.Fatalf("replay changed: status %d body %s", replay.Code, replay.Body.String())
	}
	if counting.calls.Load() != 1 {
		t.Errorf("replay observer calls = %d", counting.calls.Load())
	}
	if n := f.count(t, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='inpatient_stay.create'`, f.tenant); n != 1 {
		t.Errorf("create audit count = %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1 AND case_id=$2`, f.tenant, caseID); n != 1 {
		t.Errorf("stay count = %d", n)
	}
	var raw []byte
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT detail_json FROM audit.event WHERE tenant_id=$1 AND action_code='inpatient_stay.create'`, f.tenant).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var detail map[string]any
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail["policy_shadow_revision_id"] != firstRevision.String() {
		t.Errorf("replay audit revision = %v, want %s", detail["policy_shadow_revision_id"], firstRevision)
	}
}
