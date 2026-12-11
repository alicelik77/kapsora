package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	authorizationpg "github.com/celikbros/kapsora/internal/authorization/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/benefit/ledger"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthgw "github.com/celikbros/kapsora/internal/health/infrastructure/gateway"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
	servicerequestapp "github.com/celikbros/kapsora/internal/servicerequest/application"
	servicerequestpg "github.com/celikbros/kapsora/internal/servicerequest/infrastructure/postgres"
)

// This test enters through the production router. Only identities, source data and
// ordinary admission prerequisites are arranged with privileged setup SQL.
func TestHF013nAuthenticatedCreateStayCalendarPilot(t *testing.T) {
	p := newHF013nPilot(t)
	clock := time.Date(2026, 3, 25, 21, 30, 0, 0, time.UTC) // Istanbul: 26 March 00:30.
	seed := hf013nSeedAdmission(t, p, func() time.Time { return clock })
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		SELECT tenant_id,role_id,'health.case.manage' FROM iam.access_grant WHERE id=$1`, p.actors["maker"].grant)
	p.stepUp("maker")
	p.stepUp("checker")
	oldBack := p.content("health.inpatient.backdate_days", "3", nil)
	oldFuture := p.content("health.inpatient.future_days", "30", nil)
	oldMin := p.content("billing.batch_min_invoices", "1", nil)
	oldMax := p.content("billing.batch_max_invoices", "500", nil)
	legacy := p.publish(uuid.Nil, []map[string]any{hf013nEntry(oldBack, "2026-01-01"),
		hf013nEntry(oldFuture, "2026-01-01"), hf013nEntry(oldMin, "2026-01-01"), hf013nEntry(oldMax, "2026-01-01")}, false)
	code, preview, _ := p.request("checker", http.MethodPost, hf013nBase+"/admission-activation/preview",
		map[string]any{"expectedHeadRevisionId": legacy.String()}, nil)
	if code != 200 || preview["ready"] != true || preview["numericParityProven"] != true {
		t.Fatalf("admission preview: %d %v", code, preview)
	}
	activation := p.must("checker", http.MethodPost, "/admission-activation", map[string]any{
		"expectedHeadRevisionId": legacy.String(), "reviewFingerprint": preview["reviewFingerprint"],
		"tenantZone": "Europe/Istanbul", "dateBasis": "tenant_calendar_day",
		"dateTransitionAck": "utc_to_tenant_calendar_day_v1", "reasonCode": "OPERATING_REQUIREMENT",
	}, legacy, "hfi-stay-activation", 201)
	activationID := hf013nID(t, activation, "activationId")
	source := hf013nEvidence("MED-INPAT-001", "9", "Limited local admission-date window; no payer or entitlement mapping.")
	back := p.content("health.inpatient.backdate_days", "10", source)
	future := p.content("health.inpatient.future_days", "0", source)
	final := p.publish(legacy, []map[string]any{hf013nOldEntry(oldBack),
		hf013nOldEntry(oldFuture), hf013nOldEntry(oldMin), hf013nOldEntry(oldMax), hf013nEntry(back, "2026-03-15"),
		hf013nEntry(future, "2026-03-15")}, true)
	if final == uuid.Nil || activationID == uuid.Nil {
		t.Fatal("missing immutable policy identifiers")
	}

	create := func(at time.Time, key string) (int, map[string]any, http.Header) {
		return p.request("maker", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
			"caseId": seed.newCase(), "providerOrganizationId": seed.provider.String(),
			"admissionAt": at.Format(time.RFC3339), "estimatedDays": 1,
		}, map[string]string{"Idempotency-Key": key, "If-Match": `"none"`})
	}
	local := func(day int) time.Time { return time.Date(2026, 3, day, 12, 0, 0, 0, time.FixedZone("TRT", 3*3600)) }
	for _, tc := range []struct {
		label string
		at    time.Time
		want  int
	}{
		{"D-10", local(16), 201}, {"D-11", local(15), 422},
		{"D", local(26), 201}, {"D+1", local(27), 422},
	} {
		t.Run(tc.label, func(t *testing.T) {
			before := seed.effects()
			status, body, _ := create(tc.at, "hfi-stay-"+tc.label+"-stable-key")
			if status != tc.want {
				t.Fatalf("admission %s: status=%d want=%d body=%v", tc.label, status, tc.want, body)
			}
			after := seed.effects()
			if status != 201 && !reflect.DeepEqual(before, after) {
				t.Fatalf("denied admission changed business effects: before=%v after=%v", before, after)
			}
			if status == 201 {
				seed.assertStayProvenance(hf013nID(t, body, "id"), final, activationID, back, future, tc.at.In(time.FixedZone("TRT", 3*3600)).Format(time.DateOnly), "2026-03-26")
			}
		})
	}
	// 25 March at 21:30 UTC is already 26 March in the acknowledged tenant zone.
	status, body, _ := create(time.Date(2026, 3, 25, 23, 10, 0, 0, time.UTC), "hfi-stay-zone-divergence")
	if status != 201 {
		t.Fatalf("local D with UTC divergence: %d %v", status, body)
	}
	seed.assertStayProvenance(hf013nID(t, body, "id"), final, activationID, back, future, "2026-03-26", "2026-03-26")
	// The command day is 15 March, but this admission belongs to the old 5 March
	// interval. The new ten-day window would allow it; the old three-day window denies it.
	clock = time.Date(2026, 3, 14, 22, 30, 0, 0, time.UTC)
	before := seed.effects()
	status, body, _ = create(time.Date(2026, 3, 5, 12, 0, 0, 0, time.FixedZone("TRT", 3*3600)), "hfi-stay-old-effective-boundary")
	if status != 422 || !reflect.DeepEqual(before, seed.effects()) {
		t.Fatalf("admission-date old interval: %d %v", status, body)
	}
	// Conversely the exact effective day uses the new content despite a later
	// command date. The old three-day window would deny 15 March on 25 March.
	clock = time.Date(2026, 3, 24, 22, 30, 0, 0, time.UTC)
	status, body, _ = create(time.Date(2026, 3, 15, 12, 0, 0, 0, time.FixedZone("TRT", 3*3600)), "hfi-stay-new-effective-boundary")
	if status != 201 {
		t.Fatalf("admission-date new interval: %d %v", status, body)
	}
	seed.assertStayProvenance(hf013nID(t, body, "id"), final, activationID, back, future, "2026-03-15", "2026-03-25")
	providerB := p.h.CreateTenantOrganization(p.tenant, "Second synthetic hospital", "PROVIDER")
	grantA, role := p.scopedConsumerActor("stayclerk", seed.provider, providerB, "health.case.manage")
	stayAt := time.Date(2026, 3, 25, 12, 0, 0, 0, time.FixedZone("TRT", 3*3600)).Format(time.RFC3339)
	stayBody := map[string]any{"caseId": seed.newCaseFor(seed.provider), "providerOrganizationId": seed.provider.String(), "admissionAt": stayAt, "estimatedDays": 1}
	stayHeaders := map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "hfi-stay-org-scope-replay-key", "If-Match": `"none"`}
	status, original, _ := p.request("stayclerk", http.MethodPost, "/api/v1/inpatient-stays/", stayBody, stayHeaders)
	if status != 201 {
		t.Fatalf("scoped A stay: %d %v", status, original)
	}
	acceptedEffects := seed.effects()
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	status, body, _ = p.request("stayclerk", http.MethodPost, "/api/v1/inpatient-stays/", stayBody, stayHeaders)
	if status != 403 || !reflect.DeepEqual(acceptedEffects, seed.effects()) {
		t.Fatalf("B grant leaked A stay receipt: %d %v", status, body)
	}
	otherBody := map[string]any{"caseId": seed.newCaseFor(providerB), "providerOrganizationId": providerB.String(), "admissionAt": stayAt, "estimatedDays": 1}
	otherHeaders := map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "hfi-stay-other-provider-command", "If-Match": `"none"`}
	status, body, _ = p.request("stayclerk", http.MethodPost, "/api/v1/inpatient-stays/", otherBody, otherHeaders)
	if status != 201 {
		t.Fatalf("B grant no longer works for B stay: %d %v", status, body)
	}
	p.restoreScopedGrant(p.actors["stayclerk"].member, role, seed.provider)
	acceptedEffects = seed.effects()
	status, body, replayHeader := p.request("stayclerk", http.MethodPost, "/api/v1/inpatient-stays/", stayBody, stayHeaders)
	if status != 201 || replayHeader.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(original, body) || !reflect.DeepEqual(acceptedEffects, seed.effects()) {
		t.Fatalf("restored A stay receipt: %d %v %v", status, body, replayHeader)
	}
	// Tenant B shares this database but retains the legacy 3/30-day window.
	// The same admission timestamp accepted for A at D-10 is denied for B.
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		SELECT tenant_id,role_id,'health.case.manage' FROM iam.access_grant WHERE id=$1`, p.actors["otherReader"].grant)
	for key, value := range map[string]string{"health.inpatient.backdate_days": "3", "health.inpatient.future_days": "30"} {
		p.h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json) VALUES($1,$2,$3::jsonb)
			ON CONFLICT(tenant_id,setting_key) DO UPDATE SET value_json=excluded.value_json`, p.other, key, value)
	}
	activeTenant := p.tenant
	p.tenant = p.other
	otherSeed := hf013nSeedAdmission(t, p, func() time.Time { return clock })
	otherBefore := otherSeed.effects()
	otherAt := time.Date(2026, 3, 16, 12, 0, 0, 0, time.FixedZone("TRT", 3*3600)).Format(time.RFC3339)
	status, body, _ = p.request("otherReader", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
		"caseId": otherSeed.newCase(), "providerOrganizationId": otherSeed.provider.String(),
		"admissionAt": otherAt, "estimatedDays": 1,
	}, map[string]string{"Idempotency-Key": "hfi-other-tenant-same-admission", "If-Match": `"none"`})
	if status != 422 || !reflect.DeepEqual(otherBefore, otherSeed.effects()) {
		t.Fatalf("tenant B distinct window: %d %v", status, body)
	}
	p.tenant = activeTenant
	status, body, _ = create(time.Date(2026, 3, 16, 12, 0, 0, 0, time.FixedZone("TRT", 3*3600)), "hfi-A-unaffected-by-B-settings")
	if status != 201 {
		t.Fatalf("tenant A changed by B settings: %d %v", status, body)
	}
}

func TestHF013nAdmissionZoneDriftFailsClosed(t *testing.T) {
	p := newHF013nPilot(t)
	clock := time.Date(2026, 3, 25, 21, 30, 0, 0, time.UTC)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return clock })
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		SELECT tenant_id,role_id,'health.case.manage' FROM iam.access_grant WHERE id=$1`, p.actors["maker"].grant)
	p.stepUp("maker")
	p.stepUp("checker")
	back := p.content("health.inpatient.backdate_days", "3", nil)
	future := p.content("health.inpatient.future_days", "30", nil)
	min := p.content("billing.batch_min_invoices", "1", nil)
	max := p.content("billing.batch_max_invoices", "500", nil)
	legacy := p.publish(uuid.Nil, []map[string]any{hf013nEntry(back, "2026-01-01"), hf013nEntry(future, "2026-01-01"), hf013nEntry(min, "2026-01-01"), hf013nEntry(max, "2026-01-01")}, false)
	code, preview, _ := p.request("checker", http.MethodPost, hf013nBase+"/admission-activation/preview", map[string]any{"expectedHeadRevisionId": legacy.String()}, nil)
	if code != 200 || preview["ready"] != true {
		t.Fatalf("zone activation preview: %d %v", code, preview)
	}
	p.must("checker", http.MethodPost, "/admission-activation", map[string]any{
		"expectedHeadRevisionId": legacy.String(), "reviewFingerprint": preview["reviewFingerprint"],
		"tenantZone": "Europe/Istanbul", "dateBasis": "tenant_calendar_day",
		"dateTransitionAck": "utc_to_tenant_calendar_day_v1", "reasonCode": "OPERATING_REQUIREMENT",
	}, legacy, "hfi-zone-drift-activation", 201)
	p.h.AdminExec("UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1", p.tenant)
	before := seed.effects()
	code, body, _ := p.request("maker", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
		"caseId": seed.newCase(), "providerOrganizationId": seed.provider.String(),
		"admissionAt": clock.Format(time.RFC3339), "estimatedDays": 1,
	}, map[string]string{"Idempotency-Key": "hfi-zone-drift-admission-command", "If-Match": `"none"`})
	if code < 400 || !reflect.DeepEqual(before, seed.effects()) {
		t.Fatalf("activated zone drift must fail closed: %d %v", code, body)
	}
}

