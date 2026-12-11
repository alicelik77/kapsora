package api

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// This exercises the production session, grant resolver and router. The scoped
// audit grant is deliberately persisted test setup, not a standard role path.
func TestHealthAccessLogAuthorityReviewScopedGrant(t *testing.T) {
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec(p.cfg.Session.SigningKey)
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(),
		Reports: healthpg.NewReports(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App,
		logger: p.logger, ident: p.ident, health: health,
		healthFinancePolicy: p.policy, limiter: ratelimit.NewPostgres(p.h.App)})
	provider := p.h.CreateTenantOrganization(p.tenant, "Access log review provider", "PROVIDER")
	person := uuid.New()
	p.h.AdminExec(`INSERT INTO party.person(id,tenant_id,first_name,last_name,normalized_name)
		VALUES($1,$2,'Synthetic','Member','synthetic member')`, person, p.tenant)
	event := uuid.New()
	p.h.AdminExec(`INSERT INTO audit.access_event
		(id,occurred_at,tenant_id,actor_id,person_id,resource_type,resource_id,
		 access_type,data_classification,purpose_code,reason_text,outcome)
		VALUES($1,$2,$3,$4,$5,'health_case',$6,'VIEW','HEALTH','TREATMENT',
		 'review-only-history', 'SUCCESS')`, event,
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC), p.tenant,
		p.actors["maker"].id, person, uuid.New())
	grant := p.grant(p.tenant, p.actors["reader"].member,
		"I1004_REVIEW_SCOPED_AUDIT", []string{"audit.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION', scope_id=$1
		WHERE tenant_id=$2 AND id=$3`, provider, p.tenant, grant)
	for _, tc := range []struct {
		name    string
		headers map[string]string
	}{
		{"provider", map[string]string{"X-Kapsora-App": "provider"}},
		{"any", map[string]string{"X-Kapsora-App": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body, _ := p.request("reader", http.MethodGet,
				"/api/v1/health-access-log?personId="+person.String()+"&limit=1", nil, tc.headers)
			if status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" {
				t.Fatalf("nonstandard scoped audit grant reached tenant history: status=%d code=%v items=%v",
					status, body["code"], body["items"])
			}
		})
	}
	status, body, _ := p.request("reader", http.MethodGet,
		"/api/v1/health-access-log?personId=invalid&cursor=tampered", nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" ||
		body["items"] != nil || body["nextCursor"] != nil {
		t.Fatalf("unauthorized invalid filters status=%d code=%v", status, body["code"])
	}
	// PERSON audit provenance is also a deliberately nonstandard stored grant.
	// A matching personId only narrows a tenant audit query; it does not earn it.
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON', scope_id=$1
		WHERE tenant_id=$2 AND id=$3`, person, p.tenant, grant)
	status, body, _ = p.request("reader", http.MethodGet,
		"/api/v1/health-access-log?personId="+person.String(), nil,
		map[string]string{"X-Kapsora-App": "member"})
	if status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" {
		t.Fatalf("nonstandard PERSON audit grant reached matching history: status=%d code=%v", status, body["code"])
	}
	var security int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND actor_id=$2 AND event_category='SECURITY'
		AND action_code='authorization.denied' AND outcome='DENIED'
		AND detail_json->>'permission'='audit.read'`,
		p.tenant, p.actors["reader"].id).Scan(&security); err != nil {
		t.Fatal(err)
	}
	if security != 4 {
		t.Fatalf("audited scoped refusals=%d, want 4", security)
	}
	var unsafeDetail, healthDenial int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND actor_id=$2 AND event_category='SECURITY'
		AND action_code='authorization.denied' AND detail_json <> '{"permission":"audit.read"}'::jsonb`,
		p.tenant, p.actors["reader"].id).Scan(&unsafeDetail); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.access_event
		WHERE tenant_id=$1 AND actor_id=$2 AND outcome='DENIED'`,
		p.tenant, p.actors["reader"].id).Scan(&healthDenial); err != nil {
		t.Fatal(err)
	}
	if unsafeDetail != 0 || healthDenial != 0 {
		t.Fatalf("refusal carried query/history detail=%d or recursive access denials=%d",
			unsafeDetail, healthDenial)
	}
}

func healthAccessReviewGrantRole(p *hf013nPilot, actor, role string) uuid.UUID {
	p.t.Helper()
	var grant uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.access_grant
		(tenant_id,tenant_membership_id,role_id)
		SELECT $1,$2,id FROM iam.role WHERE tenant_id=$1 AND code=$3 RETURNING id`,
		p.tenant, p.actors[actor].member, role).Scan(&grant); err != nil {
		p.t.Fatal(err)
	}
	return grant
}

