package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
	workflowapp "github.com/celikbros/kapsora/internal/workflow/application"
	workflowpg "github.com/celikbros/kapsora/internal/workflow/infrastructure/postgres"
)

// Authenticated report reads must take their provider boundary from
// health.case.read, not an unrelated report-management or clinical grant.
func TestReportStayAuthorityReportReadUsesReadGrant(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Report read decoy B", "PROVIDER")
	_, readRole := p.scopedConsumerActor("reportstayread", a, b, "health.case.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["reportstayread"].member, readRole, b)
	clinicalReviewGrant(p, "reportstayread", "REPORT_STAY_MANAGE_B", "health.medical_report.manage", b)
	clinicalReviewGrant(p, "reportstayread", "REPORT_STAY_CLINICAL_B", "health.clinical.read", b)
	reportA, reportB := uuid.New(), uuid.New()
	for _, tc := range []struct {
		id, provider uuid.UUID
		reference    string
	}{
		{reportA, a, "MR-20260315-AAAAAAAA"},
		{reportB, b, "MR-20260315-BBBBBBBB"},
	} {
		p.h.AdminExec(`INSERT INTO health.medical_report
			(id,tenant_id,person_id,reference,root_report_id,report_type,
			 issuing_provider_organization_id,issued_at,valid_from,valid_to,clinical_summary)
			VALUES($1,$2,$3,$4,$1,'ONCOLOGY',$5,'2026-03-15','2026-03-15',
			 '2026-12-31','REPORT_STAY_B_SENTINEL')`,
			tc.id, p.tenant, seed.person, tc.reference, tc.provider)
	}
	headers := map[string]string{"X-Kapsora-App": "provider"}
	for _, tc := range []struct {
		id   uuid.UUID
		want int
	}{
		{reportA, http.StatusOK},
		{reportB, http.StatusNotFound},
	} {
		status, body, _ := p.request("reportstayread", http.MethodGet,
			"/api/v1/medical-reports/"+tc.id.String(), nil, headers)
		if status != tc.want {
			t.Fatalf("report %s status=%d want=%d body=%v", tc.id, status, tc.want, body)
		}
	}
	for _, id := range []uuid.UUID{reportA, reportB} {
		p.h.AdminExec(`INSERT INTO health.medical_report_usage
			(tenant_id,report_id,used_by_type,used_by_id) VALUES($1,$2,'CLAIM',$3)`,
			p.tenant, id, uuid.New())
	}
	for _, tc := range []struct {
		id   uuid.UUID
		want int
	}{
		{reportA, http.StatusOK},
		{reportB, http.StatusNotFound},
	} {
		status, body, _ := p.request("reportstayread", http.MethodGet,
			"/api/v1/medical-reports/"+tc.id.String()+"/usages", nil, headers)
		if status != tc.want {
			t.Fatalf("report usages %s status=%d want=%d body=%v", tc.id, status, tc.want, body)
		}
		if status == http.StatusOK && len(body["items"].([]any)) != 1 {
			t.Fatalf("own report usage lost: %v", body)
		}
	}
	status, reportPage, _ := p.request("reportstayread", http.MethodGet,
		"/api/v1/medical-reports/?limit=10", nil, headers)
	if status != http.StatusOK || len(reportPage["items"].([]any)) != 1 ||
		reportPage["items"].([]any)[0].(map[string]any)["id"] != reportA.String() {
		t.Fatalf("report list escaped read(A): status=%d body=%v", status, reportPage)
	}
	status, reportPage, _ = p.request("reportstayread", http.MethodGet,
		"/api/v1/medical-reports/?limit=1", nil, headers)
	if status != http.StatusOK || len(reportPage["items"].([]any)) != 1 ||
		reportPage["items"].([]any)[0].(map[string]any)["id"] != reportA.String() {
		t.Fatalf("report B consumed page boundary before read(A): status=%d body=%v",
			status, reportPage)
	}
	status, reportPage, _ = p.request("reportstayread", http.MethodGet,
		"/api/v1/medical-reports/?providerOrganizationId="+b.String(), nil, headers)
	if status != http.StatusOK || len(reportPage["items"].([]any)) != 0 {
		t.Fatalf("report B filter widened read(A): status=%d body=%v", status, reportPage)
	}
	caseA, caseB := uuid.MustParse(seed.newCaseFor(a)), uuid.MustParse(seed.newCaseFor(b))
	makeStay := func(provider, caseID uuid.UUID, reference string) uuid.UUID {
		t.Helper()
		var requestID, stayID uuid.UUID
		seed.scan(&requestID, `INSERT INTO service.service_request
			(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
			 provider_tenant_organization_id,service_date,channel)
			VALUES($1,$2,'PREAUTHORIZATION',$3,$4,$5,$6,'2026-03-15','BACKOFFICE') RETURNING id`,
			p.tenant, reference, seed.person, seed.program, seed.enrollment, provider)
		seed.scan(&stayID, `INSERT INTO health.inpatient_stay
			(tenant_id,case_id,provider_organization_id,admission_at,estimated_days,
			 expected_discharge_at,discharge_at,status,service_request_id,actual_days,released_days)
			VALUES($1,$2,$3,'2026-03-15T12:00:00Z',1,'2026-03-16T12:00:00Z',
			 '2026-03-16T12:00:00Z','DISCHARGED',$4,1,0) RETURNING id`,
			p.tenant, caseID, provider, requestID)
		return stayID
	}
	stayA := makeStay(a, caseA, "SR-20260315-AAAAAAAA")
	stayB := makeStay(b, caseB, "SR-20260315-BBBBBBBB")
	for _, suffix := range []string{"", "/reconciliation"} {
		for _, tc := range []struct {
			id   uuid.UUID
			want int
		}{
			{stayA, http.StatusOK},
			{stayB, http.StatusNotFound},
		} {
			status, body, _ := p.request("reportstayread", http.MethodGet,
				"/api/v1/inpatient-stays/"+tc.id.String()+suffix, nil, headers)
			if status != tc.want {
				t.Fatalf("stay %s%s status=%d want=%d body=%v", tc.id, suffix, status, tc.want, body)
			}
		}
	}
	status, stayPage, _ := p.request("reportstayread", http.MethodGet,
		"/api/v1/inpatient-stays/?limit=10", nil, headers)
	if status != http.StatusOK || len(stayPage["items"].([]any)) != 1 ||
		stayPage["items"].([]any)[0].(map[string]any)["id"] != stayA.String() {
		t.Fatalf("stay list escaped read(A): status=%d body=%v", status, stayPage)
	}
	status, stayPage, _ = p.request("reportstayread", http.MethodGet,
		"/api/v1/inpatient-stays/?limit=1", nil, headers)
	if status != http.StatusOK || len(stayPage["items"].([]any)) != 1 ||
		stayPage["items"].([]any)[0].(map[string]any)["id"] != stayA.String() {
		t.Fatalf("stay B consumed page boundary before read(A): status=%d body=%v",
			status, stayPage)
	}
	status, stayPage, _ = p.request("reportstayread", http.MethodGet,
		"/api/v1/inpatient-stays/?providerOrganizationId="+b.String(), nil, headers)
	if status != http.StatusOK || len(stayPage["items"].([]any)) != 0 {
		t.Fatalf("stay B filter widened read(A): status=%d body=%v", status, stayPage)
	}
	// A second ORGANIZATION grant for the same read permission includes B;
	// a separate TENANT grant then includes even a nil-provider report in an
	// AppAny request despite the narrower organization and person grants.
	p.restoreScopedGrant(p.actors["reportstayread"].member, readRole, b)
	status, reportPage, _ = p.request("reportstayread", http.MethodGet,
		"/api/v1/medical-reports/?limit=10", nil, headers)
	if status != http.StatusOK || len(reportPage["items"].([]any)) != 2 {
		t.Fatalf("two same-permission report organizations not unioned: status=%d body=%v",
			status, reportPage)
	}
	status, stayPage, _ = p.request("reportstayread", http.MethodGet,
		"/api/v1/inpatient-stays/?limit=10", nil, headers)
	if status != http.StatusOK || len(stayPage["items"].([]any)) != 2 {
		t.Fatalf("two same-permission stay organizations not unioned: status=%d body=%v",
			status, stayPage)
	}
	nilBody := map[string]any{"personId": seed.person.String(), "reportType": "ONCOLOGY",
		"issuedAt": "2026-03-15", "validFrom": "2026-03-15", "validTo": "2026-12-31"}
	status, _, _ = p.request("reportstayread", http.MethodPost,
		"/api/v1/medical-reports/", nilBody,
		map[string]string{"X-Kapsora-App": "", "Idempotency-Key": "report-stay-nil-org-" + uuid.NewString()})
	if status != http.StatusForbidden {
		t.Fatalf("organization-only caller created nil-provider report: status=%d", status)
	}
	p.grant(p.tenant, p.actors["reportstayread"].member, "REPORT_STAY_MIXED_TENANT",
		[]string{"health.case.read", "health.case.manage", "health.medical_report.manage"})
	personGrant := p.grant(p.tenant, p.actors["reportstayread"].member,
		"REPORT_STAY_UNRELATED_PERSON", []string{"health.clinical.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE id=$2`,
		seed.person, personGrant)
	status, nilReport, _ := p.request("reportstayread", http.MethodPost,
		"/api/v1/medical-reports/", nilBody,
		map[string]string{"X-Kapsora-App": "", "Idempotency-Key": "report-stay-nil-tenant-" + uuid.NewString()})
	if status != http.StatusCreated || nilReport["issuingProviderOrganizationId"] != nil {
		t.Fatalf("mixed TENANT/AppAny nil-provider report creation: status=%d body=%v",
			status, nilReport)
	}
	status, nilDetail, _ := p.request("reportstayread", http.MethodGet,
		"/api/v1/medical-reports/"+nilReport["id"].(string), nil,
		map[string]string{"X-Kapsora-App": ""})
	if status != http.StatusOK || nilDetail["id"] != nilReport["id"] {
		t.Fatalf("mixed TENANT/AppAny nil-provider report read: status=%d body=%v",
			status, nilDetail)
	}
	caseTenant := seed.newCaseFor(b)
	status, tenantStay, _ := p.request("reportstayread", http.MethodPost,
		"/api/v1/inpatient-stays/", map[string]any{"caseId": caseTenant,
			"providerOrganizationId": b.String(), "admissionAt": "2026-03-15T12:00:00Z",
			"estimatedDays": 1},
		map[string]string{"X-Kapsora-App": "", "Idempotency-Key": "report-stay-tenant-stay-" + uuid.NewString(),
			"If-Match": `"none"`})
	if status != http.StatusCreated || tenantStay["providerOrganizationId"] != b.String() {
		t.Fatalf("mixed TENANT/AppAny stay creation: status=%d body=%v", status, tenantStay)
	}
}

type reportStayEffectCounts struct {
	reports, stays, requests, authorizations, ledger, reservations int
	workEvents, businessAudit, successfulAccess, outbox            int
}

func reportStayEffects(t *testing.T, p *hf013nPilot) reportStayEffectCounts {
	t.Helper()
	count := func(query string) int {
		t.Helper()
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), query, p.tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	return reportStayEffectCounts{
		reports:          count(`SELECT count(*) FROM health.medical_report WHERE tenant_id=$1`),
		stays:            count(`SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1`),
		requests:         count(`SELECT count(*) FROM service.service_request WHERE tenant_id=$1`),
		authorizations:   count(`SELECT count(*) FROM service.authorization WHERE tenant_id=$1`),
		ledger:           count(`SELECT count(*) FROM benefit.entitlement_ledger WHERE tenant_id=$1`),
		reservations:     count(`SELECT count(*) FROM benefit.entitlement_reservation WHERE tenant_id=$1`),
		workEvents:       count(`SELECT count(*) FROM workflow.status_event WHERE tenant_id=$1`),
		businessAudit:    count(`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND event_category='BUSINESS'`),
		successfulAccess: count(`SELECT count(*) FROM audit.access_event WHERE tenant_id=$1 AND outcome='SUCCESS'`),
		outbox:           count(`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`),
	}
}

// A read grant for B cannot supply either command permission's provider scope.
// Each denial precedes the row version and lifecycle checks, and must leave the
// resource plus the ordinary business side effects untouched.
func TestReportStayAuthorityCommandsUseTheirOwnGrant(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Report stay command B", "PROVIDER")
	_, manageRole := p.scopedConsumerActor("reportstaymanage", a, b,
		"health.medical_report.manage", "health.case.manage")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["reportstaymanage"].member, manageRole, b)
	clinicalReviewGrant(p, "reportstaymanage", "REPORT_STAY_READ_B", "health.case.read", b)
	_, reviewRole := p.scopedConsumerActor("reportstayreview", a, b,
		"health.medical_report.review")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["reportstayreview"].member, reviewRole, b)
	clinicalReviewGrant(p, "reportstayreview", "REPORT_STAY_MANAGE_B_REVIEWER",
		"health.medical_report.manage", b)
	insertReport := func(status, reference string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		p.h.AdminExec(`INSERT INTO health.medical_report
			(id,tenant_id,person_id,reference,root_report_id,report_type,
			 issuing_provider_organization_id,issued_at,valid_from,valid_to,status,submitted_at)
			VALUES($1,$2,$3,$4,$1,'ONCOLOGY',$5,'2026-03-15',
			 '2026-03-15','2026-12-31',$6,
			 CASE WHEN $6='DRAFT' THEN NULL ELSE '2026-03-15T12:00:00Z'::timestamptz END)`,
			id, p.tenant, seed.person, reference, b, status)
		return id
	}
	draft := insertReport("DRAFT", "MR-20260315-CCCCCCCC")
	submitted := insertReport("SUBMITTED", "MR-20260315-DDDDDDDD")
	underReview := insertReport("UNDER_REVIEW", "MR-20260315-EEEEEEEE")
	caseB := uuid.MustParse(seed.newCaseFor(b))
	var requestB, stayB uuid.UUID
	seed.scan(&requestB, `INSERT INTO service.service_request
		(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
		 provider_tenant_organization_id,service_date,channel)
		VALUES($1,'SR-20260315-CCCCCCCC','PREAUTHORIZATION',$2,$3,$4,$5,
		 '2026-03-15','BACKOFFICE') RETURNING id`,
		p.tenant, seed.person, seed.program, seed.enrollment, b)
	seed.scan(&stayB, `INSERT INTO health.inpatient_stay
		(tenant_id,case_id,provider_organization_id,admission_at,estimated_days,
		 expected_discharge_at,status,service_request_id)
		VALUES($1,$2,$3,'2026-03-15T12:00:00Z',1,
		 '2026-03-16T12:00:00Z','REQUESTED',$4) RETURNING id`,
		p.tenant, caseB, b, requestB)
	count := func(table string) int {
		t.Helper()
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), table, p.tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	beforeReports := count(`SELECT count(*) FROM health.medical_report WHERE tenant_id=$1`)
	beforeStays := count(`SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1`)
	beforeRequests := count(`SELECT count(*) FROM service.service_request WHERE tenant_id=$1`)
	beforeAudit := count(`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND event_category='BUSINESS'`)
	beforeOutbox := count(`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`)
	base := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`}
	call := func(actor, method, path string, body any, want int) {
		t.Helper()
		headers := map[string]string{}
		for key, value := range base {
			headers[key] = value
		}
		headers["Idempotency-Key"] = "report-stay-denied-" + uuid.NewString()
		if method == http.MethodPost && (path == "/api/v1/medical-reports/" ||
			path == "/api/v1/inpatient-stays/") {
			headers["If-Match"] = `"none"`
		}
		status, got, _ := p.request(actor, method, path, body, headers)
		if status != want {
			t.Fatalf("%s %s as %s: status=%d want=%d body=%v", method, path, actor, status, want, got)
		}
	}
	createReport := map[string]any{
		"personId": seed.person.String(), "issuingProviderOrganizationId": b.String(),
		"reportType": "ONCOLOGY", "issuedAt": "2026-03-15",
		"validFrom": "2026-03-15", "validTo": "2026-12-31",
	}
	call("reportstaymanage", http.MethodPost, "/api/v1/medical-reports/",
		createReport, http.StatusForbidden)
	call("reportstaymanage", http.MethodPatch, "/api/v1/medical-reports/"+draft.String(),
		map[string]any{"issuingProviderOrganizationId": b.String(),
			"reportType": "ONCOLOGY", "issuedAt": "2026-03-15",
			"validFrom": "2026-03-15", "validTo": "2026-12-31"}, http.StatusNotFound)
	call("reportstaymanage", http.MethodPut, "/api/v1/medical-reports/"+draft.String()+"/services",
		map[string]any{"items": []any{}}, http.StatusNotFound)
	call("reportstaymanage", http.MethodPost, "/api/v1/medical-reports/"+draft.String()+"/submit",
		nil, http.StatusNotFound)
	call("reportstaymanage", http.MethodPost, "/api/v1/medical-reports/"+draft.String()+"/cancel",
		nil, http.StatusNotFound)
	call("reportstayreview", http.MethodPost,
		"/api/v1/medical-reports/"+submitted.String()+"/start-review", nil, http.StatusNotFound)
	call("reportstayreview", http.MethodPost,
		"/api/v1/medical-reports/"+underReview.String()+"/approve", map[string]any{}, http.StatusNotFound)
	call("reportstayreview", http.MethodPost,
		"/api/v1/medical-reports/"+underReview.String()+"/reject",
		map[string]any{"rejectReasonCode": "MEDICAL_REASON"}, http.StatusNotFound)
	call("reportstaymanage", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
		"caseId": caseB.String(), "providerOrganizationId": b.String(),
		"admissionAt": "2026-03-15T12:00:00Z", "estimatedDays": 1,
	}, http.StatusForbidden)
	stayPath := "/api/v1/inpatient-stays/" + stayB.String()
	call("reportstaymanage", http.MethodPost, stayPath+"/extensions",
		map[string]any{"additionalDays": 1, "reasonCode": "MEDICAL_NEED"}, http.StatusNotFound)
	call("reportstaymanage", http.MethodPut, stayPath+"/segments",
		map[string]any{"items": []any{}}, http.StatusNotFound)
	call("reportstaymanage", http.MethodPost, stayPath+"/discharge", map[string]any{}, http.StatusNotFound)
	call("reportstaymanage", http.MethodPost, stayPath+"/cancel",
		map[string]any{"reasonCode": "OTHER"}, http.StatusNotFound)
	if after := count(`SELECT count(*) FROM health.medical_report WHERE tenant_id=$1`); after != beforeReports {
		t.Fatalf("denials created reports: before=%d after=%d", beforeReports, after)
	}
	if after := count(`SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1`); after != beforeStays {
		t.Fatalf("denials created stays: before=%d after=%d", beforeStays, after)
	}
	if after := count(`SELECT count(*) FROM service.service_request WHERE tenant_id=$1`); after != beforeRequests {
		t.Fatalf("denials created service requests: before=%d after=%d", beforeRequests, after)
	}
	if after := count(`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND event_category='BUSINESS'`); after != beforeAudit {
		t.Fatalf("denials created business audit: before=%d after=%d", beforeAudit, after)
	}
	if after := count(`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`); after != beforeOutbox {
		t.Fatalf("denials created outbox effects: before=%d after=%d", beforeOutbox, after)
	}
	for _, tc := range []struct {
		id     uuid.UUID
		status string
	}{
		{draft, "DRAFT"}, {submitted, "SUBMITTED"}, {underReview, "UNDER_REVIEW"},
	} {
		var status string
		var version int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT status,row_version
			FROM health.medical_report WHERE tenant_id=$1 AND id=$2`, p.tenant, tc.id).
			Scan(&status, &version); err != nil {
			t.Fatal(err)
		}
		if status != tc.status || version != 1 {
			t.Fatalf("denial changed report %s: status=%s version=%d", tc.id, status, version)
		}
	}
	var status string
	var version int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT status,row_version
		FROM health.inpatient_stay WHERE tenant_id=$1 AND id=$2`, p.tenant, stayB).
		Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if status != "REQUESTED" || version != 1 {
		t.Fatalf("denial changed stay: status=%s version=%d", status, version)
	}
}

// The worklist claim and the report transition share one transaction. A
// worklist grant must not turn an unrelated report-management grant into the
// medical-review provider scope, and a hook refusal must roll back the claim.
func TestReportStayAuthorityWorkItemHookRollsBackScopedRefusal(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Work item report B", "PROVIDER")
	_, reviewRole := p.scopedConsumerActor("reportstayhook", a, b,
		"health.medical_report.review")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["reportstayhook"].member, reviewRole, b)
	clinicalReviewGrant(p, "reportstayhook", "REPORT_STAY_HOOK_B_MANAGE",
		"health.medical_report.manage", b)
	p.grant(p.tenant, p.actors["reportstayhook"].member,
		"REPORT_STAY_HOOK_WORKLIST", []string{"worklist.claim"})
	cursors, err := httpx.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(),
		Reports: healthpg.NewReports(), Audit: auditpg.New(),
		Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := workflowapp.New(workflowapp.Deps{Pool: p.h.App,
		Repo: workflowpg.New(), Audit: auditpg.New(), Cursors: cursors,
		ClaimHook: health, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, healthFinancePolicy: p.policy, health: health,
		workflows: workflow, limiter: ratelimit.NewPostgres(p.h.App)})
	reportID := uuid.New()
	p.h.AdminExec(`INSERT INTO health.medical_report
		(id,tenant_id,person_id,reference,root_report_id,report_type,
		 issuing_provider_organization_id,issued_at,valid_from,valid_to,status,submitted_at)
		VALUES($1,$2,$3,'MR-20260315-FFFFFFFF',$1,'ONCOLOGY',$4,
		 '2026-03-15','2026-03-15','2026-12-31','SUBMITTED',
		 '2026-03-15T12:00:00Z')`, reportID, p.tenant, seed.person, b)
	var queueID, itemID uuid.UUID
	seed.scan(&queueID, `INSERT INTO workflow.work_queue
		(tenant_id,code,name,domain_code,required_permission)
		VALUES($1,'MEDICAL_REVIEW','Medical review','HEALTH','worklist.claim') RETURNING id`, p.tenant)
	seed.scan(&itemID, `INSERT INTO workflow.work_item
		(tenant_id,queue_id,aggregate_type,aggregate_id,title,status)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'Report review','OPEN') RETURNING id`,
		p.tenant, queueID, reportID)
	var beforeEvents, beforeAudit int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM workflow.status_event
		WHERE tenant_id=$1 AND aggregate_type='WORK_ITEM' AND aggregate_id=$2`,
		p.tenant, itemID).Scan(&beforeEvents); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND event_category='BUSINESS'`, p.tenant).Scan(&beforeAudit); err != nil {
		t.Fatal(err)
	}
	status, body, _ := p.request("reportstayhook", http.MethodPost,
		"/api/v1/work-items/"+itemID.String()+"/claim", nil,
		map[string]string{"X-Kapsora-App": "",
			"Idempotency-Key": "report-stay-hook-" + uuid.NewString(),
			"If-Match":        `"1"`})
	if status != http.StatusNotFound {
		t.Fatalf("scoped hook refusal status=%d want=404 body=%v", status, body)
	}
	var reportStatus, itemStatus string
	var reportVersion, itemVersion int
	var assignee *uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT status,row_version FROM
		health.medical_report WHERE tenant_id=$1 AND id=$2`, p.tenant, reportID).
		Scan(&reportStatus, &reportVersion); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT status,row_version,assignee_actor_id
		FROM workflow.work_item WHERE tenant_id=$1 AND id=$2`, p.tenant, itemID).
		Scan(&itemStatus, &itemVersion, &assignee); err != nil {
		t.Fatal(err)
	}
	if reportStatus != "SUBMITTED" || reportVersion != 1 || itemStatus != "OPEN" ||
		itemVersion != 1 || assignee != nil {
		t.Fatalf("hook refusal left partial report/item state: report=%s/%d item=%s/%d assignee=%v",
			reportStatus, reportVersion, itemStatus, itemVersion, assignee)
	}
	var afterEvents, afterAudit int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM workflow.status_event
		WHERE tenant_id=$1 AND aggregate_type='WORK_ITEM' AND aggregate_id=$2`,
		p.tenant, itemID).Scan(&afterEvents); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND event_category='BUSINESS'`, p.tenant).Scan(&afterAudit); err != nil {
		t.Fatal(err)
	}
	if afterEvents != beforeEvents || afterAudit != beforeAudit {
		t.Fatalf("hook refusal committed effects: events=%d->%d audit=%d->%d",
			beforeEvents, afterEvents, beforeAudit, afterAudit)
	}
	// Claiming without report-review permission still claims work but leaves
	// this report's lifecycle alone. The hook is likewise inert for a different
	// aggregate even when the claimer does hold report-review permission.
	p.scopedConsumerActor("reportstaynohook", a, b, "worklist.claim")
	p.grant(p.tenant, p.actors["reportstaynohook"].member,
		"REPORT_STAY_NOHOOK_WORKLIST", []string{"worklist.claim"})
	for _, tc := range []struct {
		actor, aggregate string
		id               uuid.UUID
	}{
		{"reportstaynohook", "MEDICAL_REPORT", reportID},
		{"reportstayhook", "BATCH", uuid.New()},
	} {
		var noOpItem uuid.UUID
		seed.scan(&noOpItem, `INSERT INTO workflow.work_item
			(tenant_id,queue_id,aggregate_type,aggregate_id,title,status)
			VALUES($1,$2,$3,$4,'No-op claim','OPEN') RETURNING id`,
			p.tenant, queueID, tc.aggregate, tc.id)
		code, claimBody, _ := p.request(tc.actor, http.MethodPost,
			"/api/v1/work-items/"+noOpItem.String()+"/claim", nil,
			map[string]string{"X-Kapsora-App": "",
				"Idempotency-Key": "report-stay-hook-noop-" + uuid.NewString(),
				"If-Match":        `"1"`})
		if code != http.StatusOK || claimBody["status"] != "CLAIMED" {
			t.Fatalf("no-op %s hook claim status=%d body=%v", tc.aggregate, code, claimBody)
		}
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT status FROM health.medical_report
		WHERE tenant_id=$1 AND id=$2`, p.tenant, reportID).Scan(&reportStatus); err != nil {
		t.Fatal(err)
	}
	if reportStatus != "SUBMITTED" {
		t.Fatalf("no-review or non-report claim moved report to %s", reportStatus)
	}
}

