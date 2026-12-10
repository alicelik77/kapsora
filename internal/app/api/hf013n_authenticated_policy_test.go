package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	identitydomain "github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// This fixture uses the production API router and PostgreSQL identity authority.
// Its accounts and grants are synthetic setup rows in dbtest's disposable database.
type hf013nPilot struct {
	t      *testing.T
	h      *dbtest.Harness
	router http.Handler
	cfg    config.Config
	ident  identityDeps
	logger *slog.Logger
	policy *policyapp.Service
	tenant uuid.UUID
	other  uuid.UUID
	actors map[string]*hf013nActor
}

type hf013nActor struct {
	id       uuid.UUID
	member   uuid.UUID
	grant    uuid.UUID
	username string
	cookie   *http.Cookie
	csrf     string
}

const hf013nPassword = "Pilot hfi 2026 secure account!"
const hf013nBase = "/api/v1/admin/health-finance-policy"
const hf013nHash = "259a252fabc218367443e34acc0b92ad8063f4ead573d8615797af49348df1d0"

func newHF013nPilot(t *testing.T) *hf013nPilot {
	t.Helper()
	h := dbtest.New(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{}
	cfg.Session.SigningKey = []byte("hf013n-isolated-cookie-signing-key-32")
	cfg.Session.IdleTimeout = 30 * time.Minute
	cfg.Session.AbsoluteLifetime = 24 * time.Hour
	cfg.Session.StepUpWindow = 10 * time.Minute
	cfg.Session.CookieSecure = false
	cfg.Invitations.LinkBase = "http://127.0.0.1:5181"
	ident, err := newIdentity(cfg, h.App, logger)
	if err != nil {
		t.Fatal(err)
	}
	policy := policyapp.NewService(policypg.NewPublicationRepository(h.App,
		identitypg.NewHealthFinancePolicyAuthority(cfg.Session.IdleTimeout), auditpg.New()))
	p := &hf013nPilot{t: t, h: h, cfg: cfg, ident: ident, logger: logger, policy: policy, actors: map[string]*hf013nActor{}}
	p.router = newRouter(routerDeps{cfg: cfg, pool: h.App, logger: logger, ident: ident,
		healthFinancePolicy: policy, limiter: ratelimit.NewPostgres(h.App)})
	prov := identityapp.NewProvisioner(identitypg.NewProvisioningRepository(h.App), nil)
	p.tenant, err = prov.ProvisionTenant(context.Background(), identityapp.ProvisionCommand{
		Code: "HFI" + uuid.NewString()[:8], LegalName: "Synthetic pilot tenant A", DisplayName: "Pilot A"})
	if err != nil {
		t.Fatal(err)
	}
	p.other, err = prov.ProvisionTenant(context.Background(), identityapp.ProvisionCommand{
		Code: "HFO" + uuid.NewString()[:8], LegalName: "Synthetic pilot tenant B", DisplayName: "Pilot B"})
	if err != nil {
		t.Fatal(err)
	}
	h.AdminExec("UPDATE platform.tenant SET default_time_zone='Europe/Istanbul' WHERE id=$1", p.tenant)
	h.AdminExec("UPDATE platform.tenant SET default_time_zone='UTC' WHERE id=$1", p.other)
	for _, name := range []string{"maker", "checker", "reader", "ungranted"} {
		username := "hf013n-" + name + "-" + uuid.NewString()[:8] + "@example.test"
		id, e := ident.service.CreateAccount(context.Background(), username, name, username, hf013nPassword, false)
		if e != nil {
			t.Fatal(e)
		}
		member := h.CreateMembership(p.tenant, id)
		a := &hf013nActor{id: id, member: member, username: username}
		p.actors[name] = a
		if name != "ungranted" {
			permissions := []string{"health_finance_policy.read"}
			switch name {
			case "maker":
				permissions = append(permissions, "health_finance_policy.draft", "health_finance_policy.publish")
			case "checker":
				permissions = append(permissions, "health_finance_policy.publish")
			}
			a.grant = p.grant(p.tenant, member, "HFI_"+strings.ToUpper(name), permissions)
		}
		p.login(name, username, p.tenant)
	}
	otherUsername := "hf013n-other-" + uuid.NewString()[:8] + "@example.test"
	otherID, err := ident.service.CreateAccount(context.Background(), otherUsername, "Other tenant reader", otherUsername, hf013nPassword, false)
	if err != nil {
		t.Fatal(err)
	}
	otherMember := h.CreateMembership(p.other, otherID)
	p.actors["otherReader"] = &hf013nActor{id: otherID, member: otherMember, username: otherUsername}
	p.actors["otherReader"].grant = p.grant(p.other, otherMember, "HFI_OTHER_READER", []string{"health_finance_policy.read", "health_finance_policy.draft", "health_finance_policy.publish"})
	p.login("otherReader", otherUsername, p.other)
	return p
}

func (p *hf013nPilot) grant(tenant, member uuid.UUID, code string, permissions []string) uuid.UUID {
	p.t.Helper()
	var role, grant uuid.UUID
	err := p.h.Admin.QueryRow(context.Background(),
		"INSERT INTO iam.role(tenant_id,code,name) VALUES($1,$2,$3) RETURNING id",
		tenant, code, code).Scan(&role)
	if err != nil {
		p.t.Fatal(err)
	}
	for _, permission := range permissions {
		p.h.AdminExec("INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,$3)",
			tenant, role, permission)
	}
	err = p.h.Admin.QueryRow(context.Background(),
		"INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id) VALUES($1,$2,$3) RETURNING id",
		tenant, member, role).Scan(&grant)
	if err != nil {
		p.t.Fatal(err)
	}
	return grant
}

func (p *hf013nPilot) request(actor, method, path string, body any, headers map[string]string) (int, map[string]any, http.Header) {
	p.t.Helper()
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			p.t.Fatal(err)
		}
		payload = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, payload)
	req.Header.Set("Content-Type", "application/json")
	if a := p.actors[actor]; a != nil {
		if a.cookie != nil {
			req.AddCookie(a.cookie)
		}
		if a.csrf != "" {
			req.Header.Set("X-CSRF-Token", a.csrf)
		}
		req.Header.Set("X-Tenant-ID", p.tenant.String())
		req.Header.Set("X-Kapsora-App", "backoffice")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			p.t.Fatalf("%s %s: status=%d invalid JSON %q: %v", method, path, w.Code, w.Body.String(), err)
		}
	}
	return w.Code, out, w.Header()
}

