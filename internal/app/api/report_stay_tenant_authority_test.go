package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A full TENANT grant is still bounded by its tenant. These rows have distinct
// people, enrollments and providers in the two real tenants; an ID or filter
// from the other tenant cannot turn the grant into a cross-tenant read or write.
func TestReportStayTenantAuthorityKeepsForeignResourcesHidden(t *testing.T) {
	p := newHF013nPilot(t)
	clock := func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }
	firstTenant := p.tenant
	first := hf013nSeedAdmission(t, p, clock)
	p.grant(firstTenant, p.actors["reader"].member, "REPORT_STAY_TENANT_BOUNDARY", []string{
		"health.case.read", "health.case.manage", "health.medical_report.manage", "health.medical_report.review",
	})
	firstReport, firstStay := seedTenantReportStay(t, p, first, "AAAAAAAA")
	p.tenant = p.other
	foreign := hf013nSeedAdmission(t, p, clock)
	foreignReport, foreignStay := seedTenantReportStay(t, p, foreign, "BBBBBBBB")
	p.tenant = firstTenant
	if foreign.person == first.person || foreign.enrollment == first.enrollment || foreign.provider == first.provider {
		t.Fatal("foreign fixture reused a person, enrollment or provider")
	}
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v1/medical-reports/" + firstReport.String(), http.StatusOK},
		{"/api/v1/medical-reports/" + foreignReport.String(), http.StatusNotFound},
		{"/api/v1/medical-reports/" + foreignReport.String() + "/usages", http.StatusNotFound},
		{"/api/v1/inpatient-stays/" + firstStay.String(), http.StatusOK},
		{"/api/v1/inpatient-stays/" + foreignStay.String(), http.StatusNotFound},
		{"/api/v1/inpatient-stays/" + foreignStay.String() + "/reconciliation", http.StatusNotFound},
	} {
		status, body, _ := p.request("reader", http.MethodGet, tc.path, nil, nil)
		if status != tc.want {
			t.Fatalf("GET %s: status=%d want=%d body=%v", tc.path, status, tc.want, body)
		}
	}
	for _, tc := range []struct {
		path string
	}{
		{"/api/v1/medical-reports/?personId=" + foreign.person.String()},
		{"/api/v1/medical-reports/?providerOrganizationId=" + foreign.provider.String()},
		{"/api/v1/inpatient-stays/?personId=" + foreign.person.String()},
		{"/api/v1/inpatient-stays/?providerOrganizationId=" + foreign.provider.String()},
	} {
		status, body, _ := p.request("reader", http.MethodGet, tc.path, nil, nil)
		if status != http.StatusOK || len(body["items"].([]any)) != 0 {
			t.Fatalf("foreign list filter %s: status=%d body=%v", tc.path, status, body)
		}
	}
	before := reportStayEffects(t, p)
	for _, tc := range []struct {
		path, key string
	}{
		{"/api/v1/medical-reports/" + foreignReport.String() + "/submit", "tenant-foreign-report-0001"},
		{"/api/v1/inpatient-stays/" + foreignStay.String() + "/discharge", "tenant-foreign-stay-0001"},
	} {
		status, body, _ := p.request("reader", http.MethodPost, tc.path, nil, map[string]string{
			"If-Match": `"1"`, "Idempotency-Key": tc.key,
		})
		if status != http.StatusNotFound {
			t.Fatalf("foreign command %s: status=%d body=%v", tc.path, status, body)
		}
	}
	if after := reportStayEffects(t, p); after != before {
		t.Fatalf("foreign commands changed first-tenant business effects: before=%+v after=%+v", before, after)
	}
	var reportStatus, stayStatus string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT status FROM health.medical_report WHERE tenant_id=$1 AND id=$2`,
		p.other, foreignReport).Scan(&reportStatus); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT status FROM health.inpatient_stay WHERE tenant_id=$1 AND id=$2`,
		p.other, foreignStay).Scan(&stayStatus); err != nil {
		t.Fatal(err)
	}
	if reportStatus != "DRAFT" || stayStatus != "DISCHARGED" {
		t.Fatalf("foreign rows changed: report=%s stay=%s", reportStatus, stayStatus)
	}
}

func seedTenantReportStay(t *testing.T, p *hf013nPilot, seed *hf013nAdmissionSeed,
	suffix string,
) (uuid.UUID, uuid.UUID) {
	t.Helper()
	reportID := uuid.New()
	p.h.AdminExec(`INSERT INTO health.medical_report
		(id,tenant_id,person_id,reference,root_report_id,report_type,
		 issuing_provider_organization_id,issued_at,valid_from,valid_to)
		VALUES($1,$2,$3,$4,$1,'STANDARD',$5,'2026-03-15','2026-03-15','2026-12-31')`,
		reportID, p.tenant, seed.person, "MR-20260315-"+suffix, seed.provider)
	caseID := uuid.MustParse(seed.newCase())
	var requestID, stayID uuid.UUID
	seed.scan(&requestID, `INSERT INTO service.service_request
		(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
		 provider_tenant_organization_id,service_date,channel)
		VALUES($1,$2,'PREAUTHORIZATION',$3,$4,$5,$6,'2026-03-15','BACKOFFICE') RETURNING id`,
		p.tenant, "SR-20260315-"+suffix, seed.person, seed.program, seed.enrollment, seed.provider)
	seed.scan(&stayID, `INSERT INTO health.inpatient_stay
		(tenant_id,case_id,provider_organization_id,admission_at,estimated_days,
		 expected_discharge_at,discharge_at,status,service_request_id,actual_days,released_days)
		VALUES($1,$2,$3,'2026-03-15T12:00:00Z',1,'2026-03-16T12:00:00Z',
		 '2026-03-16T12:00:00Z','DISCHARGED',$4,1,0) RETURNING id`,
		p.tenant, caseID, seed.provider, requestID)
	return reportID, stayID
}