type hf013nAdmissionSeed struct {
	t                                     *testing.T
	p                                     *hf013nPilot
	provider, person, program, enrollment uuid.UUID
	clock                                 func() time.Time
}

func hf013nOldEntry(id uuid.UUID) map[string]any {
	return map[string]any{"contentVersionId": id.String(), "effectiveFrom": "2026-01-01", "effectiveTo": "2026-03-15"}
}

func (p *hf013nPilot) scopedConsumerActor(name string, providerA, providerB uuid.UUID, permissions ...string) (uuid.UUID, uuid.UUID) {
	p.t.Helper()
	username := "hf013n-" + name + "-" + uuid.NewString()[:8] + "@example.test"
	id, err := p.ident.service.CreateAccount(context.Background(), username, name, username, hf013nPassword, false)
	if err != nil {
		p.t.Fatal(err)
	}
	member := p.h.CreateMembership(p.tenant, id)
	p.actors[name] = &hf013nActor{id: id, member: member, username: username}
	var role, grantA, grantB uuid.UUID
	if err = p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,$2,$2) RETURNING id`, p.tenant, "HFI_SCOPED_"+strings.ToUpper(name)).Scan(&role); err != nil {
		p.t.Fatal(err)
	}
	for _, permission := range permissions {
		p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,$3)`, p.tenant, role, permission)
	}
	scan := func(dst *uuid.UUID, provider uuid.UUID) {
		p.t.Helper()
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type,scope_id) VALUES($1,$2,$3,'ORGANIZATION',$4) RETURNING id`, p.tenant, member, role, provider).Scan(dst); err != nil {
			p.t.Fatal(err)
		}
	}
	scan(&grantA, providerA)
	scan(&grantB, providerB)
	// A second synthetic client address gets its own production login rate bucket.
	baseRouter := p.router
	p.router = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/session/login" {
			r.RemoteAddr = "198.51.100.77:1234"
		}
		baseRouter.ServeHTTP(w, r)
	})
	p.login(name, username, p.tenant)
	p.router = baseRouter
	return grantA, role
}

func (p *hf013nPilot) restoreScopedGrant(member, role, provider uuid.UUID) {
	p.t.Helper()
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type,scope_id) VALUES($1,$2,$3,'ORGANIZATION',$4)`, p.tenant, member, role, provider)
}

