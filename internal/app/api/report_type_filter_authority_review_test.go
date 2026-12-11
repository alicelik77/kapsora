package api

import (
	"context"
	"encoding/base32"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func reportTypeReviewInsert(p *hf013nPilot, id, person uuid.UUID, provider, caseID *uuid.UUID,
	code string, created time.Time,
) {
	p.t.Helper()
	random := uuid.New()
	reference := "MR-20260315-" + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(random[:])[:8]
	p.h.AdminExec(`INSERT INTO health.medical_report
		(id,tenant_id,person_id,case_id,reference,root_report_id,report_type,
		 issuing_provider_organization_id,issued_at,valid_from,valid_to,created_at)
		VALUES($1,$2,$3,$4,$5,$1,$6,$7,'2026-03-15','2026-03-15',
		 '2026-12-31',$8)`, id, p.tenant, person, caseID, reference, code, provider, created)
}

func reportTypeReviewPage(t *testing.T, p *hf013nPilot, actor, query string,
	headers map[string]string,
) ([]string, string) {
	t.Helper()
	status, body, _ := p.request(actor, http.MethodGet, "/api/v1/medical-reports/?"+query, nil, headers)
	if status != http.StatusOK {
		t.Fatalf("report list status=%d code=%v", status, body["code"])
	}
	items, ok := body["items"].([]any)
	if !ok {
		t.Fatal("report list missing items")
	}
	ids := make([]string, 0, len(items))
	for _, raw := range items {
		row := raw.(map[string]any)
		if row["projection"] != "CLINICAL" || row["reportType"] == nil {
			t.Fatal("type-filtered result lacked its earned clinical projection")
		}
		ids = append(ids, row["id"].(string))
	}
	cursor, _ := body["nextCursor"].(string)
	return ids, cursor
}

func reportTypeReviewRole(p *hf013nPilot, actor, code, scope string, provider *uuid.UUID) {
	p.t.Helper()
	p.h.AdminExec(`INSERT INTO iam.access_grant
		(tenant_id,tenant_membership_id,role_id,scope_type,scope_id)
		SELECT $1,$2,id,$4,$5 FROM iam.role WHERE tenant_id=$1 AND code=$3`,
		p.tenant, p.actors[actor].member, code, scope, provider)
}

func reportTypeReviewSearchCount(t *testing.T, p *hf013nPilot, actor string, report uuid.UUID) int {
	t.Helper()
	var count int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.access_event
		WHERE tenant_id=$1 AND actor_id=$2 AND resource_type='MEDICAL_REPORT'
		AND resource_id=$3 AND access_type='SEARCH' AND outcome='SUCCESS'`,
		p.tenant, p.actors[actor].id, report).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

type reportTypeReviewEffects struct {
	reportStayEffectCounts
	reportVersions, usages, documentLinks, documentObjects, receipts int64
}

func reportTypeReviewEffectSnapshot(t *testing.T, p *hf013nPilot) reportTypeReviewEffects {
	t.Helper()
	count := func(query string) int64 {
		t.Helper()
		var n int64
		if err := p.h.Admin.QueryRow(context.Background(), query, p.tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	return reportTypeReviewEffects{
		reportStayEffectCounts: reportStayEffects(t, p),
		reportVersions: count(`SELECT COALESCE(sum(row_version),0) FROM health.medical_report
			WHERE tenant_id=$1`),
		usages:          count(`SELECT count(*) FROM health.medical_report_usage WHERE tenant_id=$1`),
		documentLinks:   count(`SELECT count(*) FROM document.link WHERE tenant_id=$1`),
		documentObjects: count(`SELECT count(*) FROM document.object WHERE tenant_id=$1`),
		receipts:        count(`SELECT count(*) FROM system.idempotency_record WHERE tenant_id=$1`),
	}
}

// A type-filtered list must contain only reports that this request would project
// clinically. In particular, the filter cannot identify financially projected rows.
func TestReportTypeFilterAuthoritySponsorAndSensitive(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id)
		SELECT $1,$2,id FROM iam.role WHERE tenant_id=$1 AND code='SPONSOR_HR'`,
		p.tenant, p.actors["reader"].member)
	standardID := uuid.New()
	p.h.AdminExec(`INSERT INTO health.medical_report
		(id,tenant_id,person_id,reference,root_report_id,report_type,
		 issuing_provider_organization_id,issued_at,valid_from,valid_to)
		VALUES($1,$2,$3,'MR-20260315-A2A2A2A2',$1,'ONCOLOGY',$4,
		 '2026-03-15','2026-03-15','2026-12-31')`,
		standardID, p.tenant, seed.person, seed.provider)
	path := "/api/v1/medical-reports/?personId=" + seed.person.String() +
		"&rootReportId=" + standardID.String()
	for candidateCase, candidate := range []string{"", "ONCOLOGY", "OTHER"} {
		status, body, _ := p.request("reader", http.MethodGet, path+"&reportType="+candidate,
			nil, nil)
		if status != http.StatusOK {
			t.Fatalf("sponsor list candidate case=%d status=%d", candidateCase, status)
		}
		items := body["items"].([]any)
		want := 0
		if candidate == "" {
			want = 1
		}
		if len(items) != want {
			t.Errorf("sponsor list candidate case=%d items=%d want=%d", candidateCase, len(items), want)
		}
		if candidate == "" && (items[0].(map[string]any)["projection"] != "FINANCIAL" ||
			items[0].(map[string]any)["reportType"] != nil) {
			t.Error("sponsor's unfiltered report lost its financial projection")
		}
	}

	caseID := uuid.MustParse(seed.newCaseFor(seed.provider))
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, caseID)
	sensitiveID := uuid.New()
	p.h.AdminExec(`INSERT INTO health.medical_report
		(id,tenant_id,person_id,case_id,reference,root_report_id,report_type,
		 issuing_provider_organization_id,issued_at,valid_from,valid_to)
		VALUES($1,$2,$3,$4,'MR-20260315-B2B2B2B2',$1,'SENSITIVE_CODE',$5,
		 '2026-03-15','2026-03-15','2026-12-31')`,
		sensitiveID, p.tenant, seed.person, caseID, seed.provider)
	clinical := p.grant(p.tenant, p.actors["reader"].member, "RTFA_CLINICAL",
		[]string{"health.clinical.read"})
	_ = clinical
	status, body, _ := p.request("reader", http.MethodGet,
		"/api/v1/medical-reports/?rootReportId="+sensitiveID.String()+"&reportType=SENSITIVE_CODE",
		nil, map[string]string{"X-Access-Purpose": "TREATMENT"})
	if status != http.StatusOK {
		t.Fatalf("sensitive row with no sensitive grant status=%d", status)
	}
	if items := body["items"].([]any); len(items) != 0 {
		t.Errorf("sensitive row with clinical but no sensitive grant: items=%d want=0", len(items))
	}
}

