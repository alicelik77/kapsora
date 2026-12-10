package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	claimapp "github.com/celikbros/kapsora/internal/claim/application"
	claimpg "github.com/celikbros/kapsora/internal/claim/infrastructure/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

type claimAuthorityFixture struct {
	t         *testing.T
	p         *hf013nPilot
	seed      *hf013nAdmissionSeed
	a, b      uuid.UUID
	serviceID uuid.UUID
}

func newClaimAuthorityFixture(t *testing.T) *claimAuthorityFixture {
	t.Helper()
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	cursors, err := httpx.NewCursorCodec([]byte("claim-authority-review-cursor-key-32"))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := claimapp.New(claimapp.Deps{Pool: p.h.App, Repo: claimpg.New(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, claims: claims, limiter: ratelimit.NewPostgres(p.h.App)})
	f := &claimAuthorityFixture{t: t, p: p, seed: seed, a: seed.provider,
		b: p.h.CreateTenantOrganization(p.tenant, "Claim authority B", "PROVIDER")}
	seed.scan(&f.serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	return f
}

func (f *claimAuthorityFixture) body(provider uuid.UUID, label string) map[string]any {
	return map[string]any{
		"personId": f.seed.person.String(), "programId": f.seed.program.String(),
		"enrollmentId": f.seed.enrollment.String(), "providerOrganizationId": provider.String(),
		"serviceDateFrom": "2026-03-15", "serviceDateTo": "2026-03-15",
		"lines": []any{map[string]any{
			"lineNo": 1, "serviceDefinitionId": f.serviceID.String(), "unitType": "NIGHT",
			"quantity": "1", "unitAmount": "1", "lineAmount": "1",
			"description": label,
		}},
	}
}

func (f *claimAuthorityFixture) create(actor string, provider uuid.UUID, label string) string {
	f.t.Helper()
	status, body, _ := f.p.request(actor, http.MethodPost, "/api/v1/claims/", f.body(provider, label),
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "claim-auth-" + uuid.NewString()})
	if status != http.StatusCreated {
		f.t.Fatalf("create %s claim: status=%d body=%v", label, status, body)
	}
	id, ok := body["id"].(string)
	if !ok || id == "" {
		f.t.Fatalf("created claim lacks ID: %v", body)
	}
	return id
}

func (f *claimAuthorityFixture) raw(actor, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	return clinicalReviewRaw(f.t, f.p, actor, method, path, body, headers)
}

type claimAuthorityEffectCounts struct {
	claims, versions, decisions, adjustments, receipts int
	businessAudit, successfulAccess, outbox            int
	shared                                             reportStayEffectCounts
}

func (f *claimAuthorityFixture) effects() claimAuthorityEffectCounts {
	f.t.Helper()
	count := func(query string) int {
		f.t.Helper()
		var n int
		if err := f.p.h.Admin.QueryRow(context.Background(), query, f.p.tenant).Scan(&n); err != nil {
			f.t.Fatal(err)
		}
		return n
	}
	return claimAuthorityEffectCounts{
		claims:           count(`SELECT count(*) FROM claim.claim WHERE tenant_id=$1`),
		versions:         count(`SELECT count(*) FROM claim.claim_version WHERE tenant_id=$1`),
		decisions:        count(`SELECT count(*) FROM claim.line_decision WHERE tenant_id=$1`),
		adjustments:      count(`SELECT count(*) FROM claim.adjustment WHERE tenant_id=$1`),
		receipts:         count(`SELECT count(*) FROM system.idempotency_record WHERE tenant_id=$1 AND response_status BETWEEN 200 AND 299`),
		businessAudit:    count(`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND event_category='BUSINESS'`),
		successfulAccess: count(`SELECT count(*) FROM audit.access_event WHERE tenant_id=$1 AND outcome='SUCCESS'`),
		outbox:           count(`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`),
		shared:           reportStayEffects(f.t, f.p),
	}
}

func (f *claimAuthorityFixture) readyOutpatientSource(provider uuid.UUID) string {
	f.t.Helper()
	p := f.p
	caseID := uuid.MustParse(f.seed.newCaseFor(provider))
	p.h.AdminExec(`UPDATE health.health_case SET case_type='OUTPATIENT' WHERE tenant_id=$1 AND id=$2`, p.tenant, caseID)
	var requestID, versionID, itemID, authorizationID, encounterID, codeSystem, codeValue uuid.UUID
	f.seed.scan(&requestID, `INSERT INTO service.service_request
		(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
		 provider_tenant_organization_id,service_date,channel,status,submitted_at)
		VALUES($1,$2,'PREAUTHORIZATION',$3,$4,$5,$6,'2026-03-15','PROVIDER_PORTAL',
		'APPROVED',clock_timestamp()) RETURNING id`, p.tenant,
		"SR-CLAIM-"+uuid.NewString()[:12], f.seed.person, f.seed.program, f.seed.enrollment, provider)
	f.seed.scan(&versionID, `INSERT INTO service.service_request_version
		(tenant_id,service_request_id,version_no,status) VALUES($1,$2,1,'DRAFT') RETURNING id`, p.tenant, requestID)
	f.seed.scan(&itemID, `INSERT INTO service.service_request_item
		(tenant_id,service_request_version_id,line_no,service_definition_id,requested_quantity,unit_type)
		VALUES($1,$2,1,$3,1,'NIGHT') RETURNING id`, p.tenant, versionID, f.serviceID)
	p.h.AdminExec(`UPDATE service.service_request_version SET status='SUBMITTED',submitted_at=clock_timestamp(),
		snapshot_json='{}'::jsonb WHERE tenant_id=$1 AND id=$2`, p.tenant, versionID)
	f.seed.scan(&authorizationID, `INSERT INTO service.authorization
		(tenant_id,request_id,authorization_reference,valid_from,valid_to,idempotency_key)
		VALUES($1,$2,$3,'2026-03-15T00:00:00Z','2027-01-01T00:00:00Z',$4) RETURNING id`,
		p.tenant, requestID, "AUTH-CLAIM-"+uuid.NewString()[:12], "claim-auth-"+uuid.NewString())
	p.h.AdminExec(`INSERT INTO service.authorization_item
		(tenant_id,authorization_id,request_item_id,service_definition_id,approved_quantity,approved_amount)
		VALUES($1,$2,$3,$4,1,1)`, p.tenant, authorizationID, itemID, f.serviceID)
	p.h.AdminExec(`UPDATE health.health_case SET service_request_id=$3 WHERE tenant_id=$1 AND id=$2`,
		p.tenant, caseID, requestID)
	f.seed.scan(&encounterID, `INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at,ended_at,branch_code)
		VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z','2026-03-15T13:00:00Z','GENERAL') RETURNING id`,
		p.tenant, caseID)
	f.seed.scan(&codeSystem, `INSERT INTO catalog.code_system
		(tenant_id,code,name,version,authority,valid_from)
		VALUES($1,$2,'ICD-10','2026','WHO','2026-01-01') RETURNING id`,
		p.tenant, "ICD10CLAIM"+strings.ToUpper(uuid.NewString()[:8]))
	f.seed.scan(&codeValue, `INSERT INTO catalog.code_value
		(tenant_id,code_system_id,code,display,valid_from)
		VALUES($1,$2,'Z00.0','General examination','2026-01-01') RETURNING id`, p.tenant, codeSystem)
	p.h.AdminExec(`INSERT INTO health.diagnosis
		(tenant_id,encounter_id,code_system_id,code_value_id,diagnosis_type,sensitive)
		VALUES($1,$2,$3,$4,'PRIMARY',false)`, p.tenant, encounterID, codeSystem, codeValue)
	return caseID.String()
}

func (f *claimAuthorityFixture) submittedClaim(provider uuid.UUID, label string) string {
	f.t.Helper()
	f.p.h.AdminExec(`INSERT INTO provider.provider_profile
		(tenant_id,tenant_organization_id,provider_type,status)
		VALUES($1,$2,'HOSPITAL','ACTIVE') ON CONFLICT DO NOTHING`, f.p.tenant, provider)
	f.p.scopedConsumerActor("claimpipeline", f.a, f.b, "claim.create", "claim.submit")
	id := f.create("claimpipeline", provider, label)
	response := f.raw("claimpipeline", http.MethodPost, "/api/v1/claims/"+id+"/submit", nil,
		map[string]string{"If-Match": `"1"`, "Idempotency-Key": "claim-pipeline-" + uuid.NewString()})
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"status":"PENDING_FINANCIAL"`)) {
		f.t.Fatalf("submitted pipeline claim: status=%d body=%s", response.Code, response.Body.String())
	}
	return id
}

func (f *claimAuthorityFixture) claimVersion(id string) int {
	f.t.Helper()
	var version int
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM claim.claim
		WHERE tenant_id=$1 AND id=$2`, f.p.tenant, uuid.MustParse(id)).Scan(&version); err != nil {
		f.t.Fatal(err)
	}
	return version
}