func hf013nSeedAdmission(t *testing.T, p *hf013nPilot, clock func() time.Time) *hf013nAdmissionSeed {
	return hf013nSeedAdmissionWithPolicy(t, p, clock, policypg.AdmissionPolicyResolver{})
}

func hf013nSeedAdmissionWithPolicy(t *testing.T, p *hf013nPilot, clock func() time.Time, admissionPolicy policyapp.AdmissionPolicyResolver) *hf013nAdmissionSeed {
	t.Helper()
	cursors, err := httpx.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	entitlements, err := ledger.New(ledger.Deps{Pool: p.h.App, Audit: auditpg.New(), Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	authorizations, err := authorizationapp.New(authorizationapp.Deps{Pool: p.h.App, Repo: authorizationpg.New(), Ledger: entitlements.Ledger(), Audit: auditpg.New(), Cursors: cursors, Logger: logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	requests, err := servicerequestapp.New(servicerequestapp.Deps{Pool: p.h.App, Repo: servicerequestpg.New(), Audit: auditpg.New(), Cursors: cursors, Logger: logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports(), StayRepo: healthpg.NewStays(), Requests: healthgw.NewRequests(requests), Authorizations: healthgw.NewAuthorizations(authorizations), AdmissionObserver: policypg.AdmissionObserver{}, AdmissionPolicy: admissionPolicy, Audit: auditpg.New(), Cursors: cursors, Logger: logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, healthFinancePolicy: p.policy, health: health, limiter: ratelimit.NewPostgres(p.h.App)})
	s := &hf013nAdmissionSeed{t: t, p: p, clock: clock}
	h := p.h
	sponsor := h.CreateTenantOrganization(p.tenant, "Synthetic sponsor", "SPONSOR")
	payer := h.CreateTenantOrganization(p.tenant, "Synthetic payer", "PAYER")
	s.provider = h.CreateTenantOrganization(p.tenant, "Synthetic hospital", "PROVIDER")
	h.AdminExec(`INSERT INTO party.membership_type(tenant_id,code,display_name) VALUES($1,'MEMBER','Member') ON CONFLICT DO NOTHING`, p.tenant)
	s.scan(&s.person, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Pilot','Member','pilot member') RETURNING id`, p.tenant)
	var membership uuid.UUID
	s.scan(&membership, `INSERT INTO party.sponsor_membership(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,status,valid_period) VALUES($1,$2,$3,'MEMBER','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, s.person, sponsor)
	h.AdminExec(`INSERT INTO benefit.program_type(tenant_id,code,display_name) VALUES($1,'BENEFIT','Benefit') ON CONFLICT DO NOTHING`, p.tenant)
	s.scan(&s.program, `INSERT INTO benefit.program(tenant_id,sponsor_tenant_organization_id,payer_tenant_organization_id,code,name,program_type,status,valid_period) VALUES($1,$2,$3,'PRG','Program','BENEFIT','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, sponsor, payer)
	var plan, version uuid.UUID
	s.scan(&plan, `INSERT INTO benefit.plan(tenant_id,program_id,code,name,status) VALUES($1,$2,'PLAN','Plan','ACTIVE') RETURNING id`, p.tenant, s.program)
	s.scan(&version, `INSERT INTO benefit.plan_version(tenant_id,plan_id,version_no,status,valid_period,published_at,published_by) VALUES($1,$2,1,'PUBLISHED',daterange('2026-01-01','2027-01-01','[)'),clock_timestamp(),$3) RETURNING id`, p.tenant, plan, p.actors["maker"].id)
	s.scan(&s.enrollment, `INSERT INTO benefit.enrollment(tenant_id,sponsor_membership_id,plan_id,status,valid_period) VALUES($1,$2,$3,'ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, membership, plan)
	var category uuid.UUID
	s.scan(&category, `INSERT INTO catalog.service_category(tenant_id,code,name,domain_code) VALUES($1,'HEALTH_ROOT','Health','HEALTH') RETURNING id`, p.tenant)
	var service uuid.UUID
	s.scan(&service, `INSERT INTO catalog.service_definition(tenant_id,category_id,code,name,fulfillment_mode,default_unit_type,requires_provider) VALUES($1,$2,'INPATIENT_DAY','Hospital day','DIRECT','NIGHT',true) RETURNING id`, p.tenant, category)
	var definition, account uuid.UUID
	s.scan(&definition, `INSERT INTO benefit.entitlement_definition(tenant_id,plan_version_id,code,name,unit_type,period_type,initial_quantity) VALUES($1,$2,'INPATIENT_DAY','Hospital day','NIGHT','CALENDAR_YEAR',60) RETURNING id`, p.tenant, version)
	s.scan(&account, `INSERT INTO benefit.entitlement_account(tenant_id,enrollment_id,entitlement_definition_id,benefit_period,total_granted,available_quantity) VALUES($1,$2,$3,daterange('2026-01-01','2027-01-01','[)'),60,60) RETURNING id`, p.tenant, s.enrollment, definition)
	h.AdminExec(`INSERT INTO benefit.entitlement_ledger(tenant_id,entitlement_account_id,movement_type,effective_at,delta_total,delta_available,reference_type,reference_id,idempotency_key) VALUES($1,$2,'GRANT',clock_timestamp(),60,60,'ENROLLMENT',$3,'pilot:grant')`, p.tenant, account, s.enrollment)
	return s
}

func (s *hf013nAdmissionSeed) scan(dst *uuid.UUID, sql string, args ...any) {
	s.t.Helper()
	if err := s.p.h.Admin.QueryRow(context.Background(), sql, args...).Scan(dst); err != nil {
		s.t.Fatal(err)
	}
}

func (s *hf013nAdmissionSeed) newCase() string {
	return s.newCaseFor(s.provider)
}

func (s *hf013nAdmissionSeed) newCaseFor(provider uuid.UUID) string {
	s.t.Helper()
	var id uuid.UUID
	s.scan(&id, `INSERT INTO health.health_case(tenant_id,person_id,program_id,enrollment_id,case_type,provider_organization_id,opened_at) VALUES($1,$2,$3,$4,'INPATIENT',$5,$6) RETURNING id`, s.p.tenant, s.person, s.program, s.enrollment, provider, s.clock())
	return id.String()
}

func (s *hf013nAdmissionSeed) effects() [5]int64 {
	s.t.Helper()
	var out [5]int64
	queries := []string{
		"SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1",
		"SELECT count(*) FROM service.service_request WHERE tenant_id=$1",
		"SELECT count(*) FROM benefit.entitlement_reservation WHERE tenant_id=$1",
		"SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='inpatient_stay.create'",
		"SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1",
	}
	for i, q := range queries {
		if err := s.p.h.Admin.QueryRow(context.Background(), q, s.p.tenant).Scan(&out[i]); err != nil {
			s.t.Fatal(err)
		}
	}
	return out
}

func (s *hf013nAdmissionSeed) assertStayProvenance(id, revision, activation, back, future uuid.UUID, admissionDay, commandDay string) {
	s.t.Helper()
	var detail map[string]any
	if err := s.p.h.Admin.QueryRow(context.Background(), `SELECT detail_json FROM audit.event WHERE tenant_id=$1 AND resource_id=$2 AND action_code='inpatient_stay.create'`, s.p.tenant, id).Scan(&detail); err != nil {
		s.t.Fatal(err)
	}
	for k, want := range map[string]any{
		"policy_decision_revision_id": revision.String(), "policy_decision_activation_id": activation.String(),
		"policy_decision_backdate_content_id": back.String(), "policy_decision_future_content_id": future.String(),
		"policy_decision_admission_day": admissionDay, "policy_decision_command_day": commandDay,
		"policy_decision_tenant_zone": "Europe/Istanbul", "policy_decision_date_transition_ack": "utc_to_tenant_calendar_day_v1",
	} {
		if detail[k] != want {
			s.t.Fatalf("stay %s provenance %s: got %v want %v, detail=%v", id, k, detail[k], want, detail)
		}
	}
}

func TestHF013nAuthenticatedSubmitBatchCountPilot(t *testing.T) {
	p := newHF013nPilot(t)
	clock := time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return clock })
	for _, permission := range []string{"batch.create", "batch.submit", "invoice.read"} {
		p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
			SELECT tenant_id,role_id,$2 FROM iam.access_grant WHERE id=$1`, p.actors["maker"].grant, permission)
	}
	countRepo := policypg.NewPublicationRepository(p.h.App, nil)
	billing, err := billingapp.New(billingapp.Deps{
		Pool: p.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		WorkItems:                  billingpg.NewWorkItems(p.logger),
		BatchPolicyObserver:        policypg.BatchObserver{},
		BatchCountPolicyResolver:   policypg.BatchCountPolicyResolver{},
		BatchEligibilityResolver:   countRepo,
		CoupledBatchPolicyResolver: policypg.CoupledBatchPolicyResolver{Repository: countRepo},
		MonthlyCountResolver:       policypg.MonthlyCountResolver{},
		BatchEligibilityRecorder:   countRepo,
		FinancePolicyResolver:      policypg.FinancePolicyResolver{},
		FinanceObserver:            policypg.FinanceObserver{},
		Audit:                      auditpg.New(), Logger: p.logger, Now: func() time.Time { return clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident,
		healthFinancePolicy: p.policy, billing: billing, limiter: ratelimit.NewPostgres(p.h.App)})
	p.stepUp("maker")
	p.stepUp("checker")
	minLegacy := p.content("billing.batch_min_invoices", "1", nil)
	maxLegacy := p.content("billing.batch_max_invoices", "500", nil)
	backLegacy := p.content("health.inpatient.backdate_days", "3", nil)
	futureLegacy := p.content("health.inpatient.future_days", "30", nil)
	legacy := p.publish(uuid.Nil, []map[string]any{hf013nEntry(minLegacy, "2026-01-01"),
		hf013nEntry(maxLegacy, "2026-01-01"), hf013nEntry(backLegacy, "2026-01-01"), hf013nEntry(futureLegacy, "2026-01-01")}, false)
	code, preview, _ := p.request("checker", http.MethodPost, hf013nBase+"/batch-count-activation/preview",
		map[string]any{"expectedHeadRevisionId": legacy.String()}, nil)
	if code != 200 || preview["ready"] != true || preview["countPredicateParityProven"] != true {
		t.Fatalf("count parity preview: %d %v", code, preview)
	}
	activated := p.must("checker", http.MethodPost, "/batch-count-activation", map[string]any{
		"expectedHeadRevisionId": legacy.String(), "reviewFingerprint": preview["reviewFingerprint"],
		"reasonCode": "OPERATING_REQUIREMENT"}, legacy, "hfi-batch-activate", 201)
	activationID := hf013nID(t, activated, "activationId")
	source := hf013nEvidence("MED-BATCH-001", "19", "Regular numeric 50/100 count only; no monthly exception mapping.")
	min := p.content("billing.batch_min_invoices", "50", source)
	max := p.content("billing.batch_max_invoices", "100", source)
	revision := p.publish(legacy, []map[string]any{hf013nOldEntry(minLegacy),
		hf013nOldEntry(maxLegacy), hf013nEntry(backLegacy, "2026-01-01"), hf013nEntry(futureLegacy, "2026-01-01"), hf013nEntry(min, "2026-03-15"),
		hf013nEntry(max, "2026-03-15")}, true)
	p.h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json)
		VALUES($1,'billing.batch_decision_threshold','"1"'::jsonb)
		ON CONFLICT(tenant_id,setting_key) DO UPDATE SET value_json=excluded.value_json`, p.tenant)
	invoiceIDs := seed.seedSubmittedInvoices(151)
	providerB := p.h.CreateTenantOrganization(p.tenant, "Second synthetic biller", "PROVIDER")
	grantA, role := p.scopedConsumerActor("batchclerk", seed.provider, providerB, "batch.submit")
	p.stepUp("batchclerk")
	newBatchFor := func(provider uuid.UUID, ids []uuid.UUID) (uuid.UUID, int) {
		t.Helper()
		code, out, _ := p.request("maker", http.MethodPost, "/api/v1/batches/", map[string]any{
			"providerOrganizationId": provider.String(), "periodFrom": "2026-03-15",
			"periodTo": "2026-03-31"}, map[string]string{"Idempotency-Key": "hfi-batch-create-" + uuid.NewString()})
		if code != 201 {
			t.Fatalf("batch create: %d %v", code, out)
		}
		id := hf013nID(t, out, "id")
		code, out, _ = p.request("maker", http.MethodPut, "/api/v1/batches/"+id.String()+"/invoices",
			map[string]any{"invoiceIds": ids}, map[string]string{"Idempotency-Key": "hfi-batch-put-" + uuid.NewString(), "If-Match": `"1"`})
		if code != 200 {
			t.Fatalf("batch put %d: %d %v", len(ids), code, out)
		}
		return id, int(out["rowVersion"].(float64))
	}
	newBatch := func(ids []uuid.UUID) (uuid.UUID, int) { return newBatchFor(seed.provider, ids) }
	submitAs := func(actor string, id uuid.UUID, version int, key string) (int, map[string]any, http.Header) {
		head := map[string]string{"Idempotency-Key": key + "-stable-key", "If-Match": fmt.Sprintf(`"%d"`, version)}
		if actor == "batchclerk" {
			head["X-Kapsora-App"] = "provider"
		}
		return p.request(actor, http.MethodPost, "/api/v1/batches/"+id.String()+"/submit", nil, head)
	}
	submit := func(id uuid.UUID, version int, key string) (int, map[string]any, http.Header) {
		return submitAs("maker", id, version, key)
	}
	first, v1 := newBatch(invoiceIDs[:49])
	before := seed.batchEffects(first)
	code, out, _ := submit(first, v1, "hfi-batch-49")
	if code != 409 || !reflect.DeepEqual(before, seed.batchEffects(first)) {
		t.Fatalf("49 must deny without effects: %d %v", code, out)
	}
	code, out, _ = p.request("maker", http.MethodPut, "/api/v1/batches/"+first.String()+"/invoices",
		map[string]any{"invoiceIds": invoiceIDs[:50]}, map[string]string{"Idempotency-Key": "hfi-batch-put-50", "If-Match": fmt.Sprintf(`"%d"`, v1)})
	if code != 200 {
		t.Fatalf("put 50: %d %v", code, out)
	}
	v1 = int(out["rowVersion"].(float64))
	// Independent authority still matters at an allowed count.
	stale := p.actors["maker"].csrf
	before = seed.batchEffects(first)
	p.actors["maker"].csrf = ""
	code, _, _ = submit(first, v1, "hfi-batch-no-csrf")
	p.actors["maker"].csrf = stale
	if code < 400 || !reflect.DeepEqual(before, seed.batchEffects(first)) {
		t.Fatalf("missing CSRF accepted or changed effects: %d", code)
	}
	p.h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE actor_id=$1 AND revoked_at IS NULL`, p.actors["maker"].id)
	before = seed.batchEffects(first)
	code, out, _ = submit(first, v1, "hfi-batch-stale-step-up")
	if code < 400 || !reflect.DeepEqual(before, seed.batchEffects(first)) {
		t.Fatalf("stale step-up accepted or changed effects: %d %v", code, out)
	}
	p.stepUp("maker")
	key := "hfi-batch-submit-50"
	code, accepted, _ := submitAs("batchclerk", first, v1, key)
	if code != 200 || accepted["status"] != "SUBMITTED" {
		t.Fatalf("50 submit: %d %v", code, accepted)
	}
	effects := seed.batchEffects(first)
	code, replayed, header := submitAs("batchclerk", first, v1, key)
	if code != 200 || header.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(accepted, replayed) ||
		!reflect.DeepEqual(effects, seed.batchEffects(first)) {
		t.Fatalf("50 replay: %d %v %v", code, replayed, header)
	}
	second, v2 := newBatch(invoiceIDs[50:])
	before = seed.batchEffects(second)
	code, out, _ = submit(second, v2, "hfi-batch-101")
	if code != 409 || !reflect.DeepEqual(before, seed.batchEffects(second)) {
		t.Fatalf("101 must deny without effects: %d %v", code, out)
	}
	code, out, _ = p.request("maker", http.MethodPut, "/api/v1/batches/"+second.String()+"/invoices",
		map[string]any{"invoiceIds": invoiceIDs[50:150]}, map[string]string{"Idempotency-Key": "hfi-batch-put-100", "If-Match": fmt.Sprintf(`"%d"`, v2)})
	if code != 200 {
		t.Fatalf("put 100: %d %v", code, out)
	}
	v2 = int(out["rowVersion"].(float64))
	code, out, _ = submit(second, v2, "hfi-batch-submit-100")
	if code != 200 || out["status"] != "SUBMITTED" {
		t.Fatalf("100 submit: %d %v", code, out)
	}
	for _, id := range []uuid.UUID{first, second} {
		seed.assertBatchProvenance(id, revision, activationID, min, max)
	}
	// The same permission retained on provider B cannot recover provider A's receipt.
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	effects = seed.batchEffects(first)
	code, out, _ = submitAs("batchclerk", first, v1, key)
	if code != 404 || !reflect.DeepEqual(effects, seed.batchEffects(first)) {
		t.Fatalf("B grant leaked A batch receipt: %d %v", code, out)
	}
	otherIDs := seed.seedSubmittedInvoicesFor(50, providerB, "HFIB")
	otherBatch, otherVersion := newBatchFor(providerB, otherIDs)
	code, out, _ = submitAs("batchclerk", otherBatch, otherVersion, "hfi-batch-other-provider-submit")
	if code != 200 || out["status"] != "SUBMITTED" {
		t.Fatalf("B grant no longer works for B batch: %d %v", code, out)
	}
	p.restoreScopedGrant(p.actors["batchclerk"].member, role, seed.provider)
	effects = seed.batchEffects(first)
	code, replayed, header = submitAs("batchclerk", first, v1, key)
	if code != 200 || header.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(accepted, replayed) || !reflect.DeepEqual(effects, seed.batchEffects(first)) {
		t.Fatalf("restored A batch receipt: %d %v %v", code, replayed, header)
	}
}

func (s *hf013nAdmissionSeed) seedSubmittedInvoices(n int) []uuid.UUID {
	return s.seedSubmittedInvoicesFor(n, s.provider, "HFI")
}

func (s *hf013nAdmissionSeed) seedSubmittedInvoicesFor(n int, provider uuid.UUID, prefix string) []uuid.UUID {
	s.t.Helper()
	h := s.p.h
	var category, definition, document uuid.UUID
	s.scan(&category, `INSERT INTO catalog.service_category(tenant_id,code,name,domain_code) VALUES($1,$2,'Billing','HEALTH') RETURNING id`, s.p.tenant, prefix+"_ROOT")
	s.scan(&definition, `INSERT INTO catalog.service_definition(tenant_id,category_id,code,name,fulfillment_mode,default_unit_type) VALUES($1,$2,$3,'Consultation','DIRECT','COUNT') RETURNING id`, s.p.tenant, category, prefix+"_CONSULT")
	s.scan(&document, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status,uploaded_at) VALUES($1,$2,$3,'invoice.pdf','application/pdf',1024,sha256($3::text::bytea),'secure','CLEAN',clock_timestamp()) RETURNING id`, s.p.tenant, provider, "pilot/invoices/"+uuid.NewString())
	h.AdminExec(`UPDATE directory.organization o SET tax_number_cipher=decode('00','hex'),tax_number_hash=sha256($3::text::bytea) FROM directory.tenant_organization d WHERE d.tenant_id=$1 AND d.id=$2 AND o.id=d.organization_id`, s.p.tenant, provider, prefix+"-TAX")
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ref := fmt.Sprintf("%s-CLAIM-%03d", prefix, i)
		var claim, version, line uuid.UUID
		s.scan(&claim, `INSERT INTO claim.claim(tenant_id,reference,person_id,program_id,enrollment_id,provider_organization_id,service_date_from,service_date_to,status) VALUES($1,$2,$3,$4,$5,$6,'2026-03-15','2026-03-15','APPROVED') RETURNING id`, s.p.tenant, ref, s.person, s.program, s.enrollment, provider)
		s.scan(&version, `INSERT INTO claim.claim_version(tenant_id,claim_id,version_no,status,submitted_at) VALUES($1,$2,1,'SUBMITTED',clock_timestamp()) RETURNING id`, s.p.tenant, claim)
		s.scan(&line, `INSERT INTO claim.claim_line(tenant_id,version_id,line_no,service_definition_id,unit_type,quantity,line_amount) VALUES($1,$2,1,$3,'COUNT',1,1) RETURNING id`, s.p.tenant, version, definition)
		h.AdminExec(`INSERT INTO claim.line_decision(tenant_id,line_id,decided_in_version_no,decision,approved_quantity,approved_amount,payer_amount,member_amount,reason_code,stage) VALUES($1,$2,1,'APPROVED',1,1,1,0,'CONTRACT_PRICE','AUTO')`, s.p.tenant, line)
		s.scan(&ids[i], `INSERT INTO billing.invoice(tenant_id,provider_organization_id,invoice_number,invoice_date,fiscal_year,provider_tax_id_hash,line_extension_amount,tax_amount,payable_amount,document_id) VALUES($1,$2,$3,'2026-03-15',2026,sha256($5::text::bytea),1,0,1,$4) RETURNING id`, s.p.tenant, provider, fmt.Sprintf("%s-INV-%03d", prefix, i), document, prefix+"-TAX")
		h.AdminExec(`INSERT INTO billing.invoice_claim(tenant_id,invoice_id,claim_id,claim_version_no,allocated_amount,claim_status_before) VALUES($1,$2,$3,1,1,'APPROVED')`, s.p.tenant, ids[i], claim)
		h.AdminExec(`UPDATE billing.invoice SET status='SUBMITTED',submitted_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2`, s.p.tenant, ids[i])
		h.AdminExec(`UPDATE claim.claim SET status='INVOICED' WHERE tenant_id=$1 AND id=$2`, s.p.tenant, claim)
	}
	return ids
}

func (s *hf013nAdmissionSeed) batchEffects(id uuid.UUID) [4]int64 {
	s.t.Helper()
	var out [4]int64
	queries := []string{
		"SELECT count(*) FROM billing.batch WHERE tenant_id=$1 AND id=$2 AND status='SUBMITTED'",
		"SELECT count(*) FROM billing.invoice WHERE tenant_id=$1 AND batch_id=$2",
		"SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND resource_id=$2 AND action_code='batch.submit'",
		"SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1 AND aggregate_id=$2",
	}
	for i, q := range queries {
		if err := s.p.h.Admin.QueryRow(context.Background(), q, s.p.tenant, id).Scan(&out[i]); err != nil {
			s.t.Fatal(err)
		}
	}
	return out
}

func (s *hf013nAdmissionSeed) assertBatchProvenance(id, revision, activation, min, max uuid.UUID) {
	s.t.Helper()
	var detail map[string]any
	if err := s.p.h.Admin.QueryRow(context.Background(), `SELECT detail_json FROM audit.event WHERE tenant_id=$1 AND resource_id=$2 AND action_code='batch.submit'`, s.p.tenant, id).Scan(&detail); err != nil {
		s.t.Fatal(err)
	}
	for k, want := range map[string]any{"policy_decision_batch_count_revision_id": revision.String(),
		"policy_decision_batch_count_activation_id":      activation.String(),
		"policy_decision_batch_count_minimum_content_id": min.String(),
		"policy_decision_batch_count_maximum_content_id": max.String(),
		"policy_decision_batch_count_business_date":      "2026-03-15",
		"policy_decision_batch_count_minimum":            float64(50), "policy_decision_batch_count_maximum": float64(100)} {
		if detail[k] != want {
			s.t.Fatalf("batch %s provenance %s: got %v want %v, detail=%v", id, k, detail[k], want, detail)
		}
	}
}