func healthAccessReviewEvent(p *hf013nPilot, id, tenant uuid.UUID, person, resource *uuid.UUID,
	resourceType, classification, outcome string, at time.Time,
) {
	p.t.Helper()
	p.h.AdminExec(`INSERT INTO audit.access_event
		(id,occurred_at,tenant_id,actor_id,person_id,resource_type,resource_id,
		 access_type,data_classification,purpose_code,reason_text,outcome)
		VALUES($1,$2,$3,$4,$5,$6,$7,'SEARCH',$8,
		 'CLAIM_REVIEW','synthetic history reason',$9)`,
		id, at, tenant, p.actors["maker"].id, person, resourceType,
		resource, classification, outcome)
}

func healthAccessReviewPage(t *testing.T, p *hf013nPilot, actor, query string,
	headers map[string]string,
) (map[string]any, []string, string) {
	t.Helper()
	status, body, _ := p.request(actor, http.MethodGet,
		"/api/v1/health-access-log?"+query, nil, headers)
	if status != http.StatusOK {
		t.Fatalf("access-log page status=%d code=%v", status, body["code"])
	}
	items, ok := body["items"].([]any)
	if !ok {
		t.Fatal("access-log page missing items")
	}
	ids := make([]string, 0, len(items))
	for _, raw := range items {
		ids = append(ids, raw.(map[string]any)["id"].(string))
	}
	cursor, _ := body["nextCursor"].(string)
	return body, ids, cursor
}