func claimAuthorityDecisionBody() map[string]any {
	return map[string]any{"decisions": []any{map[string]any{
		"lineNo": 1, "decision": "APPROVED", "approvedQuantity": "1",
		"approvedAmount": "1", "payerAmount": "1", "memberAmount": "0",
		"reasonCode": "REVIEWED",
	}}}
}

// A command grant for B must not extend an otherwise A-only claim.read grant.
func TestClaimAuthorityReadUsesReadGrant(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	cursors, err := httpx.NewCursorCodec([]byte("claim-authority-review-cursor-key-32"))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := claimapp.New(claimapp.Deps{Pool: p.h.App, Repo: claimpg.New(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, claims: claims, limiter: ratelimit.NewPostgres(p.h.App)})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Claim authority B", "PROVIDER")
	p.scopedConsumerActor("claimauthseed", a, b, "claim.create")
	_, readRole := p.scopedConsumerActor("claimauthread", a, b, "claim.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, readRole, b)
	clinicalReviewGrant(p, "claimauthread", "CLAIM_AUTH_CREATE_B", "claim.create", b)
	var serviceID uuid.UUID
	seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	createBody := map[string]any{
		"personId": seed.person.String(), "programId": seed.program.String(),
		"enrollmentId": seed.enrollment.String(), "providerOrganizationId": b.String(),
		"serviceDateFrom": "2026-03-15", "serviceDateTo": "2026-03-15",
		"lines": []any{map[string]any{
			"lineNo": 1, "serviceDefinitionId": serviceID.String(), "unitType": "NIGHT",
			"quantity": "1", "unitAmount": "1", "lineAmount": "1",
			"description": "CLAIM_AUTH_B_PRIVATE",
		}},
	}
	created, body, _ := p.request("claimauthseed", http.MethodPost, "/api/v1/claims/", createBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "claim-auth-red-" + uuid.NewString()})
	if created != http.StatusCreated {
		t.Fatalf("seed B claim: status=%d body=%v", created, body)
	}
	id, ok := body["id"].(string)
	if !ok || id == "" {
		t.Fatalf("seed B claim lacked id: %v", body)
	}
	status, result, _ := p.request("claimauthread", http.MethodGet, "/api/v1/claims/"+id, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound {
		t.Fatalf("read A plus unrelated create B disclosed claim B: status=%d body=%v", status, result)
	}
}

func TestClaimAuthorityNineReadSurfacesUseTheirOwnGrant(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("claimreadsseed", f.a, f.b, "claim.create")
	claimA := f.create("claimreadsseed", f.a, "CLAIM_READ_A")
	claimB := f.create("claimreadsseed", f.b, "CLAIM_READ_B_PRIVATE")
	_, readRole := p.scopedConsumerActor("claimreadsactor", f.a, f.b, "claim.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, readRole, f.b)
	clinicalReviewGrant(p, "claimreadsactor", "CLAIM_READS_CREATE_B", "claim.create", f.b)
	clinicalReviewGrant(p, "claimreadsactor", "CLAIM_READS_FIN_B", "claim.financial.review", f.b)
	paths := []string{
		"/api/v1/claims/" + claimB,
		"/api/v1/claims/" + claimB + "/versions",
		"/api/v1/claims/" + claimB + "/versions/1",
		"/api/v1/claims/" + claimB + "/invoice-readiness",
		"/api/v1/claims/" + claimB + "/adjustments",
	}
	for _, path := range paths {
		status, body, _ := p.request("claimreadsactor", http.MethodGet, path, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusNotFound {
			t.Errorf("read grant A plus unrelated B grants exposed %s: status=%d body=%v", path, status, body)
		}
	}
	for _, path := range []string{
		"/api/v1/claims/?limit=1",
		"/api/v1/claims/?limit=1&providerOrganizationId=" + url.QueryEscape(f.b.String()),
		"/api/v1/claims/?limit=1&personId=" + url.QueryEscape(f.seed.person.String()),
	} {
		status, body, _ := p.request("claimreadsactor", http.MethodGet, path, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusOK {
			t.Errorf("scoped claim list %s status=%d body=%v", path, status, body)
			continue
		}
		encoded, _ := json.Marshal(body)
		if bytes.Contains(encoded, []byte(claimB)) || bytes.Contains(encoded, []byte("CLAIM_READ_B_PRIVATE")) {
			t.Errorf("scoped claim list %s contains B: %s", path, encoded)
		}
		if path == "/api/v1/claims/?limit=1" && !bytes.Contains(encoded, []byte(claimA)) {
			t.Errorf("scoped first page lost A claim: %s", encoded)
		}
	}
	status, body, _ := p.request("claimreadsactor", http.MethodGet,
		"/api/v1/providers/"+f.b.String()+"/earnings", nil, map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusForbidden {
		t.Errorf("earnings borrowed unrelated B grant: status=%d body=%v", status, body)
	}
	status, body, _ = p.request("claimreadsactor", http.MethodGet, "/api/v1/claims/"+claimA, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK || body["id"] != claimA {
		t.Fatalf("A read positive: status=%d body=%v", status, body)
	}
}

func TestClaimAuthorityCreateAndDraftCommandsUseCreateGrant(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("claimcommandsseed", f.a, f.b, "claim.create")
	claimB := f.create("claimcommandsseed", f.b, "CLAIM_COMMAND_B_PRIVATE")
	_, createRole := p.scopedConsumerActor("claimcommandsactor", f.a, f.b, "claim.create")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, createRole, f.b)
	clinicalReviewGrant(p, "claimcommandsactor", "CLAIM_COMMANDS_READ_B", "claim.read", f.b)
	clinicalReviewGrant(p, "claimcommandsactor", "CLAIM_COMMANDS_CLINICAL_B", "health.clinical.read", f.b)
	createStatus, createBody, _ := p.request("claimcommandsactor", http.MethodPost, "/api/v1/claims/",
		f.body(f.b, "CLAIM_COMMAND_DENIED"), map[string]string{"X-Kapsora-App": "provider",
			"Idempotency-Key": "claim-auth-denied-create-" + uuid.NewString()})
	if createStatus != http.StatusForbidden {
		t.Errorf("create A plus read B created B: status=%d body=%v", createStatus, createBody)
	}
	for _, tc := range []struct {
		method, suffix string
		body           any
	}{
		{http.MethodPatch, "", map[string]any{"serviceDateFrom": "2026-03-15", "serviceDateTo": "2026-03-15"}},
		{http.MethodPut, "/lines", map[string]any{"lines": f.body(f.b, "CLAIM_COMMAND_DENIED")["lines"]}},
	} {
		status, body, _ := p.request("claimcommandsactor", tc.method, "/api/v1/claims/"+claimB+tc.suffix,
			tc.body, map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`,
				"Idempotency-Key": "claim-auth-denied-write-" + uuid.NewString()})
		if status != http.StatusNotFound {
			t.Errorf("%s %s borrowed read B: status=%d body=%v", tc.method, tc.suffix, status, body)
		}
	}
	var count int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM claim.claim WHERE tenant_id=$1 AND provider_organization_id=$2`,
		p.tenant, f.b).Scan(&count); err != nil || count != 1 {
		t.Fatalf("denied B creates changed claims: count=%d err=%v", count, err)
	}
	var version int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM claim.claim WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(claimB)).Scan(&version); err != nil || version != 1 {
		t.Fatalf("denied B draft writes changed row version: version=%d err=%v", version, err)
	}
}

func TestClaimAuthorityFixedCommandReceiptsKeepOriginalProvider(t *testing.T) {
	for _, tc := range []struct {
		name, permission, method, suffix string
		want                             int
		payload                          func(*claimAuthorityFixture) any
	}{
		{"create", "claim.create", http.MethodPost, "", http.StatusCreated,
			func(f *claimAuthorityFixture) any { return f.body(f.a, "CLAIM_RECEIPT_CREATE_A") }},
		{"patch", "claim.create", http.MethodPatch, "", http.StatusOK,
			func(_ *claimAuthorityFixture) any {
				return map[string]any{"serviceDateFrom": "2026-03-15", "serviceDateTo": "2026-03-15"}
			}},
		{"lines", "claim.create", http.MethodPut, "/lines", http.StatusOK,
			func(f *claimAuthorityFixture) any {
				return map[string]any{"lines": f.body(f.a, "CLAIM_RECEIPT_LINES_A")["lines"]}
			}},
		{"cancel", "claim.cancel", http.MethodPost, "/cancel", http.StatusOK,
			func(_ *claimAuthorityFixture) any { return map[string]any{"reasonCode": "PROVIDER_WITHDRAWAL"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newClaimAuthorityFixture(t)
			p := f.p
			p.scopedConsumerActor("claimreceiptseed", f.a, f.b, "claim.create")
			actor := "claimreceipt" + tc.name
			grantA, role := p.scopedConsumerActor(actor, f.a, f.b, tc.permission)
			path := "/api/v1/claims/"
			if tc.name != "create" {
				path += f.create("claimreceiptseed", f.a, "CLAIM_RECEIPT_"+tc.name) + tc.suffix
			}
			headers := map[string]string{"Idempotency-Key": "claim-authority-" + tc.name + "-" + uuid.NewString()}
			if tc.name != "create" {
				headers["If-Match"] = `"1"`
			}
			payload := tc.payload(f)
			first := f.raw(actor, tc.method, path, payload, headers)
			if first.Code != tc.want {
				t.Fatalf("initial %s receipt: status=%d body=%s", tc.name, first.Code, first.Body.String())
			}
			var claim map[string]any
			if err := json.Unmarshal(first.Body.Bytes(), &claim); err != nil {
				t.Fatal(err)
			}
			claimID, ok := claim["id"].(string)
			if !ok || claimID == "" || claim["providerOrganizationId"] != f.a.String() {
				t.Fatalf("initial %s lacked original A identity: %v", tc.name, claim)
			}
			baseline := f.effects()
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
			denied := f.raw(actor, tc.method, path, payload, headers)
			if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
				denied.Header().Get("Idempotent-Replayed") == "true" {
				t.Fatalf("%s replay borrowed retained B operation grant: status=%d body=%s", tc.name, denied.Code, denied.Body.String())
			}
			if got := f.effects(); got != baseline {
				t.Fatalf("%s denied replay changed effects: before=%+v after=%+v", tc.name, baseline, got)
			}
			p.restoreScopedGrant(p.actors[actor].member, role, f.a)
			restored := f.raw(actor, tc.method, path, payload, headers)
			if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
				restored.Header().Get("ETag") != first.Header().Get("ETag") ||
				restored.Header().Get("Idempotent-Replayed") != "true" {
				t.Fatalf("%s restored receipt changed: first=%d %s restored=%d %s replay=%q",
					tc.name, first.Code, first.Body.String(), restored.Code, restored.Body.String(),
					restored.Header().Get("Idempotent-Replayed"))
			}
			if got := f.effects(); got != baseline {
				t.Fatalf("%s restored replay duplicated effects: before=%+v after=%+v", tc.name, baseline, got)
			}
		})
	}
}

// These persisted claims have a real authenticated owner and a valid pending
// status.  A denied reviewer must be refused before row-version or downstream
// review processing, so the four commands cannot use the other stage's scope.
func TestClaimAuthorityReviewCommandsSelectExactStageScope(t *testing.T) {
	for _, stage := range []struct {
		name, status, ownPermission, unrelatedPermission string
	}{
		{"medical", "PENDING_MEDICAL", "claim.medical.review", "claim.financial.review"},
		{"financial", "PENDING_FINANCIAL", "claim.financial.review", "claim.medical.review"},
	} {
		t.Run(stage.name, func(t *testing.T) {
			f := newClaimAuthorityFixture(t)
			p := f.p
			p.scopedConsumerActor("claimstageseed", f.a, f.b, "claim.create")
			claimB := f.create("claimstageseed", f.b, "CLAIM_STAGE_B_PRIVATE")
			actor := "claimstage" + stage.name
			_, role := p.scopedConsumerActor(actor, f.a, f.b, stage.ownPermission)
			p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, f.b)
			clinicalReviewGrant(p, actor, "CLAIM_STAGE_OTHER_"+strings.ToUpper(stage.name), stage.unrelatedPermission, f.b)
			p.h.AdminExec(`UPDATE claim.claim SET status=$3 WHERE tenant_id=$1 AND id=$2`, p.tenant,
				uuid.MustParse(claimB), stage.status)
			var version int
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM claim.claim WHERE tenant_id=$1 AND id=$2`,
				p.tenant, uuid.MustParse(claimB)).Scan(&version); err != nil {
				t.Fatal(err)
			}
			baseline := f.effects()
			for _, command := range []struct {
				suffix string
				body   any
			}{
				{"/line-decisions", map[string]any{"decisions": []any{map[string]any{
					"lineNo": 1, "decision": "APPROVED", "approvedQuantity": "1",
					"approvedAmount": "1", "payerAmount": "1", "memberAmount": "0",
					"reasonCode": "REVIEWED",
				}}}},
				{"/approve", map[string]any{"reasonCode": "REVIEWED"}},
				{"/reject", map[string]any{"reasonCode": "REVIEWED"}},
				{"/return", map[string]any{"reasonCode": "REVIEWED"}},
			} {
				path := "/api/v1/claims/" + claimB + command.suffix
				response := f.raw(actor, http.MethodPost, path, command.body,
					map[string]string{"If-Match": fmt.Sprintf(`"%d"`, version),
						"Idempotency-Key": "claim-stage-denied-" + uuid.NewString()})
				if response.Code != http.StatusNotFound || bytes.Contains(response.Body.Bytes(), []byte(`"providerOrganizationId"`)) {
					t.Errorf("%s %s stage borrowed unrelated scope: status=%d body=%s",
						stage.name, command.suffix, response.Code, response.Body.String())
				}
			}
			if got := f.effects(); got != baseline {
				t.Fatalf("denied %s review changed effects: before=%+v after=%+v", stage.name, baseline, got)
			}
			var afterVersion int
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM claim.claim WHERE tenant_id=$1 AND id=$2`,
				p.tenant, uuid.MustParse(claimB)).Scan(&afterVersion); err != nil || afterVersion != version {
				t.Fatalf("denied review changed claim version: before=%d after=%d err=%v", version, afterVersion, err)
			}
		})
	}
}

func TestClaimAuthoritySourceReadsCreateAndReceiptUseCreateGrant(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	caseA := f.readyOutpatientSource(f.a)
	caseB := f.readyOutpatientSource(f.b)
	grantA, role := p.scopedConsumerActor("claimsources", f.a, f.b, "claim.create")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, f.b)
	clinicalReviewGrant(p, "claimsources", "CLAIM_SOURCE_READ_B", "claim.read", f.b)
	clinicalReviewGrant(p, "claimsources", "CLAIM_SOURCE_CASE_B", "health.case.read", f.b)
	status, page, _ := p.request("claimsources", http.MethodGet, "/api/v1/claims/case-sources?limit=1", nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK {
		t.Fatalf("source list: status=%d body=%v", status, page)
	}
	encoded, _ := json.Marshal(page)
	if !bytes.Contains(encoded, []byte(caseA)) || bytes.Contains(encoded, []byte(caseB)) {
		t.Fatalf("source list borrowed read/case B or paged before scope: %s", encoded)
	}
	status, detailB, _ := p.request("claimsources", http.MethodGet,
		"/api/v1/claims/case-sources/"+caseB, nil, map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound {
		t.Fatalf("source detail B borrowed unrelated permission: status=%d body=%v", status, detailB)
	}
	charges := map[string]any{"lines": []any{map[string]any{
		"serviceDefinitionId": f.serviceID.String(), "quantity": "1", "lineAmount": "1",
	}}}
	denied := f.raw("claimsources", http.MethodPost, "/api/v1/claims/case-sources/"+caseB,
		charges, map[string]string{"If-Match": `"1"`, "Idempotency-Key": "claim-source-denied-" + uuid.NewString()})
	if denied.Code != http.StatusNotFound || bytes.Contains(denied.Body.Bytes(), []byte(`"providerOrganizationId"`)) {
		t.Fatalf("source create B borrowed unrelated permission: status=%d body=%s", denied.Code, denied.Body.String())
	}
	detailA := f.raw("claimsources", http.MethodGet, "/api/v1/claims/case-sources/"+caseA, nil, nil)
	if detailA.Code != http.StatusOK || detailA.Header().Get("ETag") == "" {
		t.Fatalf("source A positive detail: status=%d body=%s", detailA.Code, detailA.Body.String())
	}
	path := "/api/v1/claims/case-sources/" + caseA
	headers := map[string]string{"If-Match": detailA.Header().Get("ETag"),
		"Idempotency-Key": "claim-source-receipt-" + uuid.NewString()}
	first := f.raw("claimsources", http.MethodPost, path, charges, headers)
	if first.Code != http.StatusCreated {
		t.Fatalf("source A positive create: status=%d body=%s", first.Code, first.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(first.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	claimID, ok := created["id"].(string)
	if !ok || claimID == "" || created["providerOrganizationId"] != f.a.String() || created["projection"] != "FINANCIAL" {
		t.Fatalf("source A financial receipt identity: %v", created)
	}
	// Case/source association is editable on this draft. Replay must bind the
	// original route case from private receipt metadata, not the current claim.
	changed := f.raw("claimsources", http.MethodPatch, "/api/v1/claims/"+claimID,
		map[string]any{"serviceDateFrom": "2026-03-15", "serviceDateTo": "2026-03-15"},
		map[string]string{"If-Match": first.Header().Get("ETag"),
			"Idempotency-Key": "claim-source-reassociate-" + uuid.NewString()})
	if changed.Code != http.StatusOK {
		t.Fatalf("source-created draft mutable association: status=%d body=%s", changed.Code, changed.Body.String())
	}
	var currentCase *uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT case_id FROM claim.claim WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(claimID)).Scan(&currentCase); err != nil || currentCase != nil {
		t.Fatalf("draft retained current case association after patch: case=%v err=%v", currentCase, err)
	}
	// Keep the same operation permission on B, so the denied replay exercises
	// the original A resource check rather than permission presence alone.
	p.restoreScopedGrant(p.actors["claimsources"].member, role, f.b)
	baseline := f.effects()
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	replayed := f.raw("claimsources", http.MethodPost, path, charges, headers)
	if replayed.Code != http.StatusForbidden || bytes.Equal(replayed.Body.Bytes(), first.Body.Bytes()) ||
		replayed.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatalf("source create replay borrowed B operation grant: status=%d body=%s", replayed.Code, replayed.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("denied source replay effects before=%+v after=%+v", baseline, got)
	}
	p.restoreScopedGrant(p.actors["claimsources"].member, role, f.a)
	restored := f.raw("claimsources", http.MethodPost, path, charges, headers)
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("ETag") != first.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored source receipt changed: status=%d body=%s", restored.Code, restored.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("restored source replay effects before=%+v after=%+v", baseline, got)
	}
	var original []byte
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='claim.create' AND idempotency_key=$3`,
		p.tenant, p.actors["claimsources"].id, headers["Idempotency-Key"]).Scan(&original); err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"missing original source metadata", func(e map[string]any) { delete(e, "claim") }},
		{"wrong original source case", func(e map[string]any) {
			e["claim"].(map[string]any)["sourceCaseId"] = caseB
		}},
		{"wrong stored claim", func(e map[string]any) {
			e["claim"].(map[string]any)["claimId"] = uuid.NewString()
		}},
	} {
		var envelope map[string]any
		if err := json.Unmarshal(original, &envelope); err != nil {
			t.Fatal(err)
		}
		change.edit(envelope)
		encoded, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
			WHERE tenant_id=$2 AND actor_id=$3 AND command_code='claim.create' AND idempotency_key=$4`,
			string(encoded), p.tenant, p.actors["claimsources"].id, headers["Idempotency-Key"])
		denied := f.raw("claimsources", http.MethodPost, path, charges, headers)
		if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
			denied.Header().Get("Idempotent-Replayed") == "true" {
			t.Fatalf("%s source receipt leaked: status=%d body=%s", change.name, denied.Code, denied.Body.String())
		}
		if got := f.effects(); got != baseline {
			t.Fatalf("%s source receipt effects before=%+v after=%+v", change.name, baseline, got)
		}
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code='claim.create' AND idempotency_key=$4`,
		string(original), p.tenant, p.actors["claimsources"].id, headers["Idempotency-Key"])
}

func TestClaimAuthoritySubmitCancelAdjustmentUseTheirOwnGrant(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("claimotherseed", f.a, f.b, "claim.create")
	claimB := f.create("claimotherseed", f.b, "CLAIM_OTHER_B_PRIVATE")
	_, role := p.scopedConsumerActor("claimotheractor", f.a, f.b,
		"claim.submit", "claim.cancel", "claim.financial.review")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, f.b)
	clinicalReviewGrant(p, "claimotheractor", "CLAIM_OTHER_READ_B", "claim.read", f.b)
	baseline := f.effects()
	for _, command := range []struct {
		suffix string
		body   any
	}{
		{"/submit", nil},
		{"/cancel", map[string]any{"reasonCode": "PROVIDER_WITHDRAWAL"}},
		{"/adjustments", map[string]any{"adjustmentType": "CUT", "amount": "1",
			"payerAmount": "1", "memberAmount": "0", "reasonCode": "CONTRACT_TERMS"}},
	} {
		headers := map[string]string{"Idempotency-Key": "claim-other-denied-" + uuid.NewString()}
		if command.suffix != "/adjustments" {
			headers["If-Match"] = `"1"`
		}
		response := f.raw("claimotheractor", http.MethodPost,
			"/api/v1/claims/"+claimB+command.suffix, command.body, headers)
		if response.Code != http.StatusNotFound || bytes.Contains(response.Body.Bytes(), []byte(`"providerOrganizationId"`)) {
			t.Errorf("%s borrowed claim.read B: status=%d body=%s", command.suffix,
				response.Code, response.Body.String())
		}
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("denied submit/cancel/adjustment changed effects: before=%+v after=%+v", baseline, got)
	}
	var version int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM claim.claim WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(claimB)).Scan(&version); err != nil || version != 1 {
		t.Fatalf("denied submit/cancel/adjustment changed claim row: version=%d err=%v", version, err)
	}
}

func TestClaimAuthorityReceiptBindsPrivateAndClinicalIdentity(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("claimtamper", f.a, f.b, "claim.create")
	clinicalReviewGrant(p, "claimtamper", "CLAIM_TAMPER_CLINICAL_B", "health.clinical.read", f.b)
	key := "claim-private-tamper-" + uuid.NewString()
	headers := map[string]string{"Idempotency-Key": key}
	requestBody := f.body(f.a, "CLAIM_TAMPER_A_PRIVATE")
	replay := func() *httptest.ResponseRecorder {
		t.Helper()
		return f.raw("claimtamper", http.MethodPost, "/api/v1/claims/", requestBody, headers)
	}
	first := replay()
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte(f.a.String())) {
		t.Fatalf("initial financial A receipt: status=%d body=%s", first.Code, first.Body.String())
	}
	var original []byte
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='claim.create' AND idempotency_key=$3`,
		p.tenant, p.actors["claimtamper"].id, key).Scan(&original); err != nil {
		t.Fatal(err)
	}
	baseline := f.effects()
	alter := func(name string, edit func(map[string]any)) {
		t.Helper()
		var envelope map[string]any
		if err := json.Unmarshal(original, &envelope); err != nil {
			t.Fatal(err)
		}
		edit(envelope)
		encoded, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
			WHERE tenant_id=$2 AND actor_id=$3 AND command_code='claim.create' AND idempotency_key=$4`,
			string(encoded), p.tenant, p.actors["claimtamper"].id, key)
		denied := replay()
		if denied.Code != http.StatusForbidden || denied.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
			t.Fatalf("%s forged receipt returned stored bytes: status=%d body=%s", name,
				denied.Code, denied.Body.String())
		}
		if got := f.effects(); got != baseline {
			t.Fatalf("%s forged receipt effects before=%+v after=%+v", name, baseline, got)
		}
	}
	alter("private provider", func(e map[string]any) {
		e["claim"].(map[string]any)["providerOrganizationId"] = f.b.String()
	})
	alter("private person", func(e map[string]any) {
		e["claim"].(map[string]any)["personId"] = uuid.NewString()
	})
	alter("private command", func(e map[string]any) {
		e["claim"].(map[string]any)["command"] = "claim.submit"
	})
	alter("private version", func(e map[string]any) {
		e["claim"].(map[string]any)["version"] = 2
	})
	alter("private source", func(e map[string]any) {
		e["claim"].(map[string]any)["sourceCaseId"] = uuid.NewString()
	})
	alter("clinical provider with valid B grant", func(e map[string]any) {
		e["clinical"].(map[string]any)["providerOrganizationId"] = f.b.String()
	})
	alter("clinical person", func(e map[string]any) {
		e["clinical"].(map[string]any)["personId"] = uuid.NewString()
	})
	alter("stored body provider", func(e map[string]any) {
		raw, err := base64.StdEncoding.DecodeString(e["body"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		body["providerOrganizationId"] = f.b.String()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		e["body"] = base64.StdEncoding.EncodeToString(encoded)
	})
	// A fixed-permission FINANCIAL receipt from before private claim metadata
	// existed remains replayable when its original clinical metadata is intact.
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code='claim.create' AND idempotency_key=$4`,
		string(original), p.tenant, p.actors["claimtamper"].id, key)
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=(response_body-'claim')
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='claim.create' AND idempotency_key=$3`,
		p.tenant, p.actors["claimtamper"].id, key)
	legacy := replay()
	if legacy.Code != first.Code || !bytes.Equal(legacy.Body.Bytes(), first.Body.Bytes()) ||
		legacy.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("valid legacy financial claim receipt changed: status=%d body=%s", legacy.Code, legacy.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("legacy financial replay effects before=%+v after=%+v", baseline, got)
	}
}

func TestClaimAuthorityReceiptRechecksAfterPostgresLockWait(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	grantA, role := p.scopedConsumerActor("claimwait", f.a, f.b, "claim.create")
	key := "claim-wait-receipt-" + uuid.NewString()
	body := f.body(f.a, "CLAIM_WAIT_A_PRIVATE")
	replay := func() *httptest.ResponseRecorder {
		return f.raw("claimwait", http.MethodPost, "/api/v1/claims/", body,
			map[string]string{"Idempotency-Key": key})
	}
	first := replay()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial claim wait receipt: status=%d body=%s", first.Code, first.Body.String())
	}
	baseline := f.effects()
	lock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='claim.create' AND idempotency_key=$3`,
		p.tenant, p.actors["claimwait"].id, key); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan *httptest.ResponseRecorder, 1)
	go func() { blocked <- replay() }()
	waiting := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock'
			  AND query ILIKE '%system.idempotency_record%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waiting = true
			break
		}
		select {
		case early := <-blocked:
			t.Fatalf("claim replay completed before PostgreSQL idempotency lock release: status=%d body=%s",
				early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("claim replay never reached observable PostgreSQL idempotency lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case after := <-blocked:
		if after.Code != http.StatusForbidden || after.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(after.Body.Bytes(), first.Body.Bytes()) {
			t.Fatalf("claim create A escaped lock-wait revoke with create B still present: status=%d body=%s",
				after.Code, after.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("claim replay did not finish after PostgreSQL idempotency lock release")
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("denied claim lock-wait replay effects before=%+v after=%+v", baseline, got)
	}
	p.restoreScopedGrant(p.actors["claimwait"].member, role, f.a)
	restored := replay()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("ETag") != first.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored claim wait receipt changed: status=%d body=%s", restored.Code, restored.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("restored claim wait replay effects before=%+v after=%+v", baseline, got)
	}
}

func TestClaimAuthoritySubmitReceiptUsesOriginalSubmitScope(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.h.AdminExec(`INSERT INTO provider.provider_profile
		(tenant_id,tenant_organization_id,provider_type,status)
		VALUES($1,$2,'HOSPITAL','ACTIVE')`, p.tenant, f.a)
	p.scopedConsumerActor("claimsubmitseed", f.a, f.b, "claim.create")
	id := f.create("claimsubmitseed", f.a, "CLAIM_SUBMIT_A_PRIVATE")
	grantA, role := p.scopedConsumerActor("claimsubmitreceipt", f.a, f.b, "claim.submit")
	key := "claim-submit-receipt-" + uuid.NewString()
	path := "/api/v1/claims/" + id + "/submit"
	headers := map[string]string{"If-Match": `"1"`, "Idempotency-Key": key}
	replay := func() *httptest.ResponseRecorder {
		return f.raw("claimsubmitreceipt", http.MethodPost, path, nil, headers)
	}
	first := replay()
	if first.Code != http.StatusOK {
		t.Fatalf("initial submit: status=%d body=%s", first.Code, first.Body.String())
	}
	baseline := f.effects()
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	denied := replay()
	if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
		denied.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatalf("submit replay borrowed retained B scope: status=%d body=%s", denied.Code, denied.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("denied submit replay effects before=%+v after=%+v", baseline, got)
	}
	p.restoreScopedGrant(p.actors["claimsubmitreceipt"].member, role, f.a)
	restored := replay()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("ETag") != first.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored submit receipt changed: status=%d body=%s", restored.Code, restored.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("restored submit replay effects before=%+v after=%+v", baseline, got)
	}
}

func TestClaimAuthorityFinancialReviewReceiptsKeepOriginalStageAndProvider(t *testing.T) {
	for _, command := range []struct {
		name, suffix, code string
		body               any
		prepare            bool
	}{
		{"decide", "/line-decisions", "claim.lines.decide", claimAuthorityDecisionBody(), false},
		{"approve", "/approve", "claim.approve", map[string]any{"reasonCode": "REVIEWED"}, true},
		{"reject", "/reject", "claim.reject", map[string]any{"reasonCode": "REVIEWED"}, false},
		{"return", "/return", "claim.return", map[string]any{"reasonCode": "REVIEWED"}, false},
	} {
		t.Run(command.name, func(t *testing.T) {
			f := newClaimAuthorityFixture(t)
			p := f.p
			id := f.submittedClaim(f.a, "CLAIM_REVIEW_"+command.name)
			grantA, role := p.scopedConsumerActor("claimreviewreceipt", f.a, f.b, "claim.financial.review")
			if command.prepare {
				preparation := f.raw("claimreviewreceipt", http.MethodPost,
					"/api/v1/claims/"+id+"/line-decisions", claimAuthorityDecisionBody(),
					map[string]string{"If-Match": fmt.Sprintf(`"%d"`, f.claimVersion(id)),
						"Idempotency-Key": "claim-review-prepare-" + uuid.NewString()})
				if preparation.Code != http.StatusOK {
					t.Fatalf("prepare approval with financial line decision: status=%d body=%s",
						preparation.Code, preparation.Body.String())
				}
			}
			path := "/api/v1/claims/" + id + command.suffix
			headers := map[string]string{"If-Match": fmt.Sprintf(`"%d"`, f.claimVersion(id)),
				"Idempotency-Key": "claim-review-" + command.name + "-" + uuid.NewString()}
			replay := func() *httptest.ResponseRecorder {
				return f.raw("claimreviewreceipt", http.MethodPost, path, command.body, headers)
			}
			first := replay()
			if first.Code != http.StatusOK || !bytes.Contains(first.Body.Bytes(), []byte(id)) {
				t.Fatalf("initial financial %s: status=%d body=%s", command.name, first.Code, first.Body.String())
			}
			baseline := f.effects()
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
			denied := replay()
			if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
				denied.Header().Get("Idempotent-Replayed") == "true" {
				t.Fatalf("%s replay borrowed financial B grant: status=%d body=%s", command.name,
					denied.Code, denied.Body.String())
			}
			if got := f.effects(); got != baseline {
				t.Fatalf("%s denied review replay effects before=%+v after=%+v", command.name, baseline, got)
			}
			p.restoreScopedGrant(p.actors["claimreviewreceipt"].member, role, f.a)
			restored := replay()
			if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
				restored.Header().Get("ETag") != first.Header().Get("ETag") ||
				restored.Header().Get("Idempotent-Replayed") != "true" {
				t.Fatalf("%s restored review receipt changed: status=%d body=%s",
					command.name, restored.Code, restored.Body.String())
			}
			if got := f.effects(); got != baseline {
				t.Fatalf("%s restored review replay effects before=%+v after=%+v", command.name, baseline, got)
			}
			var original []byte
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
				WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
				p.tenant, p.actors["claimreviewreceipt"].id, command.code, headers["Idempotency-Key"]).Scan(&original); err != nil {
				t.Fatal(err)
			}
			alter := func(name string, edit func(map[string]any)) {
				t.Helper()
				var envelope map[string]any
				if err := json.Unmarshal(original, &envelope); err != nil {
					t.Fatal(err)
				}
				edit(envelope)
				encoded, err := json.Marshal(envelope)
				if err != nil {
					t.Fatal(err)
				}
				p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
					WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
					string(encoded), p.tenant, p.actors["claimreviewreceipt"].id, command.code, headers["Idempotency-Key"])
				denied := replay()
				if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
					denied.Header().Get("Idempotent-Replayed") == "true" {
					t.Fatalf("%s %s metadata replayed success: status=%d body=%s", command.name,
						name, denied.Code, denied.Body.String())
				}
				if got := f.effects(); got != baseline {
					t.Fatalf("%s %s metadata replay changed effects before=%+v after=%+v",
						command.name, name, baseline, got)
				}
			}
			alter("legacy missing original stage", func(envelope map[string]any) {
				delete(envelope, "claim")
			})
			if command.name == "decide" {
				clinicalReviewGrant(p, "claimreviewreceipt", "CLAIM_REVIEW_MEDICAL_A", "claim.medical.review", f.a)
				for _, change := range []struct {
					name string
					key  string
					to   any
				}{
					{"unknown original status", "originalStatus", "DRAFT"},
					{"wrong selected stage", "reviewStage", "MEDICAL"},
					{"wrong selected permission", "permission", "claim.medical.review"},
					{"foreign claim", "claimId", uuid.NewString()},
					{"foreign provider", "providerOrganizationId", f.b.String()},
					{"foreign person", "personId", uuid.NewString()},
					{"wrong command", "command", "claim.approve"},
					{"unknown version", "version", 2},
				} {
					alter(change.name, func(envelope map[string]any) {
						envelope["claim"].(map[string]any)[change.key] = change.to
					})
				}
			}
			p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
				WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
				string(original), p.tenant, p.actors["claimreviewreceipt"].id, command.code, headers["Idempotency-Key"])
		})
	}
}

func TestClaimAuthorityMedicalDecisionReceiptKeepsStageAfterFinancialAdvance(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	id := f.submittedClaim(f.a, "CLAIM_MEDICAL_TO_FINANCIAL")
	// The real submit froze the financial routing snapshot. Place the claim at
	// the preceding medical stage, then let the real medical decision advance it.
	p.h.AdminExec(`UPDATE claim.claim SET status='PENDING_MEDICAL' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(id))
	grantA, role := p.scopedConsumerActor("claimmedreceipt", f.a, f.b, "claim.medical.review")
	key := "claim-medical-stage-receipt-" + uuid.NewString()
	path := "/api/v1/claims/" + id + "/line-decisions"
	headers := map[string]string{"If-Match": fmt.Sprintf(`"%d"`, f.claimVersion(id)),
		"Idempotency-Key": key}
	replay := func() *httptest.ResponseRecorder {
		return f.raw("claimmedreceipt", http.MethodPost, path, claimAuthorityDecisionBody(), headers)
	}
	first := replay()
	if first.Code != http.StatusOK || !bytes.Contains(first.Body.Bytes(), []byte(`"status":"PENDING_FINANCIAL"`)) {
		t.Fatalf("medical decision did not advance to financial: status=%d body=%s", first.Code, first.Body.String())
	}
	// The current claim is financial now. A new financial A grant must never
	// substitute for the original medical A authority in the stored receipt.
	clinicalReviewGrant(p, "claimmedreceipt", "CLAIM_MEDICAL_FINANCIAL_A", "claim.financial.review", f.a)
	baseline := f.effects()
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	denied := replay()
	if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
		denied.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatalf("financial A plus medical B replayed original medical A receipt: status=%d body=%s",
			denied.Code, denied.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("denied medical receipt effects before=%+v after=%+v", baseline, got)
	}
	p.restoreScopedGrant(p.actors["claimmedreceipt"].member, role, f.a)
	restored := replay()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("ETag") != first.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored medical receipt changed: status=%d body=%s", restored.Code, restored.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("restored medical receipt effects before=%+v after=%+v", baseline, got)
	}
}

func TestClaimAuthorityAdjustmentAndReversalReceiptsKeepFinancialScope(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	id := f.submittedClaim(f.a, "CLAIM_ADJUSTMENT_A")
	grantA, _ := p.scopedConsumerActor("claimadjustreceipt", f.a, f.b, "claim.financial.review")
	for _, prep := range []struct {
		suffix string
		body   any
	}{
		{"/line-decisions", claimAuthorityDecisionBody()},
		{"/approve", map[string]any{"reasonCode": "REVIEWED"}},
	} {
		response := f.raw("claimadjustreceipt", http.MethodPost,
			"/api/v1/claims/"+id+prep.suffix, prep.body,
			map[string]string{"If-Match": fmt.Sprintf(`"%d"`, f.claimVersion(id)),
				"Idempotency-Key": "claim-adjust-prepare-" + uuid.NewString()})
		if response.Code != http.StatusOK {
			t.Fatalf("prepare decided claim %s: status=%d body=%s", prep.suffix,
				response.Code, response.Body.String())
		}
	}
	path := "/api/v1/claims/" + id + "/adjustments"
	var cutID string
	for _, adjustment := range []struct {
		name string
		body func() any
	}{
		{"cut", func() any {
			return map[string]any{"adjustmentType": "CUT", "amount": "0.2",
				"payerAmount": "0.2", "memberAmount": "0", "reasonCode": "CONTRACT_TERMS"}
		}},
		{"reversal", func() any {
			return map[string]any{"reversesAdjustmentId": cutID,
				"reasonCode": "REVIEW_REVERSED"}
		}},
	} {
		body := adjustment.body()
		headers := map[string]string{"Idempotency-Key": "claim-adjust-" + adjustment.name + "-" + uuid.NewString()}
		replay := func() *httptest.ResponseRecorder {
			return f.raw("claimadjustreceipt", http.MethodPost, path, body, headers)
		}
		first := replay()
		if first.Code != http.StatusCreated {
			t.Fatalf("initial %s adjustment: status=%d body=%s", adjustment.name, first.Code, first.Body.String())
		}
		// The adjustment and readiness are distinct response shapes.
		var parsed map[string]any
		if err := json.Unmarshal(first.Body.Bytes(), &parsed); err != nil {
			t.Fatal(err)
		}
		adjustmentBody, ok := parsed["adjustment"].(map[string]any)
		if !ok || adjustmentBody["claimId"] != id {
			t.Fatalf("%s adjustment identity: %v", adjustment.name, parsed)
		}
		readiness, ok := parsed["readiness"].(map[string]any)
		if !ok || readiness["claimId"] != id {
			t.Fatalf("%s readiness identity: %v", adjustment.name, parsed)
		}
		if adjustment.name == "cut" {
			cutID, _ = adjustmentBody["id"].(string)
			if cutID == "" {
				t.Fatal("cut response lacked adjustment ID")
			}
		}
		baseline := f.effects()
		p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
		denied := replay()
		if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
			denied.Header().Get("Idempotent-Replayed") == "true" {
			t.Fatalf("%s replay borrowed financial B scope: status=%d body=%s", adjustment.name,
				denied.Code, denied.Body.String())
		}
		if got := f.effects(); got != baseline {
			t.Fatalf("%s denied replay effects before=%+v after=%+v", adjustment.name, baseline, got)
		}
		p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grantA)
		restored := replay()
		if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
			restored.Header().Get("Idempotent-Replayed") != "true" {
			t.Fatalf("%s restored replay changed: status=%d body=%s", adjustment.name,
				restored.Code, restored.Body.String())
		}
		if got := f.effects(); got != baseline {
			t.Fatalf("%s restored replay effects before=%+v after=%+v", adjustment.name, baseline, got)
		}
		var original []byte
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
			WHERE tenant_id=$1 AND actor_id=$2 AND command_code='claim.adjust' AND idempotency_key=$3`,
			p.tenant, p.actors["claimadjustreceipt"].id, headers["Idempotency-Key"]).Scan(&original); err != nil {
			t.Fatal(err)
		}
		alter := func(name string, edit func(map[string]any)) {
			t.Helper()
			var envelope map[string]any
			if err := json.Unmarshal(original, &envelope); err != nil {
				t.Fatal(err)
			}
			edit(envelope)
			encoded, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
				WHERE tenant_id=$2 AND actor_id=$3 AND command_code='claim.adjust' AND idempotency_key=$4`,
				string(encoded), p.tenant, p.actors["claimadjustreceipt"].id, headers["Idempotency-Key"])
			denied := replay()
			if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
				denied.Header().Get("Idempotent-Replayed") == "true" {
				t.Fatalf("%s %s adjustment receipt leaked: status=%d body=%s", adjustment.name,
					name, denied.Code, denied.Body.String())
			}
			if got := f.effects(); got != baseline {
				t.Fatalf("%s %s adjustment effects before=%+v after=%+v", adjustment.name, name, baseline, got)
			}
		}
		alter("wrong private adjustment", func(envelope map[string]any) {
			envelope["claim"].(map[string]any)["adjustmentId"] = uuid.NewString()
		})
		for _, field := range []string{"id", "claimId"} {
			alter("wrong body adjustment "+field, func(envelope map[string]any) {
				raw, err := base64.StdEncoding.DecodeString(envelope["body"].(string))
				if err != nil {
					t.Fatal(err)
				}
				var body map[string]any
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				body["adjustment"].(map[string]any)[field] = uuid.NewString()
				encoded, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				envelope["body"] = base64.StdEncoding.EncodeToString(encoded)
			})
		}
		alter("wrong readiness claim", func(envelope map[string]any) {
			raw, err := base64.StdEncoding.DecodeString(envelope["body"].(string))
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			body["readiness"].(map[string]any)["claimId"] = uuid.NewString()
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			envelope["body"] = base64.StdEncoding.EncodeToString(encoded)
		})
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
			WHERE tenant_id=$2 AND actor_id=$3 AND command_code='claim.adjust' AND idempotency_key=$4`,
			string(original), p.tenant, p.actors["claimadjustreceipt"].id, headers["Idempotency-Key"])
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body-'claim'
			WHERE tenant_id=$1 AND actor_id=$2 AND command_code='claim.adjust' AND idempotency_key=$3`,
			p.tenant, p.actors["claimadjustreceipt"].id, headers["Idempotency-Key"])
		legacy := replay()
		if legacy.Code != first.Code || !bytes.Equal(legacy.Body.Bytes(), first.Body.Bytes()) ||
			legacy.Header().Get("Idempotent-Replayed") != "true" {
			t.Fatalf("%s valid legacy adjustment changed: status=%d body=%s", adjustment.name,
				legacy.Code, legacy.Body.String())
		}
		if got := f.effects(); got != baseline {
			t.Fatalf("%s legacy adjustment effects before=%+v after=%+v", adjustment.name, baseline, got)
		}
	}
}

func TestClaimAuthorityAutoStageChoosesProviderEligibleReviewer(t *testing.T) {
	for _, tc := range []struct {
		name, suffix, medicalProvider, financialProvider, wantStage string
		wantStatus                                                  int
	}{
		{"medical only approve", "/approve", "A", "B", "MEDICAL", http.StatusOK},
		{"financial only reject", "/reject", "B", "A", "FINANCIAL", http.StatusOK},
		{"both eligible return", "/return", "A", "A", "MEDICAL", http.StatusOK},
		{"no eligible stage", "/reject", "B", "B", "", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newClaimAuthorityFixture(t)
			p := f.p
			id := f.submittedClaim(f.a, "CLAIM_AUTO_"+tc.name)
			p.scopedConsumerActor("claimautoprep", f.a, f.b, "claim.financial.review")
			decision := f.raw("claimautoprep", http.MethodPost,
				"/api/v1/claims/"+id+"/line-decisions", claimAuthorityDecisionBody(),
				map[string]string{"If-Match": fmt.Sprintf(`"%d"`, f.claimVersion(id)),
					"Idempotency-Key": "claim-auto-prep-" + uuid.NewString()})
			if decision.Code != http.StatusOK {
				t.Fatalf("AUTO decision preparation: status=%d body=%s", decision.Code, decision.Body.String())
			}
			p.h.AdminExec(`UPDATE claim.claim SET status='AUTO_ADJUDICATED' WHERE tenant_id=$1 AND id=$2`,
				p.tenant, uuid.MustParse(id))
			_, role := p.scopedConsumerActor("claimautoactor", f.a, f.b,
				"claim.medical.review", "claim.financial.review")
			p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2`, p.tenant, role)
			provider := func(label string) uuid.UUID {
				if label == "A" {
					return f.a
				}
				return f.b
			}
			clinicalReviewGrant(p, "claimautoactor", "CLAIM_AUTO_MEDICAL", "claim.medical.review",
				provider(tc.medicalProvider))
			clinicalReviewGrant(p, "claimautoactor", "CLAIM_AUTO_FINANCIAL", "claim.financial.review",
				provider(tc.financialProvider))
			body := map[string]any{"reasonCode": "REVIEWED", "reviewComment": "CLAIM_AUTO_STAGE_SENTINEL"}
			if tc.suffix == "/return" {
				body = map[string]any{"reasonCode": "REVIEWED", "reasonText": "CLAIM_AUTO_STAGE_SENTINEL"}
			}
			key := "claim-auto-command-" + uuid.NewString()
			response := f.raw("claimautoactor", http.MethodPost,
				"/api/v1/claims/"+id+tc.suffix, body,
				map[string]string{"If-Match": fmt.Sprintf(`"%d"`, f.claimVersion(id)),
					"Idempotency-Key": key})
			if response.Code != tc.wantStatus {
				t.Fatalf("AUTO %s with medical=%s financial=%s: status=%d body=%s",
					tc.suffix, tc.medicalProvider, tc.financialProvider, response.Code, response.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				return
			}
			commandCode := "claim." + strings.TrimPrefix(tc.suffix, "/")
			var stored []byte
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
				WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
				p.tenant, p.actors["claimautoactor"].id, commandCode, key).Scan(&stored); err != nil {
				t.Fatal(err)
			}
			var envelope map[string]any
			if err := json.Unmarshal(stored, &envelope); err != nil {
				t.Fatal(err)
			}
			claimMeta, ok := envelope["claim"].(map[string]any)
			if !ok || claimMeta["reviewStage"] != tc.wantStage ||
				claimMeta["originalStatus"] != "AUTO_ADJUDICATED" {
				t.Fatalf("AUTO selected stage was not persisted: metadata=%v", claimMeta)
			}
			if tc.suffix == "/return" {
				return
			}
			var medical, financial *string
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT review_comment_medical,review_comment_financial
				FROM claim.claim WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id)).Scan(&medical, &financial); err != nil {
				t.Fatal(err)
			}
			sentinel := "CLAIM_AUTO_STAGE_SENTINEL"
			if tc.wantStage == "MEDICAL" && (medical == nil || *medical != sentinel || financial != nil) {
				t.Fatalf("AUTO selection did not write medical stage: medical=%v financial=%v", medical, financial)
			}
			if tc.wantStage == "FINANCIAL" && (financial == nil || *financial != sentinel || medical != nil) {
				t.Fatalf("AUTO selection did not write financial stage: medical=%v financial=%v", medical, financial)
			}
		})
	}
}