func (p *hf013nPilot) login(name, username string, tenant uuid.UUID) {
	p.t.Helper()
	a := p.actors[name]
	code, body, headers := p.request("", http.MethodPost, "/api/v1/session/login",
		map[string]any{"username": username, "password": hf013nPassword}, nil)
	if code != 200 {
		p.t.Fatalf("%s login: %d %v", name, code, body)
	}
	for _, c := range (&http.Response{Header: headers}).Cookies() {
		if c.Name == "kapsora_session" || c.Name == "__Host-kapsora_session" {
			a.cookie = c
		}
	}
	if a.cookie == nil {
		p.t.Fatalf("%s: no session cookie: %v", name, headers)
	}
	a.csrf, _ = body["csrfToken"].(string)
	code, body, _ = p.request(name, http.MethodPost, "/api/v1/session/switch-tenant",
		map[string]any{"tenantId": tenant.String()}, nil)
	if code != 200 {
		p.t.Fatalf("%s switch: %d %v", name, code, body)
	}
}

func (p *hf013nPilot) stepUp(name string) {
	p.t.Helper()
	code, body, _ := p.request(name, http.MethodPost, "/api/v1/session/step-up",
		map[string]any{"password": hf013nPassword}, nil)
	if code != 200 {
		p.t.Fatalf("%s step-up: %d %v", name, code, body)
	}
}

func (p *hf013nPilot) command(name, method, path string, body any, head uuid.UUID, key string) (int, map[string]any, http.Header) {
	headers := map[string]string{"Idempotency-Key": key}
	if head == uuid.Nil {
		headers["If-Match"] = "\"none\""
	} else {
		headers["If-Match"] = "\"" + head.String() + "\""
	}
	return p.request(name, method, hf013nBase+path, body, headers)
}

func (p *hf013nPilot) must(name, method, path string, body any, head uuid.UUID, key string, want int) map[string]any {
	p.t.Helper()
	code, out, _ := p.command(name, method, path, body, head, key)
	if code != want {
		p.t.Fatalf("%s %s: %d want %d: %v", method, path, code, want, out)
	}
	return out
}