func TestHealthAccessLogAuthorityReviewPagingAndTenantHistory(t *testing.T) {
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec(p.cfg.Session.SigningKey)
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(),
		Reports: healthpg.NewReports(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, healthFinancePolicy: p.policy,
		limiter: ratelimit.NewPostgres(p.h.App)})
	healthAccessReviewGrantRole(p, "reader", "AUDITOR")
	at := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	personA, personB, foreignPerson, resource := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ids := []uuid.UUID{
		uuid.MustParse("00000000-0000-4000-8000-000000009004"),
		uuid.MustParse("00000000-0000-4000-8000-000000009003"),
		uuid.MustParse("00000000-0000-4000-8000-000000009002"),
		uuid.MustParse("00000000-0000-4000-8000-000000009001"),
	}
	healthAccessReviewEvent(p, ids[0], p.tenant, &personA, &resource, "health_case", "HEALTH", "SUCCESS", at)
	healthAccessReviewEvent(p, ids[1], p.tenant, &personB, nil, "medical_report", "HEALTH", "DENIED", at)
	healthAccessReviewEvent(p, ids[2], p.tenant, nil, nil, "legacy_unknown", "HEALTH", "SUCCESS", at)
	healthAccessReviewEvent(p, ids[3], p.tenant, &personA, nil, "diagnosis", "HEALTH", "DENIED", at)
	healthAccessReviewEvent(p, uuid.MustParse("00000000-0000-4000-8000-000000009006"),
		p.tenant, &personA, nil, "health_case", "PERSONAL", "SUCCESS", at)
	healthAccessReviewEvent(p, uuid.MustParse("00000000-0000-4000-8000-000000009005"),
		p.other, &foreignPerson, nil, "medical_report", "HEALTH", "SUCCESS", at)
	var beforeAccess, beforeAudit int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.access_event
		WHERE tenant_id=$1`, p.tenant).Scan(&beforeAccess); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1`, p.tenant).Scan(&beforeAudit); err != nil {
		t.Fatal(err)
	}
	var got []string
	cursor := ""
	for page := 0; page < len(ids); page++ {
		query := "limit=1"
		if cursor != "" {
			query += "&cursor=" + url.QueryEscape(cursor)
		}
		body, pageIDs, next := healthAccessReviewPage(t, p, "reader", query, nil)
		if len(pageIDs) != 1 || pageIDs[0] != ids[page].String() {
			t.Fatalf("page %d ids=%v, want %s", page, pageIDs, ids[page])
		}
		item := body["items"].([]any)[0].(map[string]any)
		if item["purposeCode"] != "CLAIM_REVIEW" || item["reasonText"] != "synthetic history reason" ||
			item["accessType"] != "SEARCH" || item["actorId"] != p.actors["maker"].id.String() ||
			item["membershipId"] != nil {
			t.Fatal("historical event fields changed")
		}
		if page == 1 && (item["outcome"] != "DENIED" || item["resourceId"] != nil) {
			t.Fatal("historical denied/null-resource event changed")
		}
		if page == 1 && item["resourceType"] != "medical_report" {
			t.Fatal("historical resource type changed")
		}
		if page == 2 && (item["personId"] != nil || item["resourceType"] != "legacy_unknown") {
			t.Fatal("historical null-person event changed")
		}
		if page < len(ids)-1 && next == "" || page == len(ids)-1 && next != "" {
			t.Fatalf("page %d nextCursor presence=%t", page, next != "")
		}
		got = append(got, pageIDs...)
		cursor = next
	}
	want := []string{ids[0].String(), ids[1].String(), ids[2].String(), ids[3].String()}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("keyset traversal=%v, want=%v", got, want)
	}
	_, narrowed, next := healthAccessReviewPage(t, p, "reader",
		"personId="+personA.String()+"&limit=10", nil)
	if !reflect.DeepEqual(narrowed, []string{ids[0].String(), ids[3].String()}) || next != "" {
		t.Fatalf("person narrowing=%v cursor=%t", narrowed, next != "")
	}
	for _, unknown := range []uuid.UUID{uuid.New(), foreignPerson} {
		_, rows, next := healthAccessReviewPage(t, p, "reader",
			"personId="+unknown.String(), nil)
		if len(rows) != 0 || next != "" {
			t.Fatal("unknown person selected history")
		}
	}
	status, body, _ := p.request("reader", http.MethodGet,
		"/api/v1/health-access-log?cursor=tampered", nil, nil)
	if status != http.StatusBadRequest || body["code"] != "CURSOR_INVALID" {
		t.Fatalf("authorized invalid cursor status=%d code=%v", status, body["code"])
	}
	var afterAccess, afterAudit int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.access_event
		WHERE tenant_id=$1`, p.tenant).Scan(&afterAccess); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1`, p.tenant).Scan(&afterAudit); err != nil {
		t.Fatal(err)
	}
	if afterAccess != beforeAccess || afterAudit != beforeAudit {
		t.Fatalf("audit-log reads changed access events %d->%d or audit events %d->%d",
			beforeAccess, afterAccess, beforeAudit, afterAudit)
	}
}

