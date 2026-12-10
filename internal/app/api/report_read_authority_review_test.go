package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
	reportapp "github.com/celikbros/kapsora/internal/report/application"
	reportpg "github.com/celikbros/kapsora/internal/report/infrastructure/postgres"
)

func reportReadSameInstant(value any, want time.Time) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	got, err := time.Parse(time.RFC3339Nano, text)
	return err == nil && got.Equal(want)
}

func reportReadMixedActor(t *testing.T, p *hf013nPilot, name string, a, b uuid.UUID) {
	t.Helper()
	_, readRole := p.scopedConsumerActor(name, a, b, "report.read")
	var unrelatedRole uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,$2,$2) RETURNING id`, p.tenant,
		"REPORT_READ_UNRELATED_"+strings.ToUpper(name)).Scan(&unrelatedRole); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		VALUES($1,$2,'report.export')`, p.tenant, unrelatedRole)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2
		AND tenant_membership_id=$3 AND role_id=$4 AND scope_type='ORGANIZATION' AND scope_id=$5`,
		unrelatedRole, p.tenant, p.actors[name].member, readRole, b)
}

// RED: report.read has A, but flattened scopes include B through report.export.
func TestReportReadAuthorityNamedStatementUsesReadGrant(t *testing.T) {
	p := reportAuthorityPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Read statement A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Read statement B", "PROVIDER")
	reportReadMixedActor(t, p, "readstatement", a, b)
	base := "/api/v1/providers/"
	query := "/statement?periodFrom=2026-03-01&periodTo=2026-03-31"
	head := map[string]string{"X-Kapsora-App": "provider"}
	if status, body, _ := p.request("readstatement", http.MethodGet, base+a.String()+query, nil, head); status != http.StatusOK || body["providerOrganizationId"] != a.String() {
		t.Fatalf("allowed A statement: status=%d body=%v", status, body)
	}
	var before int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND actor_id=$2 AND action_code='report.statement.read' AND outcome='SUCCESS'`,
		p.tenant, p.actors["readstatement"].id).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if status, body, _ := p.request("readstatement", http.MethodGet, base+b.String()+query, nil, head); status != http.StatusForbidden || body["code"] != "REPORT_PROVIDER_SCOPE" {
		t.Fatalf("B statement borrowed report.export scope: status=%d body=%v", status, body)
	}
	var after int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND actor_id=$2 AND action_code='report.statement.read' AND outcome='SUCCESS'`,
		p.tenant, p.actors["readstatement"].id).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("denied B statement wrote success audit: before=%d after=%d", before, after)
	}
}

func reportReadSeedInvoice(t *testing.T, p *hf013nPilot, provider uuid.UUID,
	number, payable string,
) {
	t.Helper()
	p.h.AdminExec(`INSERT INTO billing.invoice
		(tenant_id,provider_organization_id,invoice_number,invoice_date,fiscal_year,
		 provider_tax_id_hash,line_extension_amount,tax_amount,payable_amount,status,submitted_at)
		VALUES($1,$2,$3,'2026-03-15',2026,sha256($3::text::bytea),
		       $4::numeric,0,$4::numeric,'SUBMITTED',clock_timestamp())`,
		p.tenant, provider, number, payable)
}

func reportReadSeedDecidedBatch(t *testing.T, p *hf013nPilot, provider uuid.UUID,
	reference, submitted, approved, cut string,
) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.batch
		(tenant_id,reference,provider_organization_id,period_from,period_to,status,
		 submitted_at,submitted_by,decided_at,decided_by,invoice_count,submitted_total,
		 approved_total,cut_total)
		VALUES($1,$2,$3,'2026-03-01','2026-03-31','DECIDED',
		       '2026-03-15T12:00:00Z',$4,'2026-03-16T12:00:00Z',$4,1,
		       $5::numeric,$6::numeric,$7::numeric) RETURNING id`,
		p.tenant, reference, provider, p.actors["maker"].id,
		submitted, approved, cut).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func reportReadSeedSettlement(t *testing.T, p *hf013nPilot, provider, batch uuid.UUID,
	reference, payable, paid string,
) {
	t.Helper()
	var id uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `WITH created AS (
		INSERT INTO billing.settlement
		(tenant_id,reference,batch_id,provider_organization_id,currency_code,
		 approved_amount,withheld_amount,payable_amount,paid_amount,due_date,
		 settlement_method,status,approved_by,approved_at)
		VALUES($1,$2,$3,$4,'TRY',$5::numeric,0,$5::numeric,$6::numeric,
		       '2026-03-20','BANK_TRANSFER','PARTIALLY_PAID',$7,clock_timestamp())
		RETURNING id,tenant_id,provider_organization_id
	), paid_record AS (
		INSERT INTO billing.payment_record
		(tenant_id,settlement_id,provider_organization_id,external_reference,
		 amount,currency_code,paid_at,source,status)
		SELECT tenant_id,id,provider_organization_id,'EFT-REPORT-READ',
		       $6::numeric,'TRY',clock_timestamp(),'MANUAL','RECORDED'
		FROM created WHERE $6::numeric > 0 RETURNING settlement_id
	)
	SELECT id FROM created`, p.tenant, reference, batch, provider,
		payable, paid, p.actors["maker"].id).Scan(&id); err != nil {
		t.Fatal(err)
	}
}