func TestReportTypeFilterAuthorityEstablishedRolesAndRequest(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Type filter provider B", "PROVIDER")
	caseID := uuid.MustParse(seed.newCaseFor(a))
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, caseID)
	now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	standardA, standardB, sensitiveA, noCase := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	reportTypeReviewInsert(p, standardA, seed.person, &a, nil, "ONCOLOGY", now)
	reportTypeReviewInsert(p, standardB, seed.person, &b, nil, "ONCOLOGY", now)
	reportTypeReviewInsert(p, sensitiveA, seed.person, &a, &caseID, "ONCOLOGY", now)
	reportTypeReviewInsert(p, noCase, seed.person, nil, nil, "ONCOLOGY", now)
	p.scopedConsumerActor("rtfprovider", a, b)
	reportTypeReviewRole(p, "rtfprovider", "PROVIDER_STAFF", "ORGANIZATION", &a)
	p.scopedConsumerActor("rtfreviewer", a, b)
	reportTypeReviewRole(p, "rtfreviewer", "MEDICAL_REVIEWER", "TENANT", nil)
	p.scopedConsumerActor("rtfmember", a, b)
	reportTypeReviewRole(p, "rtfmember", "MEMBER", "TENANT", nil)

	query := "personId=" + seed.person.String() + "&reportType=ONCOLOGY&limit=20"
	providerHeaders := map[string]string{"X-Kapsora-App": "provider"}
	providerIDs, cursor := reportTypeReviewPage(t, p, "rtfprovider", query, providerHeaders)
	if !reflect.DeepEqual(providerIDs, []string{standardA.String()}) || cursor != "" {
		t.Fatalf("provider filter selected rows outside own standard clinical authority: count=%d cursor=%t",
			len(providerIDs), cursor != "")
	}
	// The provider grant cannot supply clinical visibility in the backoffice app.
	// Give the same actor an independent tenant case-read grant there so a
	// filtered empty page proves clinical narrowing, not route denial.
	p.grant(p.tenant, p.actors["rtfprovider"].member, "RTF_BACKOFFICE_CASE_READ",
		[]string{"health.case.read"})
	appQuery := "rootReportId=" + standardA.String() + "&reportType=ONCOLOGY"
	status, unfilteredApp, _ := p.request("rtfprovider", http.MethodGet,
		"/api/v1/medical-reports/?rootReportId="+standardA.String(), nil, nil)
	if status != http.StatusOK || len(unfilteredApp["items"].([]any)) != 1 ||
		unfilteredApp["items"].([]any)[0].(map[string]any)["projection"] != "FINANCIAL" {
		t.Fatalf("backoffice case-read did not preserve one financial report: status=%d", status)
	}
	appIDs, cursor := reportTypeReviewPage(t, p, "rtfprovider", appQuery, nil)
	if len(appIDs) != 0 || cursor != "" {
		t.Fatalf("provider-app clinical grant selected %d rows in backoffice app", len(appIDs))
	}
	appIDs, cursor = reportTypeReviewPage(t, p, "rtfprovider", appQuery,
		map[string]string{"X-Kapsora-App": ""})
	if !reflect.DeepEqual(appIDs, []string{standardA.String()}) || cursor != "" {
		t.Fatalf("AppAny failed to combine eligible base and clinical grants: count=%d", len(appIDs))
	}
	reviewerIDs, cursor := reportTypeReviewPage(t, p, "rtfreviewer", query, nil)
	if len(reviewerIDs) != 3 || cursor != "" {
		t.Fatalf("reviewer without purpose should see three standard rows: count=%d cursor=%t",
			len(reviewerIDs), cursor != "")
	}
	for _, id := range []uuid.UUID{standardA, standardB, noCase} {
		found := false
		for _, got := range reviewerIDs {
			found = found || got == id.String()
		}
		if !found {
			t.Fatalf("reviewer lost eligible standard report")
		}
	}
	reviewerIDs, cursor = reportTypeReviewPage(t, p, "rtfreviewer", query,
		map[string]string{"X-Access-Purpose": "TREATMENT"})
	if len(reviewerIDs) != 4 || cursor != "" {
		t.Fatalf("reviewer with purpose should see sensitive report: count=%d cursor=%t",
			len(reviewerIDs), cursor != "")
	}
	status, unfilteredReviewer, _ := p.request("rtfreviewer", http.MethodGet,
		"/api/v1/medical-reports/?personId="+seed.person.String()+"&limit=20", nil,
		map[string]string{"X-Access-Purpose": "TREATMENT"})
	if status != http.StatusOK || len(unfilteredReviewer["items"].([]any)) != 4 {
		t.Fatalf("unfiltered reviewer list changed: status=%d", status)
	}
	for _, raw := range unfilteredReviewer["items"].([]any) {
		if raw.(map[string]any)["projection"] != "CLINICAL" {
			t.Fatal("unfiltered reviewer lost clinical projection")
		}
	}
	financial, cursor := reportTypeReviewPage(t, p, "rtfreviewer", query,
		map[string]string{"X-Access-Projection": "FINANCIAL", "X-Access-Purpose": "TREATMENT"})
	if len(financial) != 0 || cursor != "" {
		t.Fatalf("FinancialOnly type filter returned %d rows", len(financial))
	}
	status, body, _ := p.request("rtfmember", http.MethodGet,
		"/api/v1/medical-reports/?"+query, nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("standard MEMBER gained report list: status=%d code=%v", status, body["code"])
	}
	for _, tc := range []struct {
		headers map[string]string
		want    int
	}{
		{map[string]string{"X-Access-Purpose": "UNKNOWN_PURPOSE"}, http.StatusUnprocessableEntity},
		{map[string]string{"X-Access-Projection": "CLINICAL"}, http.StatusBadRequest},
	} {
		status, body, _ := p.request("rtfreviewer", http.MethodGet,
			"/api/v1/medical-reports/?rootReportId="+uuid.NewString()+"&reportType=UNKNOWN",
			nil, tc.headers)
		if status != tc.want {
			t.Fatalf("invalid access header depended on hidden candidate: status=%d want=%d code=%v",
				status, tc.want, body["code"])
		}
	}
	status, body, _ = p.request("rtfreviewer", http.MethodGet,
		"/api/v1/medical-reports/"+sensitiveA.String(), nil, nil)
	if status != http.StatusPreconditionRequired || body["code"] != "ACCESS_PURPOSE_REQUIRED" {
		t.Fatalf("single sensitive read changed: status=%d code=%v", status, body["code"])
	}
	p.grant(p.other, p.actors["otherReader"].member, "RTF_OTHER_TENANT_READ",
		[]string{"health.case.read", "health.clinical.read"})
	status, body, _ = p.request("otherReader", http.MethodGet,
		"/api/v1/medical-reports/?rootReportId="+standardA.String()+"&reportType=ONCOLOGY",
		nil, map[string]string{"X-Tenant-ID": p.other.String()})
	if status != http.StatusOK || len(body["items"].([]any)) != 0 {
		t.Fatalf("other tenant selected known report: status=%d", status)
	}
}

