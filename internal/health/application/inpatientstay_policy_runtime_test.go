package application_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/health/application"
	healthgw "github.com/celikbros/kapsora/internal/health/infrastructure/gateway"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	healthhttp "github.com/celikbros/kapsora/internal/health/transport/http"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policyrepo "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// Activate through the real control workflow before exercising the real consumer.
// Only authorization is the existing fixture port; proof, persistence and audit run normally.
func activateRuntimeAdmission(t *testing.T, f *stayFixture, checked uuid.UUID, zone string) uuid.UUID {
	t.Helper()
	actor := f.h.CreateActor("runtime-activator-"+uuid.NewString()[:8], "Runtime Activator")
	rc := identity.RequestContext{TenantID: f.tenant, Principal: identity.Principal{ActorID: actor}, MembershipID: f.h.CreateMembership(f.tenant, actor)}
	service := policyapp.NewService(policyrepo.NewPublicationRepository(f.pool, admissionPolicyAuthority{}))
	input := policyapp.AdmissionActivationPreviewInput{ExpectedHeadID: checked}
	preview, err := service.PreviewAdmissionActivation(context.Background(), rc, input)
	if err != nil || !preview.Ready || preview.TenantZone != zone {
		t.Fatalf("activation preview: ready=%v zone=%q err=%v blockers=%v", preview.Ready, preview.TenantZone, err, preview.Blockers)
	}
	result, err := service.ActivateAdmission(context.Background(), rc, policyapp.ActivateAdmissionCommand{
		AdmissionActivationPreviewInput: input, ReviewFingerprint: preview.ReviewFingerprint, TenantZone: zone,
		DateBasis: policyapp.AdmissionDateBasis, DateTransitionAck: policyapp.AdmissionDateTransitionAck,
		Key: uuid.NewString(), ReasonCode: "CORRECT_CONFIGURATION",
	})
	if err != nil {
		t.Fatalf("admission activation: %v", err)
	}
	return result.ActivationID
}