func TestReportReadAuthorityStatementExactFigures(t *testing.T) {
	p := reportAuthorityPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Statement money A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Statement money B", "PROVIDER")
	reportReadMixedActor(t, p, "readmoney", a, b)
	reportReadSeedInvoice(t, p, a, "RPT-A-001", "100.25")
	reportReadSeedInvoice(t, p, b, "RPT-B-001", "900")
	aBatch := reportReadSeedDecidedBatch(t, p, a, "IC-202603-AAAAAAAA", "100.25", "80", "20.25")
	reportReadSeedDecidedBatch(t, p, b, "IC-202603-BBBBBBBB", "900", "900", "0")
	reportReadSeedSettlement(t, p, a, aBatch, "ST-202603-AAAAAAAA", "80", "20")
	path := "/api/v1/providers/" + a.String() +
		"/statement?periodFrom=2026-03-01&periodTo=2026-03-31"
	status, body, _ := p.request("readmoney", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK {
		t.Fatalf("A statement: status=%d body=%v", status, body)
	}
	totals := body["totals"].(map[string]any)
	for field, want := range map[string]any{
		"invoicedTotal": "100.25", "approvedTotal": "80", "cutTotal": "20.25",
		"settledTotal": "80", "paidTotal": "20", "openBalance": "60",
		"invoiceCount": float64(1), "settlementCount": float64(1),
	} {
		if totals[field] != want {
			t.Fatalf("A statement %s=%v, want %v (totals=%v)", field, totals[field], want, totals)
		}
	}
	if len(body["invoices"].([]any)) != 1 || len(body["settlements"].([]any)) != 1 {
		t.Fatalf("A statement detail rows: %v", body)
	}
}

func TestReportReadAuthorityAppSelectionAndUnsupportedScope(t *testing.T) {
	p := reportAuthorityPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "App-scoped A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "App-scoped B", "PROVIDER")
	_, providerRole := p.scopedConsumerActor("readapps", a, b, "report.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["readapps"].member, providerRole, b)
	var person uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO party.person
		(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Read','Member','read member') RETURNING id`, p.tenant).Scan(&person); err != nil {
		t.Fatal(err)
	}
	personGrant := p.grant(p.tenant, p.actors["readapps"].member,
		"REPORT_READ_PERSON_UNSUPPORTED", []string{"report.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE id=$2`,
		person, personGrant)
	programGrant := p.grant(p.tenant, p.actors["readapps"].member,
		"REPORT_READ_PROGRAM_UNSUPPORTED", []string{"report.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PROGRAM',scope_id=$1 WHERE id=$2`,
		uuid.New(), programGrant)
	path := "/api/v1/providers/" + a.String() +
		"/statement?periodFrom=2026-03-01&periodTo=2026-03-31"
	for _, tc := range []struct {
		app  string
		want int
	}{
		{"provider", http.StatusOK},
		{"member", http.StatusForbidden},
		{"backoffice", http.StatusForbidden},
	} {
		status, body, _ := p.request("readapps", http.MethodGet, path, nil,
			map[string]string{"X-Kapsora-App": tc.app})
		if status != tc.want {
			t.Fatalf("app %s borrowed another app/scope: status=%d want=%d body=%v",
				tc.app, status, tc.want, body)
		}
	}
}

func reportReadSeedRun(t *testing.T, p *hf013nPilot, provider *uuid.UUID, runNo int,
	created time.Time, privateDifference bool,
) uuid.UUID {
	t.Helper()
	scope := "TENANT"
	var providerArg any
	if provider != nil {
		scope = "PROVIDER"
		providerArg = *provider
	}
	status := "BALANCED"
	settled, paid, open, difference, count := 0, 0, 0, 0, 0
	differences := `[]`
	if privateDifference {
		status = "DIFFERENCES"
		settled, paid, open, difference, count = 100, 90, 10, 10, 1
		differences = `[{"reference":"B-PRIVATE","dueDate":"2026-03-05","status":"PARTIALLY_PAID","expected":"100","actual":"90","difference":"10","kind":"UNDERPAID"}]`
	}
	var id uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.reconciliation_run
		(tenant_id,scope,provider_organization_id,period_from,period_to,run_no,status,
		 settled_total,paid_total,open_total,difference,difference_count,differences,created_at)
		VALUES($1,$2,$3,'2026-03-01','2026-03-31',$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12)
		RETURNING id`, p.tenant, scope, providerArg, runNo, status,
		settled, paid, open, difference, count, differences, created).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// The authorized set is chosen before keyset pagination and before differences
// are decoded into the public response.
func TestReportReadAuthorityReconciliationDetailAndPagination(t *testing.T) {
	p := reportAuthorityPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Read runs A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Read runs B", "PROVIDER")
	reportReadMixedActor(t, p, "readruns", a, b)
	baseTime := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	aOld := reportReadSeedRun(t, p, &a, 1, baseTime, false)
	bRun := reportReadSeedRun(t, p, &b, 1, baseTime.Add(time.Minute), true)
	tenantRun := reportReadSeedRun(t, p, nil, 1, baseTime.Add(2*time.Minute), false)
	aNew := reportReadSeedRun(t, p, &a, 2, baseTime.Add(3*time.Minute), false)
	otherProvider := p.h.CreateTenantOrganization(p.other, "Other tenant read run", "PROVIDER")
	var otherRun uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.reconciliation_run
		(tenant_id,scope,provider_organization_id,period_from,period_to,run_no,status)
		VALUES($1,'PROVIDER',$2,'2026-03-01','2026-03-31',1,'BALANCED') RETURNING id`,
		p.other, otherProvider).Scan(&otherRun); err != nil {
		t.Fatal(err)
	}
	p.grant(p.other, p.actors["otherReader"].member, "REPORT_READ_OTHER_TENANT_RUNS", []string{"report.read"})
	var beforeRuns, beforeExports, beforeOutbox int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM billing.reconciliation_run WHERE tenant_id=$1),
		(SELECT count(*) FROM report.export WHERE tenant_id=$1),
		(SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1)`, p.tenant).
		Scan(&beforeRuns, &beforeExports, &beforeOutbox); err != nil {
		t.Fatal(err)
	}
	head := map[string]string{"X-Kapsora-App": "provider"}
	base := "/api/v1/reconciliation-runs/"
	for _, id := range []uuid.UUID{bRun, tenantRun, otherRun} {
		if status, body, _ := p.request("readruns", http.MethodGet, base+id.String(), nil, head); status != http.StatusNotFound {
			t.Fatalf("foreign or tenant run detail exposed: id=%s status=%d body=%v", id, status, body)
		}
	}
	if status, body, _ := p.request("readruns", http.MethodGet, base+aOld.String(), nil, head); status != http.StatusOK || body["id"] != aOld.String() {
		t.Fatalf("allowed A run detail: status=%d body=%v", status, body)
	}
	cursor := ""
	var seen []string
	for page := 0; page < 3; page++ {
		path := base + "?limit=1"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		status, body, _ := p.request("readruns", http.MethodGet, path, nil, head)
		if status != http.StatusOK {
			t.Fatalf("list page %d: status=%d body=%v", page, status, body)
		}
		for _, raw := range body["items"].([]any) {
			seen = append(seen, raw.(map[string]any)["id"].(string))
		}
		cursor, _ = body["nextCursor"].(string)
		if cursor == "" {
			break
		}
	}
	if len(seen) != 2 || seen[0] != aNew.String() || seen[1] != aOld.String() {
		t.Fatalf("A-only pages leaked or skipped runs: %v", seen)
	}
	if status, body, _ := p.request("readruns", http.MethodGet, base+"?scope=TENANT", nil, head); status != http.StatusOK || len(body["items"].([]any)) != 0 {
		t.Fatalf("TENANT filter widened A-only report.read: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("readruns", http.MethodGet,
		base+"?providerOrganizationId="+b.String(), nil, head); status != http.StatusForbidden || body["code"] != "REPORT_PROVIDER_SCOPE" {
		t.Fatalf("B filter widened A-only report.read: status=%d body=%v", status, body)
	}
	p.grant(p.tenant, p.actors["readruns"].member, "REPORT_EXPORT_TENANT_UNRELATED", []string{"report.export"})
	anyApp := map[string]string{"X-Kapsora-App": ""}
	if status, body, _ := p.request("readruns", http.MethodGet, base+tenantRun.String(), nil, anyApp); status != http.StatusNotFound {
		t.Fatalf("unrelated tenant grant widened report.read: status=%d body=%v", status, body)
	}
	p.grant(p.tenant, p.actors["readruns"].member, "REPORT_READ_TENANT_MIXED", []string{"report.read"})
	for _, id := range []uuid.UUID{bRun, tenantRun} {
		if status, body, _ := p.request("readruns", http.MethodGet, base+id.String(), nil, anyApp); status != http.StatusOK || body["id"] != id.String() {
			t.Fatalf("genuine report.read tenant grant narrowed by mixed org scopes: id=%s status=%d body=%v", id, status, body)
		}
	}
	if status, body, _ := p.request("readruns", http.MethodGet, base+"?limit=10", nil, anyApp); status != http.StatusOK || len(body["items"].([]any)) != 4 {
		t.Fatalf("mixed genuine tenant report.read list omitted providers or tenant run: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("readruns", http.MethodGet, base+tenantRun.String(), nil, head); status != http.StatusNotFound {
		t.Fatalf("provider app borrowed backoffice tenant report.read: status=%d body=%v", status, body)
	}
	p.grant(p.tenant, p.actors["maker"].member, "REPORT_READ_TENANT_RUNS", []string{"report.read"})
	status, body, _ := p.request("maker", http.MethodGet, base+bRun.String(), nil,
		map[string]string{"X-Kapsora-App": "backoffice"})
	if status != http.StatusOK || body["differences"].([]any)[0].(map[string]any)["reference"] != "B-PRIVATE" {
		t.Fatalf("tenant report.read lost B run differences: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("maker", http.MethodGet, base+tenantRun.String(), nil,
		map[string]string{"X-Kapsora-App": "backoffice"}); status != http.StatusOK || body["scope"] != "TENANT" {
		t.Fatalf("tenant report.read lost tenant run: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("otherReader", http.MethodGet, base+otherRun.String(), nil,
		map[string]string{"X-Tenant-ID": p.other.String(), "X-Kapsora-App": "backoffice"}); status != http.StatusOK || body["id"] != otherRun.String() {
		t.Fatalf("other tenant report.read lost own run: status=%d body=%v", status, body)
	}
	var afterRuns, afterExports, afterOutbox int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM billing.reconciliation_run WHERE tenant_id=$1),
		(SELECT count(*) FROM report.export WHERE tenant_id=$1),
		(SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1)`, p.tenant).
		Scan(&afterRuns, &afterExports, &afterOutbox); err != nil {
		t.Fatal(err)
	}
	if beforeRuns != afterRuns || beforeExports != afterExports || beforeOutbox != afterOutbox {
		t.Fatalf("read mutated run/export/outbox counts: before=%d/%d/%d after=%d/%d/%d",
			beforeRuns, beforeExports, beforeOutbox, afterRuns, afterExports, afterOutbox)
	}
}

func reportReadSeedSubmittedBatch(t *testing.T, p *hf013nPilot, provider uuid.UUID,
	reference string, submitted time.Time, amount string,
) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.batch
		(tenant_id,reference,provider_organization_id,period_from,period_to,status,
		 submitted_at,submitted_by,invoice_count,submitted_total)
		VALUES($1,$2,$3,'2026-03-01','2026-03-31','SUBMITTED',$4,$5,1,$6::numeric)
		RETURNING id`, p.tenant, reference, provider, submitted, p.actors["maker"].id,
		amount).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func reportReadSeedReviewItem(t *testing.T, p *hf013nPilot, queue, aggregate uuid.UUID,
	due time.Time,
) {
	t.Helper()
	p.h.AdminExec(`INSERT INTO workflow.work_item
		(tenant_id,queue_id,aggregate_type,aggregate_id,title,due_at,sla_minutes_snapshot,status)
		VALUES($1,$2,'BATCH',$3,'Review batch',$4,1440,'OPEN')`,
		p.tenant, queue, aggregate, due)
}

func reportReadSeedDashboardClaim(t *testing.T, p *hf013nPilot, s *hf013nAdmissionSeed,
	provider uuid.UUID, approved string, created time.Time,
) {
	t.Helper()
	var definition, claim, version, line uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM catalog.service_definition
		WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant).Scan(&definition); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO claim.claim
		(tenant_id,reference,person_id,program_id,enrollment_id,
		 provider_organization_id,status,service_date_from,service_date_to,created_at)
		VALUES($1,$2,$3,$4,$5,$6,'PENDING_FINANCIAL','2026-03-15','2026-03-15',$7)
		RETURNING id`, p.tenant, "CLM"+strings.ToUpper(uuid.NewString()[:8]),
		s.person, s.program, s.enrollment, provider, created).Scan(&claim); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO claim.claim_version
		(tenant_id,claim_id,version_no,status,submitted_at,submitted_by,created_by)
		VALUES($1,$2,1,'SUBMITTED',clock_timestamp(),$3,$3) RETURNING id`,
		p.tenant, claim, p.actors["maker"].id).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO claim.claim_line
		(tenant_id,version_id,line_no,service_definition_id,unit_type,quantity,
		 unit_amount,line_amount,currency_code,description)
		VALUES($1,$2,1,$3,'COUNT',1,$4::numeric,$4::numeric,'TRY','Report test')
		RETURNING id`, p.tenant, version, definition, approved).Scan(&line); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO claim.line_decision
		(tenant_id,line_id,decided_in_version_no,decision,approved_quantity,
		 approved_amount,payer_amount,member_amount,reason_code,decided_by,stage)
		VALUES($1,$2,1,'APPROVED',1,$3::numeric,$3::numeric,0,
		       'CONTRACT_PRICE',$4,'FINANCIAL')`,
		p.tenant, line, approved, p.actors["maker"].id)
}

// Batch-count authority and batch-SLA authority must agree on the underlying
// provider; a review-queue item with an arbitrary BATCH UUID is not owned by A.
func TestReportReadAuthorityDashboardBatchSLAAndOverallVisibility(t *testing.T) {
	p := newHF013nPilot(t)
	s := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	reportReadInstallReports(t, p)
	a := s.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Dashboard B", "PROVIDER")
	_, role := p.scopedConsumerActor("readboard", a, b, "report.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["readboard"].member, role, b)
	now := time.Now().UTC().Truncate(time.Second)
	var queue uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO workflow.work_queue
		(tenant_id,code,name,domain_code,sla_minutes)
		VALUES($1,'BATCH_REVIEW','Batch review','GENERIC',1440) RETURNING id`,
		p.tenant).Scan(&queue); err != nil {
		t.Fatal(err)
	}
	bBatch := reportReadSeedSubmittedBatch(t, p, b, "IC-202603-BBBBBBBB", now.Add(-3*time.Hour), "900")
	reportReadSeedDashboardClaim(t, p, s, a, "100.25", now.Add(-24*time.Hour))
	reportReadSeedDashboardClaim(t, p, s, b, "900", now.Add(-48*time.Hour))
	aDecided := reportReadSeedDecidedBatch(t, p, a, "IC-202603-CCCCCCCC", "80", "80", "0")
	bDecided := reportReadSeedDecidedBatch(t, p, b, "IC-202603-DDDDDDDD", "900", "900", "0")
	reportReadSeedSettlement(t, p, a, aDecided, "ST-202603-AAAAAAAA", "80", "20")
	reportReadSeedSettlement(t, p, b, bDecided, "ST-202603-BBBBBBBB", "900", "100")
	foreignDue := now.Add(-4 * time.Hour)
	orphanDue := now.Add(-5 * time.Hour)
	reportReadSeedReviewItem(t, p, queue, bBatch, foreignDue)
	reportReadSeedReviewItem(t, p, queue, uuid.New(), orphanDue)
	head := map[string]string{"X-Kapsora-App": "provider"}
	path := "/api/v1/operations/dashboard"
	status, body, _ := p.request("readboard", http.MethodGet, path, nil, head)
	if status != http.StatusOK {
		t.Fatalf("provider dashboard: status=%d body=%v", status, body)
	}
	batch := body["batchesAwaitingReview"].(map[string]any)
	if batch["batchCount"] != float64(0) || batch["submittedTotal"] != "0" ||
		batch["oldestSubmittedAt"] != nil || batch["oldestSlaDueAt"] != nil {
		t.Fatalf("empty authorized batch set revealed B or orphan SLA: %v", batch)
	}
	work := body["workItemsPastSla"].(map[string]any)
	if work["itemCount"] != float64(0) || work["oldestDueAt"] != nil {
		t.Fatalf("provider dashboard exposed tenant-wide overall SLA: %v", work)
	}
	claims := body["claimsByStatus"].([]any)
	if len(claims) != 1 || claims[0].(map[string]any)["claimCount"] != float64(1) ||
		claims[0].(map[string]any)["approvedTotal"] != "100.25" {
		t.Fatalf("provider dashboard claim figures include B: %v", claims)
	}
	aging := body["claimAging"].([]any)
	for _, raw := range aging {
		figure := raw.(map[string]any)
		if figure["bucket"] == "D2_7" && figure["claimCount"] != float64(0) {
			t.Fatalf("provider dashboard aging included B claim: %v", aging)
		}
	}
	settlements := body["settlements"].(map[string]any)
	if settlements["overdueCount"] != float64(1) || settlements["overdueTotal"] != "60" {
		t.Fatalf("provider dashboard settlement figures include B: %v", settlements)
	}
	aBatch := reportReadSeedSubmittedBatch(t, p, a, "IC-202603-AAAAAAAA", now.Add(-2*time.Hour), "100.25")
	aDue := now.Add(-time.Hour)
	reportReadSeedReviewItem(t, p, queue, aBatch, aDue)
	status, body, _ = p.request("readboard", http.MethodGet, path, nil, head)
	if status != http.StatusOK {
		t.Fatalf("provider dashboard with A batch: status=%d body=%v", status, body)
	}
	batch = body["batchesAwaitingReview"].(map[string]any)
	if batch["batchCount"] != float64(1) || batch["submittedTotal"] != "100.25" ||
		!reportReadSameInstant(batch["oldestSubmittedAt"], now.Add(-2*time.Hour)) ||
		!reportReadSameInstant(batch["oldestSlaDueAt"], aDue) {
		t.Fatalf("provider batch projection or SLA leaked B/orphan: %v", batch)
	}
	p.grant(p.tenant, p.actors["maker"].member, "REPORT_READ_TENANT_DASH", []string{"report.read"})
	status, body, _ = p.request("maker", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "backoffice"})
	if status != http.StatusOK {
		t.Fatalf("report-only tenant dashboard: status=%d body=%v", status, body)
	}
	batch = body["batchesAwaitingReview"].(map[string]any)
	if batch["batchCount"] != float64(2) || batch["submittedTotal"] != "1000.25" ||
		!reportReadSameInstant(batch["oldestSubmittedAt"], now.Add(-3*time.Hour)) ||
		!reportReadSameInstant(batch["oldestSlaDueAt"], orphanDue) {
		t.Fatalf("tenant batch projection changed established review-queue meaning: %v", batch)
	}
	work = body["workItemsPastSla"].(map[string]any)
	if work["itemCount"] != float64(3) || !reportReadSameInstant(work["oldestDueAt"], orphanDue) {
		t.Fatalf("tenant overall SLA projection changed: %v", work)
	}
	claims = body["claimsByStatus"].([]any)
	if len(claims) != 1 || claims[0].(map[string]any)["claimCount"] != float64(2) ||
		claims[0].(map[string]any)["approvedTotal"] != "1000.25" {
		t.Fatalf("tenant dashboard lost claim figures: %v", claims)
	}
	aging = body["claimAging"].([]any)
	var olderCount float64
	for _, raw := range aging {
		figure := raw.(map[string]any)
		if figure["bucket"] == "D2_7" {
			olderCount = figure["claimCount"].(float64)
		}
	}
	if olderCount != 1 {
		t.Fatalf("tenant dashboard lost B aging claim: %v", aging)
	}
	settlements = body["settlements"].(map[string]any)
	if settlements["overdueCount"] != float64(2) || settlements["overdueTotal"] != "860" {
		t.Fatalf("tenant dashboard lost settlement figures: %v", settlements)
	}
}