func TestClaimAuthorityTenantAppAndMalformedScopeProvenance(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("claimappseed", f.a, f.b, "claim.create")
	claimA := f.create("claimappseed", f.a, "CLAIM_APP_A")
	claimB := f.create("claimappseed", f.b, "CLAIM_APP_B")
	_, multiRole := p.scopedConsumerActor("claimmultiread", f.a, f.b, "claim.read")
	for _, id := range []string{claimA, claimB} {
		status, body, _ := p.request("claimmultiread", http.MethodGet, "/api/v1/claims/"+id, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusOK || body["id"] != id {
			t.Fatalf("two same-permission organizations lost %s: status=%d body=%v", id, status, body)
		}
	}
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`,
		p.tenant, multiRole, f.a)
	status, body, _ := p.request("claimmultiread", http.MethodGet, "/api/v1/claims/"+claimA, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound {
		t.Fatalf("A remained visible after same-permission A removed: status=%d body=%v", status, body)
	}
	status, body, _ = p.request("claimmultiread", http.MethodGet, "/api/v1/claims/"+claimB, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK || body["id"] != claimB {
		t.Fatalf("valid B grant lost to missing A: status=%d body=%v", status, body)
	}
	p.scopedConsumerActor("claimtenantread", f.a, f.b, "claim.create")
	actor := p.actors["claimtenantread"]
	tenantGrant := p.grant(p.tenant, actor.member, "CLAIM_TENANT_READ", []string{"claim.read"})
	personGrant := p.grant(p.tenant, actor.member, "CLAIM_PERSON_READ", []string{"claim.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE id=$2`,
		f.seed.person, personGrant)
	zeroGrant := p.grant(p.tenant, actor.member, "CLAIM_ZERO_READ", []string{"claim.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		uuid.Nil, zeroGrant)
	for _, id := range []string{claimA, claimB} {
		status, body, _ := p.request("claimtenantread", http.MethodGet, "/api/v1/claims/"+id, nil,
			map[string]string{"X-Kapsora-App": ""})
		if status != http.StatusOK || body["id"] != id {
			t.Fatalf("AppAny TENANT read lost %s to malformed/unrelated scopes: status=%d body=%v", id, status, body)
		}
	}
	status, body, _ = p.request("claimtenantread", http.MethodGet, "/api/v1/claims/"+claimA, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound {
		t.Fatalf("provider app borrowed backoffice TENANT read: status=%d body=%v", status, body)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, tenantGrant)
	for _, id := range []string{claimA, claimB} {
		status, body, _ := p.request("claimtenantread", http.MethodGet, "/api/v1/claims/"+id, nil,
			map[string]string{"X-Kapsora-App": ""})
		if status != http.StatusNotFound {
			t.Fatalf("PERSON/zero-org grants saw %s after TENANT expiry: status=%d body=%v", id, status, body)
		}
	}
}

func TestClaimAuthoritySensitiveClinicalReceiptRetainsIndependentGates(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	baseA, role := p.scopedConsumerActor("claimsensitive", f.a, f.b, "claim.create")
	clinicalReviewGrant(p, "claimsensitive", "CLAIM_SENSITIVE_CLINICAL_A", "health.clinical.read", f.a)
	sensitiveA := clinicalReviewGrant(p, "claimsensitive", "CLAIM_SENSITIVE_A", "health.sensitive.read", f.a)
	caseID := uuid.MustParse(f.seed.newCaseFor(f.a))
	p.h.AdminExec(`UPDATE health.health_case SET case_type='OUTPATIENT',sensitivity='SENSITIVE'
		WHERE tenant_id=$1 AND id=$2`, p.tenant, caseID)
	body := f.body(f.a, "CLAIM_SENSITIVE_A_PRIVATE")
	body["caseId"] = caseID.String()
	key := "claim-sensitive-receipt-" + uuid.NewString()
	replay := func(purpose string) *httptest.ResponseRecorder {
		headers := map[string]string{"Idempotency-Key": key}
		if purpose != "" {
			headers["X-Access-Purpose"] = purpose
		}
		return f.raw("claimsensitive", http.MethodPost, "/api/v1/claims/", body, headers)
	}
	first := replay("TREATMENT")
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte(`"projection":"CLINICAL"`)) ||
		!bytes.Contains(first.Body.Bytes(), []byte("CLAIM_SENSITIVE_A_PRIVATE")) {
		t.Fatalf("initial sensitive clinical claim: status=%d body=%s", first.Code, first.Body.String())
	}
	baseline := f.effects()
	missing := replay("")
	if missing.Code != http.StatusPreconditionRequired || bytes.Equal(missing.Body.Bytes(), first.Body.Bytes()) {
		t.Fatalf("sensitive receipt replay without current purpose: status=%d body=%s", missing.Code, missing.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("missing-purpose sensitive replay effects before=%+v after=%+v", baseline, got)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, sensitiveA)
	denied := replay("TREATMENT")
	if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
		t.Fatalf("revoked sensitive A replayed clinical claim: status=%d body=%s", denied.Code, denied.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("revoked sensitive replay effects before=%+v after=%+v", baseline, got)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, sensitiveA)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, baseA)
	denied = replay("TREATMENT")
	if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
		t.Fatalf("revoked base create A replayed sensitive clinical claim: status=%d body=%s", denied.Code, denied.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("revoked base replay effects before=%+v after=%+v", baseline, got)
	}
	p.restoreScopedGrant(p.actors["claimsensitive"].member, role, f.a)
	restored := replay("TREATMENT")
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("ETag") != first.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored sensitive claim receipt changed: status=%d body=%s", restored.Code, restored.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("restored sensitive replay effects before=%+v after=%+v", baseline, got)
	}
}

func TestClaimAuthorityReceiptRequiresCurrentSession(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("claimsession", f.a, f.b, "claim.create")
	key := "claim-session-receipt-" + uuid.NewString()
	input := f.body(f.a, "CLAIM_SESSION_PRIVATE")
	replay := func() *httptest.ResponseRecorder {
		return f.raw("claimsession", http.MethodPost, "/api/v1/claims/", input,
			map[string]string{"Idempotency-Key": key})
	}
	first := replay()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial session claim: status=%d body=%s", first.Code, first.Body.String())
	}
	baseline := f.effects()
	p.h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp()
		WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NULL`,
		p.actors["claimsession"].id, p.tenant)
	denied := replay()
	if denied.Code != http.StatusUnauthorized || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
		denied.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatalf("revoked session replayed claim: status=%d body=%s", denied.Code, denied.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("revoked session changed effects before=%+v after=%+v", baseline, got)
	}
	p.h.AdminExec(`UPDATE iam.session SET revoked_at=NULL
		WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NOT NULL`,
		p.actors["claimsession"].id, p.tenant)
	restored := replay()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("ETag") != first.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored valid session did not replay exact claim: status=%d body=%s", restored.Code, restored.Body.String())
	}
	if got := f.effects(); got != baseline {
		t.Fatalf("restored session replay changed effects before=%+v after=%+v", baseline, got)
	}
}