func TestReportTypeFilterAuthorityHiddenRowsAndPaging(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Type paging provider B", "PROVIDER")
	p.scopedConsumerActor("rtfpage", a, b, "health.case.read")
	clinicalA := clinicalReviewGrant(p, "rtfpage", "RTF_PAGE_CLINICAL_A", "health.clinical.read", a)
	_ = clinicalA
	clinicalReviewGrant(p, "rtfpage", "RTF_PAGE_SENSITIVE_B", "health.sensitive.read", b)
	caseID := uuid.MustParse(seed.newCaseFor(a))
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, caseID)
	when := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	e1 := uuid.MustParse("00000000-0000-4000-8000-000000000009")
	h1 := uuid.MustParse("00000000-0000-4000-8000-000000000008")
	e2 := uuid.MustParse("00000000-0000-4000-8000-000000000007")
	h2 := uuid.MustParse("00000000-0000-4000-8000-000000000006")
	e3 := uuid.MustParse("00000000-0000-4000-8000-000000000005")
	reportTypeReviewInsert(p, e1, seed.person, &a, nil, "ONCOLOGY", when)
	reportTypeReviewInsert(p, h1, seed.person, &b, nil, "ONCOLOGY", when)
	reportTypeReviewInsert(p, e2, seed.person, &a, nil, "ONCOLOGY", when)
	reportTypeReviewInsert(p, h2, seed.person, &a, &caseID, "ONCOLOGY", when)
	reportTypeReviewInsert(p, e3, seed.person, &a, nil, "ONCOLOGY", when)
	query := "personId=" + seed.person.String() + "&reportType=ONCOLOGY&limit=1"
	traverse := func() []string {
		t.Helper()
		var signature []string
		cursor := ""
		for page := 0; page < 5; page++ {
			q := query
			if cursor != "" {
				q += "&cursor=" + url.QueryEscape(cursor)
			}
			ids, next := reportTypeReviewPage(t, p, "rtfpage", q,
				map[string]string{"X-Kapsora-App": "provider"})
			if len(ids) != 1 {
				t.Fatalf("page %d contained %d items, want 1", page, len(ids))
			}
			signature = append(signature, ids[0]+"/"+next)
			if next == "" {
				return signature
			}
			cursor = next
		}
		t.Fatal("keyset traversal did not finish")
		return nil
	}
	before := reportTypeReviewEffectSnapshot(t, p)
	baseline := traverse()
	if len(baseline) != 3 || baseline[0][:36] != e1.String() ||
		baseline[1][:36] != e2.String() || baseline[2][:36] != e3.String() {
		t.Fatalf("clinical keyset traversal selected %d wrong rows", len(baseline))
	}
	for _, id := range []uuid.UUID{e1, e2, e3} {
		if n := reportTypeReviewSearchCount(t, p, "rtfpage", id); n != 1 {
			t.Fatalf("returned report SEARCH count=%d want=1", n)
		}
	}
	for _, id := range []uuid.UUID{h1, h2} {
		if n := reportTypeReviewSearchCount(t, p, "rtfpage", id); n != 0 {
			t.Fatalf("excluded/lookahead report SEARCH count=%d want=0", n)
		}
	}
	if ids, cursor := reportTypeReviewPage(t, p, "rtfpage",
		"rootReportId="+h1.String()+"&personId="+seed.person.String()+
			"&reportType=ONCOLOGY&limit=1", map[string]string{"X-Kapsora-App": "provider"}); len(ids) != 0 || cursor != "" {
		t.Fatalf("hidden matching root selected %d rows", len(ids))
	}
	for _, narrowed := range []string{
		"caseId=" + caseID.String() + "&status=DRAFT&validOn=2026-03-15",
		"providerOrganizationId=" + b.String(),
	} {
		ids, cursor := reportTypeReviewPage(t, p, "rtfpage",
			"personId="+seed.person.String()+"&reportType=ONCOLOGY&"+narrowed,
			map[string]string{"X-Kapsora-App": "provider", "X-Access-Purpose": "TREATMENT"})
		if len(ids) != 0 || cursor != "" {
			t.Fatalf("narrowing filter selected %d hidden rows", len(ids))
		}
	}
	if ids, cursor := reportTypeReviewPage(t, p, "rtfpage", query,
		map[string]string{"X-Kapsora-App": "provider", "X-Access-Projection": "FINANCIAL"}); len(ids) != 0 || cursor != "" {
		t.Fatalf("FinancialOnly matching filter selected %d rows", len(ids))
	}
	afterFirst := reportTypeReviewEffectSnapshot(t, p)
	if afterFirst.successfulAccess != before.successfulAccess+3 {
		t.Fatalf("first traversal SEARCH events count=%d want=3",
			afterFirst.successfulAccess-before.successfulAccess)
	}
	afterFirst.successfulAccess = before.successfulAccess
	if afterFirst != before {
		t.Fatal("first traversal changed report, usage, document, receipt or business state")
	}
	p.h.AdminExec(`UPDATE health.medical_report SET report_type='OTHER' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, h1)
	beforeSecond := reportTypeReviewEffectSnapshot(t, p)
	changed := traverse()
	if !reflect.DeepEqual(baseline, changed) {
		t.Fatal("hidden provider row's type changed visible IDs, order or cursor")
	}
	afterSecond := reportTypeReviewEffectSnapshot(t, p)
	if afterSecond.successfulAccess != beforeSecond.successfulAccess+3 {
		t.Fatalf("second traversal SEARCH events count=%d want=3",
			afterSecond.successfulAccess-beforeSecond.successfulAccess)
	}
	afterSecond.successfulAccess = beforeSecond.successfulAccess
	if afterSecond != beforeSecond {
		t.Fatal("second traversal changed report, usage, document, receipt or business state")
	}
	p.h.AdminExec(`UPDATE health.medical_report SET report_type='OTHER' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, h2)
	beforeThird := reportTypeReviewEffectSnapshot(t, p)
	changedSensitive := traverse()
	if !reflect.DeepEqual(baseline, changedSensitive) {
		t.Fatal("hidden sensitive row's type changed visible IDs, order or cursor")
	}
	for _, id := range []uuid.UUID{h1, h2} {
		if n := reportTypeReviewSearchCount(t, p, "rtfpage", id); n != 0 {
			t.Fatalf("excluded report SEARCH count after type change=%d want=0", n)
		}
	}
	for candidateCase, candidate := range []string{"UNKNOWN", "OTHER"} {
		ids, cursor := reportTypeReviewPage(t, p, "rtfpage",
			fmt.Sprintf("rootReportId=%s&personId=%s&reportType=%s&limit=1",
				h1, seed.person, candidate), map[string]string{"X-Kapsora-App": "provider"})
		if len(ids) != 0 || cursor != "" {
			t.Fatalf("hidden root/type probe case=%d returned %d items", candidateCase, len(ids))
		}
	}
	ids, cursor := reportTypeReviewPage(t, p, "rtfpage", query,
		map[string]string{"X-Kapsora-App": "provider", "X-Access-Projection": "FINANCIAL"})
	if len(ids) != 0 || cursor != "" {
		t.Fatalf("FinancialOnly selected %d clinical-filter rows", len(ids))
	}
	after := reportTypeReviewEffectSnapshot(t, p)
	if after.successfulAccess != beforeThird.successfulAccess+3 {
		t.Fatalf("third traversal SEARCH events count=%d want=3",
			after.successfulAccess-beforeThird.successfulAccess)
	}
	after.successfulAccess = beforeThird.successfulAccess
	if after != beforeThird {
		t.Fatal("third traversal changed report, usage, document, receipt or business state")
	}
}