// The seven report command codes include eight routes because approve and
// reject share one code. Every replay is checked with the operation grant
// expired and then restored, while unrelated B access remains available.
func TestReportStayAuthorityReportReceiptsRecheckOriginalScope(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Report receipt B", "PROVIDER")
	manageA, _ := p.scopedConsumerActor("reportstayreceipts", a, b,
		"health.medical_report.manage")
	reviewA := clinicalReviewGrant(p, "reportstayreceipts", "REPORT_RECEIPT_REVIEW_A",
		"health.medical_report.review", a)
	clinicalReviewGrant(p, "reportstayreceipts", "REPORT_RECEIPT_REVIEW_B",
		"health.medical_report.review", b)
	clinicalReviewGrant(p, "reportstayreceipts", "REPORT_RECEIPT_READ_B",
		"health.case.read", b)
	getID := func(rec []byte) uuid.UUID {
		t.Helper()
		var body struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec, &body); err != nil {
			t.Fatal(err)
		}
		id, err := uuid.Parse(body.ID)
		if err != nil {
			t.Fatalf("receipt has no report id: %s: %v", rec, err)
		}
		return id
	}
	exercise := func(label, method, path string, body any, ifMatch string,
		grant uuid.UUID, want int) *httptest.ResponseRecorder {
		t.Helper()
		key := "report-stay-" + label + "-" + uuid.NewString()
		request := func() *httptest.ResponseRecorder {
			headers := map[string]string{"Idempotency-Key": key}
			if ifMatch != "" {
				headers["If-Match"] = ifMatch
			}
			return clinicalReviewRaw(t, p, "reportstayreceipts", method, path, body, headers)
		}
		first := request()
		if first.Code != want {
			t.Fatalf("%s first status=%d want=%d body=%s", label, first.Code, want, first.Body.String())
		}
		baseline := reportStayEffects(t, p)
		p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
			tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
		denied := request()
		if denied.Code != http.StatusForbidden ||
			denied.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
			t.Fatalf("%s revoked operation scope replayed success: status=%d body=%s",
				label, denied.Code, denied.Body.String())
		}
		if got := reportStayEffects(t, p); got != baseline {
			t.Fatalf("%s denied replay changed effects %v -> %v", label, baseline, got)
		}
		p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
			tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
		restored := request()
		if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
			restored.Header().Get("ETag") != first.Header().Get("ETag") ||
			restored.Header().Get("Idempotent-Replayed") != "true" {
			t.Fatalf("%s restored receipt changed: status=%d body=%s ETag=%q replay=%q",
				label, restored.Code, restored.Body.String(), restored.Header().Get("ETag"),
				restored.Header().Get("Idempotent-Replayed"))
		}
		if got := reportStayEffects(t, p); got != baseline {
			t.Fatalf("%s restored replay changed effects %v -> %v", label, baseline, got)
		}
		return first
	}
	createBody := map[string]any{"personId": seed.person.String(),
		"issuingProviderOrganizationId": a.String(), "reportType": "ONCOLOGY",
		"issuedAt": "2026-03-15", "validFrom": "2026-03-15", "validTo": "2026-12-31"}
	created := exercise("create", http.MethodPost, "/api/v1/medical-reports/",
		createBody, "", manageA, http.StatusCreated)
	id := getID(created.Body.Bytes())
	path := "/api/v1/medical-reports/" + id.String()
	patched := exercise("update", http.MethodPatch, path,
		map[string]any{"issuingProviderOrganizationId": a.String(),
			"reportType": "ONCOLOGY", "issuedAt": "2026-03-15",
			"validFrom": "2026-03-15", "validTo": "2026-12-31"},
		created.Header().Get("ETag"), manageA, http.StatusOK)
	var definition uuid.UUID
	seed.scan(&definition, `SELECT id FROM catalog.service_definition
		WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	services := exercise("services", http.MethodPut, path+"/services",
		map[string]any{"items": []map[string]any{{
			"serviceDefinitionId": definition.String(), "coveredQuantity": "1.000000",
			"coveredAmount": "100.000000", "currencyCode": "TRY"}}},
		patched.Header().Get("ETag"), manageA, http.StatusOK)
	var objectID uuid.UUID
	digest := make([]byte, 32)
	copy(digest, id[:])
	seed.scan(&objectID, `INSERT INTO document.object
		(tenant_id,object_key,bucket,classification,original_filename,content_type,
		 byte_size,sha256,scan_status,owner_tenant_organization_id)
		VALUES($1,'secure/' || $2::text,'secure','HEALTH','review.pdf',
		 'application/pdf',1024,$3,'CLEAN',$4) RETURNING id`,
		p.tenant, id.String(), digest, a)
	p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code,required_permission)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'ONCOLOGY','health.clinical.read')`,
		p.tenant, objectID, id)
	submitted := exercise("submit", http.MethodPost, path+"/submit", nil,
		services.Header().Get("ETag"), manageA, http.StatusOK)
	started := exercise("start-review", http.MethodPost, path+"/start-review", nil,
		submitted.Header().Get("ETag"), reviewA, http.StatusOK)
	exercise("approve", http.MethodPost, path+"/approve", map[string]any{},
		started.Header().Get("ETag"), reviewA, http.StatusOK)
	rejectedID := uuid.New()
	p.h.AdminExec(`INSERT INTO health.medical_report
		(id,tenant_id,person_id,reference,root_report_id,report_type,
		 issuing_provider_organization_id,issued_at,valid_from,valid_to,status,submitted_at)
		VALUES($1,$2,$3,'MR-20260315-GGGGGGGG',$1,'ONCOLOGY',$4,
		 '2026-03-15','2026-03-15','2026-12-31','UNDER_REVIEW',
		 '2026-03-15T12:00:00Z')`, rejectedID, p.tenant, seed.person, a)
	exercise("reject", http.MethodPost,
		"/api/v1/medical-reports/"+rejectedID.String()+"/reject",
		map[string]any{"rejectReasonCode": "MEDICAL_REASON"}, `"1"`, reviewA, http.StatusOK)
	cancelID := uuid.New()
	p.h.AdminExec(`INSERT INTO health.medical_report
		(id,tenant_id,person_id,reference,root_report_id,report_type,
		 issuing_provider_organization_id,issued_at,valid_from,valid_to,status)
		VALUES($1,$2,$3,'MR-20260315-HHHHHHHH',$1,'ONCOLOGY',$4,
		 '2026-03-15','2026-03-15','2026-12-31','DRAFT')`,
		cancelID, p.tenant, seed.person, a)
	exercise("cancel", http.MethodPost,
		"/api/v1/medical-reports/"+cancelID.String()+"/cancel",
		nil, `"1"`, manageA, http.StatusOK)
}