func TestHealthAccessLogAuthorityReviewCurrentGrantAndApps(t *testing.T) {
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec(p.cfg.Session.SigningKey)
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(),
		Reports: healthpg.NewReports(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, healthFinancePolicy: p.policy,
		limiter: ratelimit.NewPostgres(p.h.App)})
	auditor := healthAccessReviewGrantRole(p, "reader", "AUDITOR")
	healthAccessReviewGrantRole(p, "maker", "TENANT_ADMIN")
	healthAccessReviewGrantRole(p, "checker", "SPONSOR_HR")
	healthAccessReviewGrantRole(p, "ungranted", "MEDICAL_REVIEWER")
	provider := p.h.CreateTenantOrganization(p.tenant, "Standard access-log provider", "PROVIDER")
	p.h.AdminExec(`INSERT INTO iam.access_grant
		(tenant_id,tenant_membership_id,role_id,scope_type,scope_id)
		SELECT $1,$2,id,'ORGANIZATION',$3 FROM iam.role
		WHERE tenant_id=$1 AND code='PROVIDER_STAFF'`,
		p.tenant, p.actors["checker"].member, provider)
	person := uuid.New()
	p.h.AdminExec(`INSERT INTO party.person(id,tenant_id,first_name,last_name,normalized_name)
		VALUES($1,$2,'Staff','Member','staff member')`, person, p.tenant)
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type,scope_id)
		SELECT $1,$2,id,'PERSON',$3 FROM iam.role WHERE tenant_id=$1 AND code='MEMBER'`,
		p.tenant, p.actors["reader"].member, person)
	for _, tc := range []struct {
		actor, app string
		want       int
	}{
		{"reader", "backoffice", http.StatusOK},
		{"reader", "", http.StatusOK},
		{"reader", "provider", http.StatusForbidden},
		{"reader", "member", http.StatusForbidden},
		{"maker", "backoffice", http.StatusOK},
		{"checker", "backoffice", http.StatusForbidden},
		{"checker", "provider", http.StatusForbidden},
		{"ungranted", "backoffice", http.StatusForbidden},
	} {
		status, body, _ := p.request(tc.actor, http.MethodGet,
			"/api/v1/health-access-log?limit=1", nil,
			map[string]string{"X-Kapsora-App": tc.app})
		if status != tc.want {
			t.Fatalf("actor=%s app=%q status=%d want=%d code=%v",
				tc.actor, tc.app, status, tc.want, body["code"])
		}
	}
	// The already logged-in browser must resolve grants on each request.
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(
		clock_timestamp()-interval '2 hours',clock_timestamp()-interval '1 hour','[)')
		WHERE tenant_id=$1 AND id=$2`, p.tenant, auditor)
	status, body, _ := p.request("reader", http.MethodGet,
		"/api/v1/health-access-log?limit=1", nil, nil)
	if status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" {
		t.Fatalf("expired grant remained usable: status=%d code=%v", status, body["code"])
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(
		clock_timestamp()-interval '1 minute',NULL,'[)')
		WHERE tenant_id=$1 AND id=$2`, p.tenant, auditor)
	status, body, _ = p.request("reader", http.MethodGet,
		"/api/v1/health-access-log?limit=1", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("restored grant status=%d code=%v", status, body["code"])
	}
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND id=$2`, p.tenant, auditor)
	status, body, _ = p.request("reader", http.MethodGet,
		"/api/v1/health-access-log?limit=1", nil, nil)
	if status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" {
		t.Fatalf("revoked grant remained usable: status=%d code=%v", status, body["code"])
	}
	// Renew once to isolate membership and active-tenant checks from grant loss.
	healthAccessReviewGrantRole(p, "reader", "AUDITOR")
	status, body, _ = p.request("reader", http.MethodGet,
		"/api/v1/health-access-log?limit=1", nil,
		map[string]string{"X-Tenant-ID": p.other.String()})
	if status != http.StatusForbidden || body["code"] != "TENANT_MISMATCH" ||
		body["items"] != nil || body["nextCursor"] != nil {
		t.Fatalf("wrong active tenant selected history: status=%d code=%v", status, body["code"])
	}
	p.h.AdminExec(`UPDATE iam.tenant_membership SET membership_status='SUSPENDED'
		WHERE tenant_id=$1 AND id=$2`, p.tenant, p.actors["reader"].member)
	status, body, _ = p.request("reader", http.MethodGet,
		"/api/v1/health-access-log?limit=1", nil, nil)
	if status != http.StatusForbidden || body["code"] != "TENANT_ACCESS_DENIED" ||
		body["items"] != nil || body["nextCursor"] != nil {
		t.Fatalf("suspended membership selected history: status=%d code=%v", status, body["code"])
	}
}