func hf013nID(t *testing.T, body map[string]any, key string) uuid.UUID {
	t.Helper()
	raw, ok := body[key].(string)
	if !ok {
		t.Fatalf("%s absent: %v", key, body)
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (p *hf013nPilot) content(field, value string, source map[string]any) uuid.UUID {
	p.t.Helper()
	body := map[string]any{"key": field, "scope": "tenant", "payerId": nil, "currency": nil,
		"value": value, "reasonCode": "OPERATING_REQUIREMENT"}
	if source != nil {
		body["sourceEvidence"] = []any{source}
		body["supportedSourceEvidenceVersion"] = 1
	}
	out := p.must("maker", http.MethodPost, "/contents", body, uuid.Nil, "hfi-content-"+uuid.NewString(), 201)
	return hf013nID(p.t, out, "contentVersionId")
}

func (p *hf013nPilot) publish(head uuid.UUID, entries []map[string]any, sourced bool) uuid.UUID {
	p.t.Helper()
	out := p.must("maker", http.MethodPost, "/schedules",
		map[string]any{"entries": entries, "reasonCode": "OPERATING_REQUIREMENT"},
		head, "hfi-submit-"+uuid.NewString(), 201)
	schedule := hf013nID(p.t, out, "scheduleRevisionId")
	body := map[string]any{"reasonCode": "OPERATING_REQUIREMENT"}
	if sourced {
		body["supportedSourceEvidenceVersion"] = 1
	}
	p.must("checker", http.MethodPost, "/schedules/"+schedule.String()+"/publish", body,
		head, "hfi-publish-"+uuid.NewString(), 200)
	return schedule
}

func hf013nEntry(id uuid.UUID, from string) map[string]any {
	return map[string]any{"contentVersionId": id.String(), "effectiveFrom": from, "effectiveTo": nil}
}

func hf013nEntryTo(id uuid.UUID, from, to string) map[string]any {
	return map[string]any{"contentVersionId": id.String(), "effectiveFrom": from, "effectiveTo": to}
}

func hf013nEvidence(rule, page, note string) map[string]any {
	return map[string]any{"sourceId": "ISBANK_MEDIGAP_ST_KK", "title": "MEDIGAP facility guide",
		"revision": "1.9", "sha256": hf013nHash, "locator": "physical PDF page " + page,
		"sourceRuleId": rule, "basis": "PROJECT_BASELINE", "note": note}
}

type hf013nPublicationEffects struct {
	publications    int
	commandReceipts int
	businessAudits  int
	outboxEvents    int
	headVersion     int64
}

func (p *hf013nPilot) publicationEffects(schedule uuid.UUID) hf013nPublicationEffects {
	p.t.Helper()
	var effects hf013nPublicationEffects
	err := p.h.Admin.QueryRow(context.Background(),
		`SELECT
		 (SELECT count(*) FROM platform.health_finance_policy_publication WHERE tenant_id=$1 AND schedule_id=$2),
		 (SELECT count(*) FROM platform.health_finance_policy_command_receipt WHERE tenant_id=$1 AND actor_id=$3 AND operation_code='schedule.publish'),
		 (SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='health_finance_policy.schedule.publish' AND resource_id=$2 AND outcome='SUCCESS'),
		 (SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1),
		 (SELECT row_version FROM platform.health_finance_policy_head WHERE tenant_id=$1)`,
		p.tenant, schedule, p.actors["checker"].id).Scan(&effects.publications, &effects.commandReceipts,
		&effects.businessAudits, &effects.outboxEvents, &effects.headVersion)
	if err != nil {
		p.t.Fatal(err)
	}
	return effects
}

func TestHF013nAuthenticatedPolicyPilot(t *testing.T) {
	p := newHF013nPilot(t)
	p.stepUp("maker")
	p.stepUp("checker")
	p.stepUp("otherReader")
	// A complete legacy-equivalent pair for each activated consumer.
	b3 := p.content("health.inpatient.backdate_days", "3", nil)
	f30 := p.content("health.inpatient.future_days", "30", nil)
	min1 := p.content("billing.batch_min_invoices", "1", nil)
	max500 := p.content("billing.batch_max_invoices", "500", nil)
	legacy := p.publish(uuid.Nil, []map[string]any{hf013nEntry(b3, "2026-01-01"),
		hf013nEntry(f30, "2026-01-01"), hf013nEntry(min1, "2026-01-01"), hf013nEntry(max500, "2026-01-01")}, false)
	preview := func(path string) map[string]any {
		code, out, _ := p.request("checker", http.MethodPost, hf013nBase+path,
			map[string]any{"expectedHeadRevisionId": legacy.String()}, nil)
		if code != 200 || out["ready"] != true {
			t.Fatalf("preview %s: %d %v", path, code, out)
		}
		return out
	}
	a := preview("/admission-activation/preview")
	if a["numericParityProven"] != true || a["tenantZone"] != "Europe/Istanbul" {
		t.Fatalf("admission parity: %v", a)
	}
	aBody := map[string]any{"expectedHeadRevisionId": legacy.String(), "reviewFingerprint": a["reviewFingerprint"],
		"tenantZone": "Europe/Istanbul", "dateBasis": "tenant_calendar_day",
		"dateTransitionAck": "utc_to_tenant_calendar_day_v1", "reasonCode": "OPERATING_REQUIREMENT"}
	aResult := p.must("checker", http.MethodPost, "/admission-activation", aBody, legacy, "hfi-activate-admission", 201)
	admissionActivation := hf013nID(t, aResult, "activationId")
	b := preview("/batch-count-activation/preview")
	if b["countPredicateParityProven"] != true {
		t.Fatalf("batch parity: %v", b)
	}
	bResult := p.must("checker", http.MethodPost, "/batch-count-activation",
		map[string]any{"expectedHeadRevisionId": legacy.String(), "reviewFingerprint": b["reviewFingerprint"],
			"reasonCode": "OPERATING_REQUIREMENT"}, legacy, "hfi-activate-count", 201)
	batchActivation := hf013nID(t, bResult, "activationId")
	if admissionActivation == uuid.Nil || batchActivation == uuid.Nil {
		t.Fatal("missing activation")
	}

	admissionSource := hf013nEvidence("MED-INPAT-001", "9",
		"Limited local admission-date window mapping; no payer or other inpatient workflow mapping.")
	countSource := hf013nEvidence("MED-BATCH-001", "19",
		"Regular numeric 50/100 pilot mapping only; no monthly exception or A/Y/G mapping.")
	b10 := p.content("health.inpatient.backdate_days", "10", admissionSource)
	f0 := p.content("health.inpatient.future_days", "0", admissionSource)
	admission := p.publish(legacy, []map[string]any{hf013nEntryTo(b3, "2026-01-01", "2026-03-15"), hf013nEntryTo(f30, "2026-01-01", "2026-03-15"),
		hf013nEntry(min1, "2026-01-01"), hf013nEntry(max500, "2026-01-01"),
		hf013nEntry(b10, "2026-03-15"), hf013nEntry(f0, "2026-03-15")}, true)
	min50 := p.content("billing.batch_min_invoices", "50", countSource)
	max100 := p.content("billing.batch_max_invoices", "100", countSource)
	final := p.publish(admission, []map[string]any{hf013nEntryTo(b3, "2026-01-01", "2026-03-15"), hf013nEntryTo(f30, "2026-01-01", "2026-03-15"),
		hf013nEntryTo(min1, "2026-01-01", "2026-03-15"), hf013nEntryTo(max500, "2026-01-01", "2026-03-15"),
		hf013nEntry(b10, "2026-03-15"), hf013nEntry(f0, "2026-03-15"),
		hf013nEntry(min50, "2026-03-15"), hf013nEntry(max100, "2026-03-15")}, true)
	if code, out, _ := p.request("", http.MethodGet, hf013nBase+"/head", nil, nil); code != 401 {
		t.Fatalf("missing session read: %d %v", code, out)
	}
	if code, out, _ := p.request("ungranted", http.MethodGet, hf013nBase+"/head", nil, nil); code != 403 {
		t.Fatalf("absent grant read: %d %v", code, out)
	}
	if code, out, _ := p.request("checker", http.MethodGet, hf013nBase+"/head", nil,
		map[string]string{"X-Tenant-ID": p.other.String()}); code != 403 {
		t.Fatalf("wrong active tenant: %d %v", code, out)
	}
	if code, out, _ := p.request("otherReader", http.MethodGet, hf013nBase+"/contents/"+b10.String(),
		nil, map[string]string{"X-Tenant-ID": p.other.String()}); code != 404 {
		t.Fatalf("cross-tenant content read: %d %v", code, out)
	}
	if code, out, _ := p.request("otherReader", http.MethodGet, hf013nBase+"/schedules/"+final.String(),
		nil, map[string]string{"X-Tenant-ID": p.other.String()}); code != 404 {
		t.Fatalf("cross-tenant schedule read: %d %v", code, out)
	}
	if code, out, _ := p.request("maker", http.MethodPost, hf013nBase+"/contents",
		map[string]any{"key": "health.inpatient.backdate_days", "scope": "tenant", "payerId": nil, "currency": nil,
			"value": "10", "reasonCode": "OPERATING_REQUIREMENT"},
		map[string]string{"X-CSRF-Token": "", "Idempotency-Key": "hfi-csrf-" + uuid.NewString()}); code != 403 {
		t.Fatalf("missing CSRF write: %d %v", code, out)
	}
	if code, out, _ := p.request("otherReader", http.MethodPost, hf013nBase+"/schedules/"+final.String()+"/publish",
		map[string]any{"reasonCode": "OPERATING_REQUIREMENT", "supportedSourceEvidenceVersion": 1},
		map[string]string{"X-Tenant-ID": p.other.String(), "If-Match": "\"none\"", "Idempotency-Key": "hfi-cross-" + uuid.NewString()}); code != 404 {
		t.Fatalf("cross-tenant publish: %d %v", code, out)
	}
	for _, pair := range []struct {
		id     uuid.UUID
		source map[string]any
	}{{b10, admissionSource}, {f0, admissionSource},
		{min50, countSource}, {max100, countSource}} {
		code, out, _ := p.request("reader", http.MethodGet, hf013nBase+"/contents/"+pair.id.String(), nil, nil)
		if code != 200 || out["sourceCoverage"] != "REFERENCED" {
			t.Fatalf("source content: %d %v", code, out)
		}
		items, ok := out["sourceEvidence"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("source count: %v", out)
		}
		source, ok := items[0].(map[string]any)
		if !ok || !reflect.DeepEqual(source, pair.source) {
			t.Fatalf("source identity/locator/basis mismatch: got=%v want=%v", source, pair.source)
		}
	}
	code, head, _ := p.request("reader", http.MethodGet, hf013nBase+"/head", nil, nil)
	if code != 200 || head["headRevisionId"] != final.String() {
		t.Fatalf("final head: %d %v", code, head)
	}
	if code, out, _ := p.command("maker", http.MethodPost, "/schedules",
		map[string]any{"entries": []map[string]any{hf013nEntry(b3, "2026-01-01")},
			"reasonCode": "OPERATING_REQUIREMENT"}, legacy, "hfi-stale-"+uuid.NewString()); code != 412 {
		t.Fatalf("stale expected head: %d %v", code, out)
	}
	// Same-key publish replay returns its original identity and never adds effects.
	key := "hfi-corrective-" + uuid.NewString()
	corrected := hf013nEvidence("MED-INPAT-001", "9", "Corrected limited admission mapping annotation.")
	correctedBack := p.content("health.inpatient.backdate_days", "10", corrected)
	submit := p.must("maker", http.MethodPost, "/schedules", map[string]any{"reasonCode": "OPERATING_REQUIREMENT",
		"entries": []map[string]any{hf013nEntryTo(b3, "2026-01-01", "2026-03-15"), hf013nEntryTo(f30, "2026-01-01", "2026-03-15"),
			hf013nEntryTo(min1, "2026-01-01", "2026-03-15"), hf013nEntryTo(max500, "2026-01-01", "2026-03-15"),
			hf013nEntry(correctedBack, "2026-03-15"), hf013nEntry(f0, "2026-03-15"),
			hf013nEntry(min50, "2026-03-15"), hf013nEntry(max100, "2026-03-15")}},
		final, "hfi-corrective-submit-"+uuid.NewString(), 201)
	correctiveID := hf013nID(t, submit, "scheduleRevisionId")
	pubBody := map[string]any{"reasonCode": "OPERATING_REQUIREMENT", "supportedSourceEvidenceVersion": 1}
	path := "/schedules/" + correctiveID.String() + "/publish"
	if code, out, _ := p.command("maker", http.MethodPost, path, pubBody, final, "hfi-self-"+uuid.NewString()); code != 409 {
		t.Fatalf("maker self-publication: %d %v", code, out)
	}
	if code, out, _ := p.request("reader", http.MethodGet, hf013nBase+"/head", nil, nil); code != 200 || out["headRevisionId"] != final.String() {
		t.Fatalf("self-publication changed head: %d %v", code, out)
	}
	first := p.must("checker", http.MethodPost, path, pubBody, final, key, 200)
	firstEffects := p.publicationEffects(correctiveID)
	if firstEffects.publications != 1 || firstEffects.businessAudits != 1 || firstEffects.commandReceipts < 1 {
		t.Fatalf("first publication effects: %+v", firstEffects)
	}
	replayCode, replayed, header := p.command("checker", http.MethodPost, path, pubBody, final, key)
	if replayCode != 200 || header.Get("Idempotent-Replayed") != "true" ||
		!reflect.DeepEqual(replayed, first) || p.publicationEffects(correctiveID) != firstEffects {
		t.Fatalf("publish replay: %d %v %v", replayCode, replayed, header)
	}
	code, old, _ := p.request("reader", http.MethodGet, hf013nBase+"/contents/"+b10.String(), nil, nil)
	if code != 200 || old["sourceEvidence"].([]any)[0].(map[string]any)["note"] != admissionSource["note"] {
		t.Fatalf("old immutable annotation changed: %d %v", code, old)
	}
	// Revoking the checker grant blocks exact replay before the service receipt.
	p.h.AdminExec("UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1", p.actors["checker"].grant)
	replayCode, replayed, _ = p.command("checker", http.MethodPost, path, pubBody, final, key)
	if replayCode != 403 || replayed["code"] != "PERMISSION_DENIED" || p.publicationEffects(correctiveID) != firstEffects {
		t.Fatalf("revoked checker replay: %d %v", replayCode, replayed)
	}
	if code, out, _ := p.request("", http.MethodPost, hf013nBase+"/contents",
		map[string]any{"key": "health.inpatient.backdate_days", "scope": "tenant", "payerId": nil, "currency": nil,
			"value": "10", "reasonCode": "OPERATING_REQUIREMENT"},
		map[string]string{"Idempotency-Key": "hfi-no-session-" + uuid.NewString()}); code != 401 {
		t.Fatalf("missing session write: %d %v", code, out)
	}
	p.h.AdminExec("UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1",
		identitydomain.TokenHash(p.actors["maker"].cookie.Value))
	if code, out, _ := p.request("maker", http.MethodPost, hf013nBase+"/contents",
		map[string]any{"key": "health.inpatient.backdate_days", "scope": "tenant", "payerId": nil, "currency": nil,
			"value": "10", "reasonCode": "OPERATING_REQUIREMENT"},
		map[string]string{"Idempotency-Key": "hfi-stale-stepup-" + uuid.NewString()}); code != 403 {
		t.Fatalf("stale step-up write: %d %v", code, out)
	}
	// An expired and then revoked session cannot retrieve even a previously
	// published immutable source. Each request passes LoadSession again.
	reader := p.actors["reader"]
	p.h.AdminExec("UPDATE iam.session SET expires_at=created_at+interval '1 millisecond' WHERE id_hash=$1",
		identitydomain.TokenHash(reader.cookie.Value))
	if code, out, _ := p.request("reader", http.MethodGet, hf013nBase+"/head", nil, nil); code != 401 {
		t.Fatalf("expired session read: %d %v", code, out)
	}
	otherReader := p.actors["otherReader"]
	p.h.AdminExec("UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1",
		identitydomain.TokenHash(otherReader.cookie.Value))
	if code, out, _ := p.request("otherReader", http.MethodGet, hf013nBase+"/head", nil,
		map[string]string{"X-Tenant-ID": p.other.String()}); code != 401 {
		t.Fatalf("revoked session read: %d %v", code, out)
	}
}