// All five stay receipt codes retain the immutable stay provider. The caller
// has case read on B throughout, so that unrelated scope cannot restore a
// revoked case-manage(A) command response.
func TestReportStayAuthorityStayReceiptsRecheckOriginalScope(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 16, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Stay receipt B", "PROVIDER")
	manageA, _ := p.scopedConsumerActor("reportstaystayreceipts", a, b,
		"health.case.manage")
	clinicalReviewGrant(p, "reportstaystayreceipts", "STAY_RECEIPT_READ_B",
		"health.case.read", b)
	exercise := func(label, method, path string, body any, ifMatch string,
		want int) *httptest.ResponseRecorder {
		t.Helper()
		key := "report-stay-" + label + "-" + uuid.NewString()
		request := func() *httptest.ResponseRecorder {
			return clinicalReviewRaw(t, p, "reportstaystayreceipts", method, path,
				body, map[string]string{"Idempotency-Key": key, "If-Match": ifMatch})
		}
		first := request()
		if first.Code != want {
			t.Fatalf("%s first status=%d want=%d body=%s", label, first.Code, want, first.Body.String())
		}
		baseline := reportStayEffects(t, p)
		p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
			tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, manageA)
		denied := request()
		if denied.Code != http.StatusForbidden ||
			denied.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
			t.Fatalf("%s revoked stay manage scope replayed success: status=%d body=%s",
				label, denied.Code, denied.Body.String())
		}
		if got := reportStayEffects(t, p); got != baseline {
			t.Fatalf("%s denied replay changed effects %v -> %v", label, baseline, got)
		}
		p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
			tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, manageA)
		restored := request()
		if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
			restored.Header().Get("ETag") != first.Header().Get("ETag") ||
			restored.Header().Get("Idempotent-Replayed") != "true" {
			t.Fatalf("%s restored stay receipt changed: status=%d body=%s ETag=%q replay=%q",
				label, restored.Code, restored.Body.String(), restored.Header().Get("ETag"),
				restored.Header().Get("Idempotent-Replayed"))
		}
		if got := reportStayEffects(t, p); got != baseline {
			t.Fatalf("%s restored replay changed effects %v -> %v", label, baseline, got)
		}
		return first
	}
	create := func(label string) *httptest.ResponseRecorder {
		t.Helper()
		caseID := seed.newCaseFor(a)
		return exercise(label, http.MethodPost, "/api/v1/inpatient-stays/",
			map[string]any{"caseId": caseID, "providerOrganizationId": a.String(),
				"admissionAt": "2026-03-15T12:00:00Z", "estimatedDays": 1},
			`"none"`, http.StatusCreated)
	}
	created := create("stay-create")
	var createdBody struct {
		ID uuid.UUID `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdBody); err != nil || createdBody.ID == uuid.Nil {
		t.Fatalf("stay creation lacked id: %s: %v", created.Body.String(), err)
	}
	id := createdBody.ID
	path := "/api/v1/inpatient-stays/" + id.String()
	var requestID, authorizationID uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT service_request_id FROM
		health.inpatient_stay WHERE tenant_id=$1 AND id=$2`, p.tenant, id).Scan(&requestID); err != nil {
		t.Fatal(err)
	}
	seed.scan(&authorizationID, `INSERT INTO service.authorization
		(tenant_id,request_id,authorization_reference,valid_from,valid_to,idempotency_key)
		VALUES($1,$2,$3,'2026-03-15T12:00:00Z','2026-03-20T12:00:00Z',$4)
		RETURNING id`, p.tenant, requestID,
		"AUTH-REPORT-STAY-"+uuid.NewString()[:8], "auth-report-stay-"+uuid.NewString())
	p.h.AdminExec(`UPDATE health.inpatient_stay
		SET status='AUTHORIZED',authorized_days=1,authorization_id=$3
		WHERE tenant_id=$1 AND id=$2`, p.tenant, id, authorizationID)
	var version int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM
		health.inpatient_stay WHERE tenant_id=$1 AND id=$2`, p.tenant, id).Scan(&version); err != nil {
		t.Fatal(err)
	}
	mutatedETag := fmt.Sprintf(`"%d"`, version)
	extended := exercise("stay-extend", http.MethodPost, path+"/extensions",
		map[string]any{"additionalDays": 1, "reasonCode": "MEDICAL_NEED"},
		mutatedETag, http.StatusOK)
	segments := exercise("stay-segments", http.MethodPut, path+"/segments",
		map[string]any{"items": []map[string]any{{
			"segmentType": "WARD", "startsAt": "2026-03-15T12:00:00Z"}}},
		extended.Header().Get("ETag"), http.StatusOK)
	exercise("stay-discharge", http.MethodPost, path+"/discharge", map[string]any{},
		segments.Header().Get("ETag"), http.StatusOK)
	cancellable := create("stay-create-cancellable")
	var cancelBody struct {
		ID uuid.UUID `json:"id"`
	}
	if err := json.Unmarshal(cancellable.Body.Bytes(), &cancelBody); err != nil || cancelBody.ID == uuid.Nil {
		t.Fatalf("cancellable stay lacked id: %s: %v", cancellable.Body.String(), err)
	}
	exercise("stay-cancel", http.MethodPost,
		"/api/v1/inpatient-stays/"+cancelBody.ID.String()+"/cancel",
		map[string]any{"reasonCode": "ADMISSION_NOT_NEEDED"},
		cancellable.Header().Get("ETag"), http.StatusOK)
}

// A draft's provider can move after a successful response. The stored A
// response still needs A today, and its current B row also needs B. Legacy
// report bytes have no trustworthy original provider and fail closed, while
// an immutable-provider financial stay remains replayable without metadata.
func TestReportStayAuthorityTransferAndLegacyReceiptProvenance(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Transfer receipt B", "PROVIDER")
	grantA, role := p.scopedConsumerActor("reportstaytransfer", a, b,
		"health.medical_report.manage")
	var grantB uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM iam.access_grant
		WHERE tenant_id=$1 AND tenant_membership_id=$2 AND role_id=$3
		AND scope_type='ORGANIZATION' AND scope_id=$4`, p.tenant,
		p.actors["reportstaytransfer"].member, role, b).Scan(&grantB); err != nil {
		t.Fatal(err)
	}
	request := func(method, path string, body any, key, match string) *httptest.ResponseRecorder {
		t.Helper()
		headers := map[string]string{"Idempotency-Key": key}
		if match != "" {
			headers["If-Match"] = match
		}
		return clinicalReviewRaw(t, p, "reportstaytransfer", method, path, body, headers)
	}
	createKey := "report-stay-transfer-create-" + uuid.NewString()
	created := request(http.MethodPost, "/api/v1/medical-reports/",
		map[string]any{"personId": seed.person.String(),
			"issuingProviderOrganizationId": a.String(), "reportType": "ONCOLOGY",
			"issuedAt": "2026-03-15", "validFrom": "2026-03-15", "validTo": "2026-12-31"},
		createKey, "")
	if created.Code != http.StatusCreated {
		t.Fatalf("transfer source create=%d %s", created.Code, created.Body.String())
	}
	var source struct {
		ID uuid.UUID `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &source); err != nil || source.ID == uuid.Nil {
		t.Fatalf("transfer source id: %s: %v", created.Body.String(), err)
	}
	path := "/api/v1/medical-reports/" + source.ID.String()
	patchBody := func(provider uuid.UUID) map[string]any {
		return map[string]any{"issuingProviderOrganizationId": provider.String(),
			"reportType": "ONCOLOGY", "issuedAt": "2026-03-15",
			"validFrom": "2026-03-15", "validTo": "2026-12-31"}
	}
	updateKey := "report-stay-transfer-update-" + uuid.NewString()
	updatedA := request(http.MethodPatch, path, patchBody(a), updateKey,
		created.Header().Get("ETag"))
	if updatedA.Code != http.StatusOK {
		t.Fatalf("original A update=%d %s", updatedA.Code, updatedA.Body.String())
	}
	moved := request(http.MethodPatch, path, patchBody(b),
		"report-stay-transfer-move-"+uuid.NewString(), updatedA.Header().Get("ETag"))
	if moved.Code != http.StatusOK {
		t.Fatalf("A->B patch=%d %s", moved.Code, moved.Body.String())
	}
	baseline := reportStayEffects(t, p)
	replayA := func() *httptest.ResponseRecorder {
		t.Helper()
		return request(http.MethodPatch, path, patchBody(a), updateKey,
			created.Header().Get("ETag"))
	}
	setExpired := func(grant uuid.UUID, expired bool) {
		t.Helper()
		if expired {
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
				tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
		} else {
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
				tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
		}
	}
	for _, tc := range []struct {
		name             string
		expireA, expireB bool
	}{
		{"A-only", false, true}, {"B-only", true, false},
	} {
		setExpired(grantA, tc.expireA)
		setExpired(grantB, tc.expireB)
		denied := replayA()
		if denied.Code != http.StatusForbidden ||
			denied.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(denied.Body.Bytes(), updatedA.Body.Bytes()) {
			t.Fatalf("%s disclosed original A update after transfer: status=%d body=%s",
				tc.name, denied.Code, denied.Body.String())
		}
		if got := reportStayEffects(t, p); got != baseline {
			t.Fatalf("%s transfer replay changed effects %v -> %v", tc.name, baseline, got)
		}
	}
	setExpired(grantA, false)
	setExpired(grantB, false)
	restored := replayA()
	if restored.Code != updatedA.Code || !bytes.Equal(restored.Body.Bytes(), updatedA.Body.Bytes()) ||
		restored.Header().Get("ETag") != updatedA.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("A+B transfer replay changed original update: status=%d body=%s", restored.Code,
			restored.Body.String())
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body-'clinical'
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='medical_report.update'
		AND idempotency_key=$3`, p.tenant, p.actors["reportstaytransfer"].id, updateKey)
	legacy := replayA()
	if legacy.Code != http.StatusForbidden || legacy.Header().Get("Idempotent-Replayed") == "true" ||
		bytes.Equal(legacy.Body.Bytes(), updatedA.Body.Bytes()) {
		t.Fatalf("legacy report update disclosed unknown original provider: status=%d body=%s",
			legacy.Code, legacy.Body.String())
	}
	if got := reportStayEffects(t, p); got != baseline {
		t.Fatalf("legacy report replay changed effects %v -> %v", baseline, got)
	}
	// A stay provider cannot be edited, so the current row can recover a
	// financial legacy response's original ownership.
	clinicalReviewGrant(p, "reportstaytransfer", "TRANSFER_STAY_MANAGE_A",
		"health.case.manage", a)
	stayBody := map[string]any{"caseId": seed.newCaseFor(a),
		"providerOrganizationId": a.String(), "admissionAt": "2026-03-15T12:00:00Z",
		"estimatedDays": 1}
	stayKey := "report-stay-transfer-stay-" + uuid.NewString()
	stay := request(http.MethodPost, "/api/v1/inpatient-stays/", stayBody, stayKey, `"none"`)
	if stay.Code != http.StatusCreated || !bytes.Contains(stay.Body.Bytes(), []byte(`"projection":"FINANCIAL"`)) {
		t.Fatalf("legacy stay source=%d %s", stay.Code, stay.Body.String())
	}
	stayBaseline := reportStayEffects(t, p)
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body-'clinical'
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='inpatient_stay.create'
		AND idempotency_key=$3`, p.tenant, p.actors["reportstaytransfer"].id, stayKey)
	stayReplay := request(http.MethodPost, "/api/v1/inpatient-stays/", stayBody, stayKey, `"none"`)
	if stayReplay.Code != stay.Code || !bytes.Equal(stayReplay.Body.Bytes(), stay.Body.Bytes()) ||
		stayReplay.Header().Get("ETag") != stay.Header().Get("ETag") ||
		stayReplay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("valid legacy financial stay changed: status=%d body=%s", stayReplay.Code,
			stayReplay.Body.String())
	}
	if got := reportStayEffects(t, p); got != stayBaseline {
		t.Fatalf("legacy stay replay changed effects %v -> %v", stayBaseline, got)
	}
}

// The idempotency claim waits on a real PostgreSQL record lock. Refreshing
// permission after that wait matters because a valid grant at request start
// may be revoked before the stored bytes can be returned.
func TestReportStayAuthorityReceiptRechecksGrantAfterPostgresWait(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Report wait B", "PROVIDER")
	manageA, _ := p.scopedConsumerActor("reportstaywait", a, b,
		"health.medical_report.manage")
	clinicalReviewGrant(p, "reportstaywait", "REPORT_WAIT_READ_B", "health.case.read", b)
	key := "report-stay-real-lock-" + uuid.NewString()
	body := map[string]any{"personId": seed.person.String(),
		"issuingProviderOrganizationId": a.String(), "reportType": "ONCOLOGY",
		"issuedAt": "2026-03-15", "validFrom": "2026-03-15", "validTo": "2026-12-31"}
	request := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "reportstaywait", http.MethodPost,
			"/api/v1/medical-reports/", body, map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial report receipt=%d %s", first.Code, first.Body.String())
	}
	baseline := reportStayEffects(t, p)
	claimLock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = claimLock.Rollback(context.Background()) }()
	if _, err := claimLock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='medical_report.create'
		AND idempotency_key=$3`, p.tenant, p.actors["reportstaywait"].id, key); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan *httptest.ResponseRecorder, 1)
	go func() { blocked <- request() }()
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
			t.Fatalf("report replay completed before PostgreSQL claim lock released: status=%d body=%s",
				early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("report replay never reached observable PostgreSQL idempotency lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
		tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, manageA)
	if err := claimLock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case afterWait := <-blocked:
		if afterWait.Code != http.StatusForbidden ||
			afterWait.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(afterWait.Body.Bytes(), first.Body.Bytes()) {
			t.Fatalf("revoked report manage(A) escaped lock wait: status=%d body=%s",
				afterWait.Code, afterWait.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("report replay did not finish after PostgreSQL lock release")
	}
	if got := reportStayEffects(t, p); got != baseline {
		t.Fatalf("denied report lock-wait replay changed effects %v -> %v", baseline, got)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
		tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, manageA)
	restored := request()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("ETag") != first.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored report wait receipt changed: status=%d body=%s", restored.Code,
			restored.Body.String())
	}
	if got := reportStayEffects(t, p); got != baseline {
		t.Fatalf("restored report lock-wait replay changed effects %v -> %v", baseline, got)
	}
}