func reportReadInstallReports(t *testing.T, p *hf013nPilot) {
	t.Helper()
	cursors, err := httpx.NewCursorCodec([]byte("report-read-authority-review-cursor-key"))
	if err != nil {
		t.Fatal(err)
	}
	reports, err := reportapp.New(reportapp.Deps{Pool: p.h.App, Repo: reportpg.New(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, reports: reports, limiter: ratelimit.NewPostgres(p.h.App)})
}

func TestReportReadAuthorityProviderReimbursementIsZero(t *testing.T) {
	p := newHF013nPilot(t)
	s := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	reportReadInstallReports(t, p)
	a := s.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Reimbursement B", "PROVIDER")
	_, role := p.scopedConsumerActor("readreim", a, b, "report.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["readreim"].member, role, b)
	var definition, request, version, document uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM catalog.service_definition
		WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant).Scan(&definition); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO service.service_request
		(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
		 provider_tenant_organization_id,service_date,channel,status,submitted_at)
		VALUES($1,$2,'REIMBURSEMENT',$3,$4,$5,$6,'2026-03-05','MEMBER_PORTAL',
		       'SUBMITTED',clock_timestamp()) RETURNING id`,
		p.tenant, "SR-"+uuid.NewString()[:12], s.person, s.program, s.enrollment, a).Scan(&request); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO service.service_request_version
		(tenant_id,service_request_id,version_no,status)
		VALUES($1,$2,1,'DRAFT') RETURNING id`, p.tenant, request).Scan(&version); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO service.service_request_item
		(tenant_id,service_request_version_id,line_no,service_definition_id,requested_quantity,unit_type)
		VALUES($1,$2,1,$3,1,'MONEY')`, p.tenant, version, definition)
	p.h.AdminExec(`UPDATE service.service_request_version SET status='SUBMITTED',
		snapshot_json='{}'::jsonb,submitted_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, p.tenant, version)
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
		(tenant_id,owner_tenant_organization_id,object_key,original_filename,
		 content_type,byte_size,sha256,bucket,scan_status,uploaded_at)
		VALUES($1,$2,$3,'receipt.pdf','application/pdf',512,
		       sha256($3::text::bytea),'secure','CLEAN',clock_timestamp()) RETURNING id`,
		p.tenant, a, "report-read/reimbursement/"+uuid.NewString()).Scan(&document); err != nil {
		t.Fatal(err)
	}
	submitted := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	p.h.AdminExec(`INSERT INTO billing.reimbursement
		(tenant_id,reference,person_id,enrollment_id,service_request_id,receipt_document_id,
		 receipt_sha256,service_definition_id,service_date,provider_organization_id,
		 requested_amount,currency_code,bank_account_ref_enc,bank_account_masked,status,submitted_at)
		VALUES($1,'RB-202603-AAAAAAAA',$2,$3,$4,$5,sha256('report-read-receipt'::bytea),
		       $6,'2026-03-05',$7,10,'TRY',
		       decode('0102030405060708090a0b0c0d0e0f10','hex'),'1326','SUBMITTED',$8)`,
		p.tenant, s.person, s.enrollment, request, document, definition, a, submitted)
	path := "/api/v1/operations/dashboard"
	status, body, _ := p.request("readreim", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK {
		t.Fatalf("provider dashboard: status=%d body=%v", status, body)
	}
	figure := body["reimbursements"].(map[string]any)
	if figure["reimbursementCount"] != float64(0) || figure["requestedTotal"] != "0" ||
		figure["oldestSubmittedAt"] != nil {
		t.Fatalf("provider dashboard exposed own-named payer reimbursement: %v", figure)
	}
	p.grant(p.tenant, p.actors["maker"].member, "REPORT_READ_TENANT_REIM", []string{"report.read"})
	status, body, _ = p.request("maker", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "backoffice"})
	if status != http.StatusOK {
		t.Fatalf("tenant dashboard: status=%d body=%v", status, body)
	}
	figure = body["reimbursements"].(map[string]any)
	if figure["reimbursementCount"] != float64(1) || figure["requestedTotal"] != "10" ||
		!reportReadSameInstant(figure["oldestSubmittedAt"], submitted) {
		t.Fatalf("tenant report-only dashboard lost reimbursement: %v", figure)
	}
}