func installRuntimeAdmission(t *testing.T, f *stayFixture) {
	t.Helper()
	service, err := application.New(application.Deps{
		Pool: f.pool, Repo: healthpg.New(), Reports: healthpg.NewReports(), StayRepo: healthpg.NewStays(),
		Requests: healthgw.NewRequests(f.requests), Authorizations: healthgw.NewAuthorizations(f.authorizations),
		AdmissionPolicy: policyrepo.AdmissionPolicyResolver{}, AdmissionObserver: policyrepo.AdmissionObserver{},
		Audit: auditpg.New(), Now: f.clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.health = service
}

func TestStayRuntimeActivationChangesCalendarAuthorityAndIsolatesTenants(t *testing.T) {
	f := newStayFixture(t)
	peer := &stayFixture{h: f.h, pool: f.pool, health: f.health, requests: f.requests, authorizations: f.authorizations, now: f.now}
	peer.seed(t)
	installRuntimeAdmission(t, f)
	installRuntimeAdmission(t, peer)
	first := publishAdmissionWindow(t, f, 3, 30)
	second := publishAdmissionWindow(t, peer, 3, 30)
	activation := activateRuntimeAdmission(t, f, first, "Europe/Istanbul")
	activateRuntimeAdmission(t, peer, second, "Europe/Istanbul")
	// UTC accepts a day-three admission; Istanbul sees day four and refuses.
	f.mu.Lock()
	f.now = time.Date(2026, 6, 15, 23, 30, 0, 0, time.UTC)
	f.mu.Unlock()
	caseID := f.newCase(t, f.provider)
	_, err := f.createStay(t, caseID, 2, time.Date(2026, 6, 12, 20, 30, 0, 0, time.UTC))
	if !errors.Is(err, application.ErrAdmissionOutOfWindow) {
		t.Fatalf("active local refusal: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1`, f.tenant); n != 0 {
		t.Fatalf("refused request count = %d", n)
	}
	// The opposite boundary is accepted on Istanbul day three, despite UTC day four.
	f.mu.Lock()
	f.now = time.Date(2026, 6, 15, 0, 30, 0, 0, time.UTC)
	f.mu.Unlock()
	view, err := f.createStay(t, caseID, 2, time.Date(2026, 6, 11, 22, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("active local acceptance: %v", err)
	}
	detail := createAuditDetail(t, f, view.Stay.ID)
	if detail["policy_decision_activation_id"] != activation.String() || detail["policy_decision_revision_id"] != first.String() ||
		detail["policy_decision_admission_day"] != "2026-06-12" || detail["policy_decision_accepted"] != true {
		t.Fatalf("applied provenance: %v", detail)
	}
	if _, old := detail["policy_shadow_status"]; old {
		t.Fatalf("active audit includes shadow: %v", detail)
	}
	// A later publication changes this tenant's policy; the peer keeps its own head.
	later := publishAdmissionWindow(t, f, 0, 0)
	if later == first {
		t.Fatal("publication did not advance")
	}
	peer.mu.Lock()
	peer.now = f.clock()
	peer.mu.Unlock()
	peerCase := peer.newCase(t, peer.provider)
	peerView, err := peer.createStay(t, peerCase, 2, time.Date(2026, 6, 11, 22, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("peer retained independent policy: %v", err)
	}
	if got := createAuditDetail(t, peer, peerView.Stay.ID)["policy_decision_revision_id"]; got != second.String() {
		t.Fatalf("peer revision = %v", got)
	}
	newCase := f.newCase(t, f.provider)
	_, err = f.createStay(t, newCase, 2, time.Date(2026, 6, 11, 22, 30, 0, 0, time.UTC))
	if !errors.Is(err, application.ErrAdmissionOutOfWindow) {
		t.Fatalf("later publication did not apply: %v", err)
	}
}

func TestStayRuntimeActiveIgnoresObsoleteLegacyAndFailsClosedOnZone(t *testing.T) {
	f := newStayFixture(t)
	installRuntimeAdmission(t, f)
	head := publishAdmissionWindow(t, f, 3, 30)
	activateRuntimeAdmission(t, f, head, "Europe/Istanbul")
	f.h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json,is_sensitive) VALUES($1,$2,'null'::jsonb,true)`, f.tenant, application.SettingBackdateDays)
	caseID := f.newCase(t, f.provider)
	view, err := f.createStay(t, caseID, 2, f.clock())
	if err != nil {
		t.Fatalf("obsolete legacy row blocked active policy: %v", err)
	}
	for key := range createAuditDetail(t, f, view.Stay.ID) {
		if strings.HasPrefix(key, "policy_shadow_") || strings.Contains(key, "legacy") {
			t.Fatalf("obsolete legacy metadata leaked: %s", key)
		}
	}
	f.h.AdminExec(`UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1`, f.tenant)
	caseID = f.newCase(t, f.provider)
	_, err = f.createStay(t, caseID, 2, f.clock())
	if !errors.Is(err, policyapp.ErrAdmissionConfiguration) {
		t.Fatalf("zone drift did not fail closed: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1 AND case_id=$2`, f.tenant, caseID); n != 0 {
		t.Fatalf("zone drift wrote stay: %d", n)
	}
}

func TestStayRuntimeMissingHeadAndAuditFailureRollBack(t *testing.T) {
	f := newStayFixture(t)
	installRuntimeAdmission(t, f)
	head := publishAdmissionWindow(t, f, 3, 30)
	activateRuntimeAdmission(t, f, head, "Europe/Istanbul")
	// The activation remains, but no current head is a configuration failure.
	f.h.AdminExec(`DELETE FROM platform.health_finance_policy_head WHERE tenant_id=$1`, f.tenant)
	caseID := f.newCase(t, f.provider)
	_, err := f.createStay(t, caseID, 2, f.clock())
	if !errors.Is(err, policyapp.ErrAdmissionConfiguration) {
		t.Fatalf("missing active head: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1`, f.tenant); n != 0 {
		t.Fatalf("missing head wrote request: %d", n)
	}
	f.h.AdminExec(`INSERT INTO platform.health_finance_policy_head(tenant_id,schedule_id) VALUES($1,$2)`, f.tenant, head)
	service, err := application.New(application.Deps{
		Pool: f.pool, Repo: healthpg.New(), Reports: healthpg.NewReports(), StayRepo: healthpg.NewStays(),
		Requests: healthgw.NewRequests(f.requests), Authorizations: healthgw.NewAuthorizations(f.authorizations),
		AdmissionPolicy: policyrepo.AdmissionPolicyResolver{}, AdmissionObserver: policyrepo.AdmissionObserver{},
		Audit: admissionFailAudit{auditpg.New()}, Now: f.clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.health = service
	_, err = f.createStay(t, caseID, 2, f.clock())
	if err == nil || !strings.Contains(err.Error(), "synthetic stay audit failure") {
		t.Fatalf("active audit failure: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1`, f.tenant); n != 0 {
		t.Fatalf("audit rollback request count = %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1 AND case_id=$2`, f.tenant, caseID); n != 0 {
		t.Fatalf("audit rollback stay count = %d", n)
	}
}

type countingAdmissionPolicy struct {
	calls atomic.Int32
	inner policyapp.AdmissionPolicyResolver
}

func (c *countingAdmissionPolicy) ResolveAdmission(ctx context.Context, in policyapp.AdmissionDecisionRequest) (policyapp.AdmissionDecision, error) {
	c.calls.Add(1)
	return c.inner.ResolveAdmission(ctx, in)
}

func TestStayRuntimeHTTPReplayDoesNotResolveAgain(t *testing.T) {
	f := newStayFixture(t)
	first := publishAdmissionWindow(t, f, 3, 30)
	activateRuntimeAdmission(t, f, first, "Europe/Istanbul")
	counter := &countingAdmissionPolicy{inner: policyrepo.AdmissionPolicyResolver{}}
	service, err := application.New(application.Deps{
		Pool: f.pool, Repo: healthpg.New(), Reports: healthpg.NewReports(), StayRepo: healthpg.NewStays(),
		Requests: healthgw.NewRequests(f.requests), Authorizations: healthgw.NewAuthorizations(f.authorizations),
		AdmissionPolicy: counter, AdmissionObserver: policyrepo.AdmissionObserver{}, Audit: auditpg.New(), Now: f.clock,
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
	firstResponse := call()
	if firstResponse.Code != http.StatusCreated || counter.calls.Load() != 1 {
		t.Fatalf("initial result %d, resolver calls %d: %s", firstResponse.Code, counter.calls.Load(), firstResponse.Body.String())
	}
	publishAdmissionWindow(t, f, 0, 0)
	f.h.AdminExec(`UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1`, f.tenant)
	replay := call()
	if replay.Code != firstResponse.Code || replay.Body.String() != firstResponse.Body.String() || counter.calls.Load() != 1 {
		t.Fatalf("replay status %d, calls %d, body %s", replay.Code, counter.calls.Load(), replay.Body.String())
	}
	if n := f.count(t, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='inpatient_stay.create'`, f.tenant); n != 1 {
		t.Fatalf("replay create audit count = %d", n)
	}
}