// Clinical projection remains independently granted here. Revoking only the
// original command scope still blocks both cached bodies, and forged trusted
// report metadata cannot substitute another kind, resource, person or owner.
func TestReportStayAuthorityClinicalReceiptsAndMetadataTamper(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Clinical receipt B", "PROVIDER")
	baseA, _ := p.scopedConsumerActor("reportstayclinical", a, b,
		"health.medical_report.manage", "health.case.manage")
	clinicalReviewGrant(p, "reportstayclinical", "REPORT_STAY_CLINICAL_A",
		"health.clinical.read", a)
	keyReport := "report-stay-clinical-report-" + uuid.NewString()
	reportBody := map[string]any{"personId": seed.person.String(),
		"issuingProviderOrganizationId": a.String(), "reportType": "ONCOLOGY",
		"issuedAt": "2026-03-15", "validFrom": "2026-03-15", "validTo": "2026-12-31",
		"clinicalSummary": "REPORT_STAY_CLINICAL_SENTINEL"}
	report := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "reportstayclinical", http.MethodPost,
			"/api/v1/medical-reports/", reportBody,
			map[string]string{"Idempotency-Key": keyReport})
	}
	firstReport := report()
	if firstReport.Code != http.StatusCreated ||
		!bytes.Contains(firstReport.Body.Bytes(), []byte("REPORT_STAY_CLINICAL_SENTINEL")) ||
		!bytes.Contains(firstReport.Body.Bytes(), []byte(`"projection":"CLINICAL"`)) {
		t.Fatalf("initial clinical report=%d %s", firstReport.Code, firstReport.Body.String())
	}
	caseID := seed.newCaseFor(a)
	keyStay := "report-stay-clinical-stay-" + uuid.NewString()
	stayBody := map[string]any{"caseId": caseID, "providerOrganizationId": a.String(),
		"admissionAt": "2026-03-15T12:00:00Z", "estimatedDays": 1}
	stay := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "reportstayclinical", http.MethodPost,
			"/api/v1/inpatient-stays/", stayBody,
			map[string]string{"Idempotency-Key": keyStay, "If-Match": `"none"`})
	}
	firstStay := stay()
	if firstStay.Code != http.StatusCreated ||
		!bytes.Contains(firstStay.Body.Bytes(), []byte(`"projection":"CLINICAL"`)) {
		t.Fatalf("initial clinical stay=%d %s", firstStay.Code, firstStay.Body.String())
	}
	baseline := reportStayEffects(t, p)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
		tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, baseA)
	for _, tc := range []struct {
		name  string
		call  func() *httptest.ResponseRecorder
		first *httptest.ResponseRecorder
	}{
		{"report", report, firstReport}, {"stay", stay, firstStay},
	} {
		denied := tc.call()
		if denied.Code != http.StatusForbidden ||
			denied.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(denied.Body.Bytes(), tc.first.Body.Bytes()) {
			t.Fatalf("%s CLINICAL base-scope revocation escaped: status=%d body=%s",
				tc.name, denied.Code, denied.Body.String())
		}
	}
	if got := reportStayEffects(t, p); got != baseline {
		t.Fatalf("clinical base-scope refusals changed effects %v -> %v", baseline, got)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=
		tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, baseA)
	for _, tc := range []struct {
		name  string
		call  func() *httptest.ResponseRecorder
		first *httptest.ResponseRecorder
	}{
		{"report", report, firstReport}, {"stay", stay, firstStay},
	} {
		restored := tc.call()
		if restored.Code != tc.first.Code ||
			!bytes.Equal(restored.Body.Bytes(), tc.first.Body.Bytes()) ||
			restored.Header().Get("ETag") != tc.first.Header().Get("ETag") ||
			restored.Header().Get("Idempotent-Replayed") != "true" {
			t.Fatalf("%s CLINICAL restoration changed bytes: status=%d body=%s",
				tc.name, restored.Code, restored.Body.String())
		}
	}
	var original string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body::text
		FROM system.idempotency_record WHERE tenant_id=$1 AND actor_id=$2
		AND command_code='medical_report.create' AND idempotency_key=$3`,
		p.tenant, p.actors["reportstayclinical"].id, keyReport).Scan(&original); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, field, value string
	}{
		{"kind", "kind", `"STAY"`},
		{"resource", "resourceId", `"` + uuid.NewString() + `"`},
		{"person", "personId", `"` + uuid.NewString() + `"`},
		{"provider", "providerOrganizationId", `"` + b.String() + `"`},
	} {
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=
			jsonb_set(response_body,ARRAY['clinical',$4],$5::jsonb)
			WHERE tenant_id=$1 AND actor_id=$2 AND command_code='medical_report.create'
			AND idempotency_key=$3`, p.tenant, p.actors["reportstayclinical"].id,
			keyReport, tc.field, tc.value)
		denied := report()
		if denied.Code != http.StatusForbidden ||
			denied.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(denied.Body.Bytes(), firstReport.Body.Bytes()) {
			t.Fatalf("forged report receipt %s disclosed stored bytes: status=%d body=%s",
				tc.name, denied.Code, denied.Body.String())
		}
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
			WHERE tenant_id=$1 AND actor_id=$2 AND command_code='medical_report.create'
			AND idempotency_key=$3`, p.tenant, p.actors["reportstayclinical"].id,
			keyReport, original)
	}
	if got := reportStayEffects(t, p); got != baseline {
		t.Fatalf("clinical metadata tampering changed effects %v -> %v", baseline, got)
	}
}
