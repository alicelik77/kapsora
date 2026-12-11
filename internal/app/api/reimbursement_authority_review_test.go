package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/crypto/localkey"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// Synthetic sessions and finance rows use only dbtest's disposable database.
func TestReimbursementAuthorityAuthenticatedMixedGrantsAndReceipts(t *testing.T) {
	p := newHF013nPilot(t)
	s := hf013nSeedAdmission(t, p, func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) })
	cursors, err := httpx.NewCursorCodec([]byte("reimbursement-review-cursor-key-32b"))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := localkey.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Settlements: billingpg.NewSettlementRepository(),
		WorkItems: billingpg.NewWorkItems(p.logger), Cipher: keys,
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident,
		billing: billing, limiter: ratelimit.NewPostgres(p.h.App)})
	providerA := s.provider
	providerB := p.h.CreateTenantOrganization(p.tenant, "Reimbursement provider B", "PROVIDER")
	var definition uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant).Scan(&definition); err != nil {
		t.Fatal(err)
	}
	requestAndReceipt := func(provider, person, enrollment uuid.UUID, date string, personOwnedReceipt bool) (uuid.UUID, uuid.UUID) {
		t.Helper()
		var request, document, version uuid.UUID
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO service.service_request
			(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
			 provider_tenant_organization_id,service_date,channel,status,submitted_at)
			VALUES($1,$2,'REIMBURSEMENT',$3,$4,$5,$6,$7::date,'MEMBER_PORTAL','SUBMITTED',clock_timestamp()) RETURNING id`,
			p.tenant, "SR-"+uuid.NewString()[:12], person, s.program, enrollment, provider, date).Scan(&request); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO service.service_request_version
			(tenant_id,service_request_id,version_no,status) VALUES($1,$2,1,'DRAFT') RETURNING id`, p.tenant, request).Scan(&version); err != nil {
			t.Fatal(err)
		}
		p.h.AdminExec(`INSERT INTO service.service_request_item
			(tenant_id,service_request_version_id,line_no,service_definition_id,requested_quantity,unit_type)
			VALUES($1,$2,1,$3,1,'MONEY')`, p.tenant, version, definition)
		p.h.AdminExec(`UPDATE service.service_request_version SET status='SUBMITTED',snapshot_json='{}'::jsonb,
			submitted_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2`, p.tenant, version)
		var ownerOrganizationID, ownerPersonID *uuid.UUID
		if personOwnedReceipt {
			ownerPersonID = &person
		} else {
			ownerOrganizationID = &provider
		}
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
			(tenant_id,owner_tenant_organization_id,owner_person_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status,uploaded_at)
			VALUES($1,$2,$3,$4,'receipt.pdf','application/pdf',512,sha256($4::text::bytea),'secure','CLEAN',clock_timestamp()) RETURNING id`,
			p.tenant, ownerOrganizationID, ownerPersonID, "reimbursement-review/"+uuid.NewString()).Scan(&document); err != nil {
			t.Fatal(err)
		}
		return request, document
	}
	seed := func(provider, person, enrollment uuid.UUID, tail string) uuid.UUID {
		t.Helper()
		request, document := requestAndReceipt(provider, person, enrollment, "2026-03-05", false)
		var reimbursement uuid.UUID
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.reimbursement
			(tenant_id,reference,person_id,enrollment_id,service_request_id,receipt_document_id,receipt_sha256,
			 service_definition_id,service_date,provider_organization_id,requested_amount,currency_code,
			 bank_account_ref_enc,bank_account_masked,status,submitted_at)
			VALUES($1,$2,$3,$4,$5,$6,sha256($2::text::bytea),$7,'2026-03-05',$8,10,'TRY',
			 decode('0102030405060708090a0b0c0d0e0f10','hex'),'1326','SUBMITTED',clock_timestamp()) RETURNING id`,
			p.tenant, "RB-202603-"+tail, person, enrollment, request, document, definition, provider).Scan(&reimbursement); err != nil {
			t.Fatal(err)
		}
		return reimbursement
	}
	a := seed(providerA, s.person, s.enrollment, "AAAAAAAA")
	b := seed(providerB, s.person, s.enrollment, "BBBBBBBB")
	var otherPerson, otherMembership, otherEnrollment, sponsor, plan uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT sm.sponsor_tenant_organization_id,e.plan_id
		FROM benefit.enrollment e JOIN party.sponsor_membership sm ON sm.tenant_id=e.tenant_id AND sm.id=e.sponsor_membership_id
		WHERE e.tenant_id=$1 AND e.id=$2`, p.tenant, s.enrollment).Scan(&sponsor, &plan); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Other','Reimbursement Member','other reimbursement member') RETURNING id`, p.tenant).Scan(&otherPerson); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO party.sponsor_membership
		(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,status,valid_period)
		VALUES($1,$2,$3,'MEMBER','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`,
		p.tenant, otherPerson, sponsor).Scan(&otherMembership); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO benefit.enrollment
		(tenant_id,sponsor_membership_id,plan_id,status,valid_period)
		VALUES($1,$2,$3,'ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`,
		p.tenant, otherMembership, plan).Scan(&otherEnrollment); err != nil {
		t.Fatal(err)
	}
	foreignPersonRecord := seed(providerA, otherPerson, otherEnrollment, "AAAABBBB")
	foreignProviderAndPerson := seed(providerB, otherPerson, otherEnrollment, "BBBBAAAA")
	financeGrant, role := p.scopedConsumerActor("reimbursementfinance", providerA, providerB, "claim.financial.review")
	var unrelatedRole uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'REIMBURSEMENT_UNRELATED_B','Unrelated B') RETURNING id`, p.tenant).Scan(&unrelatedRole); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		VALUES($1,$2,'settlement.record_payment')`, p.tenant, unrelatedRole)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND role_id=$4 AND scope_id=$5`,
		unrelatedRole, p.tenant, p.actors["reimbursementfinance"].member, role, providerB)
	headers := map[string]string{"X-Kapsora-App": "provider"}
	if status, _, _ := p.request("reimbursementfinance", http.MethodGet, "/api/v1/reimbursements/"+a.String(), nil, headers); status != 200 {
		t.Fatalf("A finance detail status=%d", status)
	}
	if status, _, _ := p.request("reimbursementfinance", http.MethodGet, "/api/v1/reimbursements/"+b.String(), nil, headers); status != 404 {
		t.Fatalf("unrelated B payment grant widened A finance detail: status=%d", status)
	}
	if status, _, _ := p.request("reimbursementfinance", http.MethodGet, "/api/v1/reimbursements/"+uuid.NewString(), nil, headers); status != 404 {
		t.Fatalf("unknown finance detail status=%d", status)
	}
	p.grant(p.other, p.actors["otherReader"].member, "REIMBURSEMENT_OTHER_TENANT", []string{"claim.financial.review"})
	if status, _, _ := p.request("otherReader", http.MethodGet, "/api/v1/reimbursements/"+a.String(), nil,
		map[string]string{"X-Tenant-ID": p.other.String(), "X-Kapsora-App": "backoffice"}); status != 404 {
		t.Fatalf("cross-tenant finance detail status=%d", status)
	}
	if status, _, _ := p.request("reimbursementfinance", http.MethodGet, "/api/v1/reimbursements/", nil,
		map[string]string{"X-Kapsora-App": "member"}); status != 403 {
		t.Fatalf("member app borrowed provider finance grant: status=%d", status)
	}
	if status, _, _ := p.request("reimbursementfinance", http.MethodGet,
		"/api/v1/reimbursements/"+foreignPersonRecord.String(), nil, headers); status != 200 {
		t.Fatalf("valid finance A provider scope should read another member: status=%d", status)
	}
	financeSeen := map[string]bool{}
	financeCursor := ""
	for page := 0; page < 8; page++ {
		path := "/api/v1/reimbursements/?limit=1"
		if financeCursor != "" {
			path += "&cursor=" + url.QueryEscape(financeCursor)
		}
		status, body, _ := p.request("reimbursementfinance", http.MethodGet, path, nil, headers)
		items, ok := body["items"].([]any)
		if status != 200 || !ok || len(items) > 1 {
			t.Fatalf("finance page %d: status=%d body=%v", page, status, body)
		}
		for _, raw := range items {
			item := raw.(map[string]any)
			if item["providerOrganizationId"] != providerA.String() {
				t.Fatalf("foreign provider leaked on finance page %d: %v", page, item)
			}
			financeSeen[item["id"].(string)] = true
		}
		next, _ := body["nextCursor"].(string)
		if next == "" {
			break
		}
		if next == financeCursor {
			t.Fatal("finance pagination cursor did not advance")
		}
		financeCursor = next
		if page == 7 {
			t.Fatal("finance pagination did not terminate")
		}
	}
	if !financeSeen[a.String()] || !financeSeen[foreignPersonRecord.String()] || financeSeen[b.String()] || financeSeen[foreignProviderAndPerson.String()] {
		t.Fatalf("finance pagination result set=%v", financeSeen)
	}
	var unsupportedPerson uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Unsupported','Finance Scope','unsupported finance scope') RETURNING id`, p.tenant).Scan(&unsupportedPerson); err != nil {
		t.Fatal(err)
	}
	_, unsupportedRole := p.scopedConsumerActor("reimbursementpersonfinance", providerA, providerB, "claim.financial.review")
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND role_id=$4 AND scope_id=$5`,
		unsupportedPerson, p.tenant, p.actors["reimbursementpersonfinance"].member, unsupportedRole, providerA)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE tenant_id=$1 AND tenant_membership_id=$2 AND role_id=$3 AND scope_id=$4`,
		p.tenant, p.actors["reimbursementpersonfinance"].member, unsupportedRole, providerB)
	if status, _, _ := p.request("reimbursementpersonfinance", http.MethodGet,
		"/api/v1/reimbursements/"+a.String(), nil, map[string]string{"X-Kapsora-App": ""}); status != 404 {
		t.Fatalf("PERSON-scoped finance permission read A: status=%d", status)
	}
	if status, body, _ := p.request("reimbursementpersonfinance", http.MethodGet,
		"/api/v1/reimbursements/", nil, map[string]string{"X-Kapsora-App": ""}); status != 200 || len(body["items"].([]any)) != 0 {
		t.Fatalf("PERSON-scoped finance permission listed rows: status=%d body=%v", status, body)
	}
	memberGrant, memberRole := p.scopedConsumerActor("reimbursementmember", providerA, providerB,
		"service_request.create", "service_request.read")
	var memberFinanceBRole uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'REIMBURSEMENT_MEMBER_FINANCE_B','Member finance B') RETURNING id`, p.tenant).Scan(&memberFinanceBRole); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		VALUES($1,$2,'claim.financial.review')`, p.tenant, memberFinanceBRole)
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE tenant_id=$2
		AND tenant_membership_id=$3 AND role_id=$4 AND scope_id=$5`,
		s.person, p.tenant, p.actors["reimbursementmember"].member, memberRole, providerA)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3
		AND role_id=$4 AND scope_id=$5`, memberFinanceBRole, p.tenant,
		p.actors["reimbursementmember"].member, memberRole, providerB)
	memberHeaders := map[string]string{"X-Kapsora-App": "member"}
	createRequest, createDocument := requestAndReceipt(providerA, s.person, s.enrollment, "2026-03-09", true)
	createBody := map[string]any{"serviceRequestId": createRequest.String(), "receiptDocumentId": createDocument.String(),
		"requestedAmount": "7", "currencyCode": "TRY", "bankAccount": "TR330006100519786457841326"}
	createHeaders := map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "reimbursement-authority-create"}
	status, created, _ := p.request("reimbursementmember", http.MethodPost, "/api/v1/reimbursements/", createBody, createHeaders)
	if status != 201 || created["personId"] != s.person.String() || created["status"] != "DRAFT" {
		t.Fatalf("create own reimbursement without body personId: status=%d body=%v", status, created)
	}
	createdID := hf013nID(t, created, "id")
	for _, target := range []uuid.UUID{a, createdID} {
		if status, _, _ := p.request("reimbursementmember", http.MethodGet,
			"/api/v1/reimbursements/"+target.String(), nil,
			map[string]string{"X-Kapsora-App": ""}); status != 200 {
			t.Fatalf("valid own detail suppressed by finance B scope: target=%s status=%d", target, status)
		}
	}
	if status, _, _ := p.request("reimbursementmember", http.MethodGet,
		"/api/v1/reimbursements/"+foreignPersonRecord.String(), nil,
		map[string]string{"X-Kapsora-App": ""}); status != 404 {
		t.Fatalf("finance B scope widened own A detail to foreign person: status=%d", status)
	}
	status, financeList, _ := p.request("reimbursementmember", http.MethodGet,
		"/api/v1/reimbursements/?limit=25", nil, map[string]string{"X-Kapsora-App": ""})
	financeItems, ok := financeList["items"].([]any)
	if status != 200 || !ok {
		t.Fatalf("mixed actor finance list: status=%d body=%v", status, financeList)
	}
	financeBSeen := false
	for _, raw := range financeItems {
		item := raw.(map[string]any)
		if item["providerOrganizationId"] != providerB.String() {
			t.Fatalf("personal A grant widened finance B list: %v", item)
		}
		if item["id"] == b.String() {
			financeBSeen = true
		}
	}
	if !financeBSeen {
		t.Fatalf("valid finance B rows missing from mixed actor finance list: %v", financeItems)
	}
	if status, got, responseHeaders := p.request("reimbursementmember", http.MethodPost, "/api/v1/reimbursements/", createBody, createHeaders); status != 201 || responseHeaders.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(got, created) {
		t.Fatalf("exact member creation replay: status=%d body=%v", status, got)
	}
	if status, _, _ := p.request("reimbursementmember", http.MethodGet, "/api/v1/reimbursements/"+createdID.String(), nil, memberHeaders); status != 200 {
		t.Fatalf("member own detail status=%d", status)
	}
	for _, target := range []uuid.UUID{foreignPersonRecord, foreignProviderAndPerson, uuid.New()} {
		if status, problem, _ := p.request("reimbursementmember", http.MethodGet,
			"/api/v1/reimbursements/"+target.String(), nil, memberHeaders); status != 404 || problem["code"] != "REIMBURSEMENT_NOT_FOUND" {
			t.Fatalf("foreign/unknown member detail differs: status=%d code=%v", status, problem["code"])
		}
	}
	memberCursor := ""
	for page := 0; page < 8; page++ {
		path := "/api/v1/me/reimbursements/?limit=1&personId=" + otherPerson.String()
		if memberCursor != "" {
			path += "&cursor=" + url.QueryEscape(memberCursor)
		}
		status, body, _ := p.request("reimbursementmember", http.MethodGet, path, nil, memberHeaders)
		items, ok := body["items"].([]any)
		if status != 200 || !ok || len(items) > 1 {
			t.Fatalf("member page %d: status=%d body=%v", page, status, body)
		}
		for _, raw := range items {
			item := raw.(map[string]any)
			if item["personId"] != s.person.String() {
				t.Fatalf("foreign person leaked in /me page %d: %v", page, item)
			}
		}
		next, _ := body["nextCursor"].(string)
		if next == "" {
			break
		}
		if next == memberCursor {
			t.Fatal("member pagination cursor did not advance")
		}
		memberCursor = next
		if page == 7 {
			t.Fatal("member pagination did not terminate")
		}
	}
	submitHeaders := map[string]string{"X-Kapsora-App": "member", "If-Match": `"1"`, "Idempotency-Key": "reimbursement-authority-submit"}
	status, submitted, _ := p.request("reimbursementmember", http.MethodPost,
		"/api/v1/reimbursements/"+createdID.String()+"/submit", nil, submitHeaders)
	if status != 200 || submitted["status"] != "SUBMITTED" {
		t.Fatalf("submit own reimbursement: status=%d body=%v", status, submitted)
	}
	checkReplay := func(actor, route string, body any, requestHeaders map[string]string, wantStatus int, want map[string]any) {
		t.Helper()
		gotStatus, got, responseHeaders := p.request(actor, http.MethodPost, route, body, requestHeaders)
		if gotStatus != wantStatus || responseHeaders.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(got, want) {
			t.Fatalf("exact reimbursement receipt %s: status=%d replay=%q body=%v", route, gotStatus, responseHeaders.Get("Idempotent-Replayed"), got)
		}
	}
	checkReplay("reimbursementmember", "/api/v1/reimbursements/"+createdID.String()+"/submit", nil, submitHeaders, 200, submitted)
	decideHeaders := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "reimbursement-authority-decide"}
	decideBody := map[string]any{"decision": "REJECT", "reasonCode": "NOT_ELIGIBLE"}
	for _, target := range []uuid.UUID{b, uuid.New()} {
		status, problem, _ := p.request("reimbursementfinance", http.MethodPost,
			"/api/v1/reimbursements/"+target.String()+"/decide", decideBody,
			map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "reimbursement-denied-" + target.String()})
		if status != 404 || problem["code"] != "REIMBURSEMENT_NOT_FOUND" {
			t.Fatalf("foreign/unknown finance decision differs: status=%d code=%v", status, problem["code"])
		}
	}
	status, rejected, _ := p.request("reimbursementfinance", http.MethodPost,
		"/api/v1/reimbursements/"+a.String()+"/decide", decideBody, decideHeaders)
	if status != 200 || rejected["status"] != "REJECTED" {
		t.Fatalf("finance A decide without read: status=%d body=%v", status, rejected)
	}
	checkReplay("reimbursementfinance", "/api/v1/reimbursements/"+a.String()+"/decide", decideBody, decideHeaders, 200, rejected)
	paidA := seed(providerA, s.person, s.enrollment, "AAAAAAAC")
	p.h.AdminExec(`UPDATE billing.reimbursement SET status='PAYMENT_ORDERED',approved_amount=10,
		decided_by=$1,decided_at=clock_timestamp() WHERE tenant_id=$2 AND id=$3`,
		p.actors["checker"].id, p.tenant, paidA)
	var paidVersion int64
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM billing.reimbursement WHERE tenant_id=$1 AND id=$2`, p.tenant, paidA).Scan(&paidVersion); err != nil {
		t.Fatal(err)
	}
	paymentHeaders := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"` + strconv.FormatInt(paidVersion, 10) + `"`, "Idempotency-Key": "reimbursement-authority-payment"}
	paymentBody := map[string]any{"paymentReference": "REIMBURSEMENT-REVIEW-001", "paidAt": "2026-03-15T12:00:00Z"}
	status, paid, _ := p.request("reimbursementfinance", http.MethodPost,
		"/api/v1/reimbursements/"+paidA.String()+"/payment", paymentBody, paymentHeaders)
	if status != 200 || paid["status"] != "PAID" {
		t.Fatalf("finance A payment alternative: status=%d body=%v", status, paid)
	}
	checkReplay("reimbursementfinance", "/api/v1/reimbursements/"+paidA.String()+"/payment", paymentBody, paymentHeaders, 200, paid)
	reverseGrant, reverseRole := p.scopedConsumerActor("reimbursementreverse", providerA, providerB, "settlement.record_payment")
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND role_id=$4 AND scope_id=$5`,
		role, p.tenant, p.actors["reimbursementreverse"].member, reverseRole, providerB)
	reversePaidA := seed(providerA, s.person, s.enrollment, "AAAAAAAD")
	p.h.AdminExec(`UPDATE billing.reimbursement SET status='PAYMENT_ORDERED',approved_amount=10,
		decided_by=$1,decided_at=clock_timestamp() WHERE tenant_id=$2 AND id=$3`,
		p.actors["checker"].id, p.tenant, reversePaidA)
	var reverseVersion int64
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM billing.reimbursement WHERE tenant_id=$1 AND id=$2`, p.tenant, reversePaidA).Scan(&reverseVersion); err != nil {
		t.Fatal(err)
	}
	reverseHeaders := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"` + strconv.FormatInt(reverseVersion, 10) + `"`, "Idempotency-Key": "reimbursement-authority-reverse-payment"}
	reverseBody := map[string]any{"paymentReference": "REIMBURSEMENT-REVIEW-002", "paidAt": "2026-03-15T12:00:00Z"}
	status, reversePaid, _ := p.request("reimbursementreverse", http.MethodPost,
		"/api/v1/reimbursements/"+reversePaidA.String()+"/payment", reverseBody, reverseHeaders)
	if status != 200 || reversePaid["status"] != "PAID" {
		t.Fatalf("record A payment alternative: status=%d body=%v", status, reversePaid)
	}
	checkReplay("reimbursementreverse", "/api/v1/reimbursements/"+reversePaidA.String()+"/payment", reverseBody, reverseHeaders, 200, reversePaid)
	type effects struct {
		reimbursements, claims, ledger, workItems, auditSuccess, outbox int
		createdVersion, decidedVersion, paymentVersion, reverseVersion  int64
	}
	snapshot := func() effects {
		t.Helper()
		var got effects
		for _, item := range []struct {
			table string
			count *int
		}{
			{"billing.reimbursement", &got.reimbursements},
			{"claim.claim", &got.claims},
			{"benefit.entitlement_ledger", &got.ledger},
			{"workflow.work_item", &got.workItems},
			{"system.outbox_event", &got.outbox},
		} {
			if err := p.h.Admin.QueryRow(context.Background(), "SELECT count(*) FROM "+item.table+" WHERE tenant_id=$1", p.tenant).Scan(item.count); err != nil {
				t.Fatal(err)
			}
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND outcome='SUCCESS' AND action_code LIKE 'reimbursement.%'`, p.tenant).Scan(&got.auditSuccess); err != nil {
			t.Fatal(err)
		}
		for _, item := range []struct {
			id      uuid.UUID
			version *int64
		}{
			{createdID, &got.createdVersion}, {a, &got.decidedVersion}, {paidA, &got.paymentVersion}, {reversePaidA, &got.reverseVersion},
		} {
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM billing.reimbursement WHERE tenant_id=$1 AND id=$2`, p.tenant, item.id).Scan(item.version); err != nil {
				t.Fatal(err)
			}
		}
		return got
	}
	before := snapshot()
	// The original creation body omitted personId. Its receipt must still be bound
	// to the person on the immutable service request after this actor is rebound.
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, otherPerson, memberGrant)
	for _, replay := range []struct {
		path    string
		body    any
		headers map[string]string
	}{
		{"/api/v1/reimbursements/", createBody, createHeaders},
		{"/api/v1/reimbursements/" + createdID.String() + "/submit", nil, submitHeaders},
	} {
		status, _, responseHeaders := p.request("reimbursementmember", http.MethodPost, replay.path, replay.body, replay.headers)
		if (status != 403 && status != 404) || responseHeaders.Get("Idempotent-Replayed") == "true" {
			t.Fatalf("rebound person obtained original receipt %s: status=%d", replay.path, status)
		}
	}
	if status, _, _ := p.request("reimbursementmember", http.MethodGet, "/api/v1/reimbursements/"+createdID.String(), nil, memberHeaders); status != 404 {
		t.Fatalf("rebound member still sees original person's file: status=%d", status)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, s.person, memberGrant)
	checkReplay("reimbursementmember", "/api/v1/reimbursements/", createBody, createHeaders, 201, created)
	checkReplay("reimbursementmember", "/api/v1/reimbursements/"+createdID.String()+"/submit", nil, submitHeaders, 200, submitted)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, financeGrant)
	for _, replay := range []struct {
		path    string
		body    any
		headers map[string]string
	}{
		{"/api/v1/reimbursements/" + a.String() + "/decide", decideBody, decideHeaders},
		{"/api/v1/reimbursements/" + paidA.String() + "/payment", paymentBody, paymentHeaders},
	} {
		status, _, responseHeaders := p.request("reimbursementfinance", http.MethodPost, replay.path, replay.body, replay.headers)
		if (status != 403 && status != 404) || responseHeaders.Get("Idempotent-Replayed") == "true" {
			t.Fatalf("revoked finance A obtained original receipt %s: status=%d", replay.path, status)
		}
	}
	p.restoreScopedGrant(p.actors["reimbursementfinance"].member, role, providerA)
	checkReplay("reimbursementfinance", "/api/v1/reimbursements/"+a.String()+"/decide", decideBody, decideHeaders, 200, rejected)
	checkReplay("reimbursementfinance", "/api/v1/reimbursements/"+paidA.String()+"/payment", paymentBody, paymentHeaders, 200, paid)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, reverseGrant)
	if status, _, responseHeaders := p.request("reimbursementreverse", http.MethodPost,
		"/api/v1/reimbursements/"+reversePaidA.String()+"/payment", reverseBody, reverseHeaders); (status != 403 && status != 404) || responseHeaders.Get("Idempotent-Replayed") == "true" {
		t.Fatalf("revoked record-payment A obtained original receipt: status=%d", status)
	}
	p.restoreScopedGrant(p.actors["reimbursementreverse"].member, reverseRole, providerA)
	checkReplay("reimbursementreverse", "/api/v1/reimbursements/"+reversePaidA.String()+"/payment", reverseBody, reverseHeaders, 200, reversePaid)
	if after := snapshot(); after != before {
		t.Fatalf("denied/restored reimbursement receipts duplicated effects: before=%+v after=%+v", before, after)
	}
	// Hold the exact completed submit receipt behind an uncommitted delete. Its
	// replay must wait on PostgreSQL's unique key, then refresh authority after
	// the wait instead of trusting the context resolved before the claim.
	lockBefore := snapshot()
	blocker, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(context.Background()) }()
	var blockerPID int
	if err := blocker.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&blockerPID); err != nil {
		t.Fatal(err)
	}
	command, err := blocker.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='reimbursement.submit' AND idempotency_key=$3`,
		p.tenant, p.actors["reimbursementmember"].id, submitHeaders["Idempotency-Key"])
	if err != nil || command.RowsAffected() != 1 {
		t.Fatalf("lock completed submit receipt: rows=%d err=%v", command.RowsAffected(), err)
	}
	replayCtx, cancelReplay := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancelReplay()
	type replayResponse struct {
		status  int
		headers http.Header
		body    string
	}
	replayDone := make(chan replayResponse, 1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/reimbursements/"+createdID.String()+"/submit", nil).WithContext(replayCtx)
	req.AddCookie(p.actors["reimbursementmember"].cookie)
	req.Header.Set("X-CSRF-Token", p.actors["reimbursementmember"].csrf)
	req.Header.Set("X-Tenant-ID", p.tenant.String())
	req.Header.Set("X-Kapsora-App", "member")
	req.Header.Set("Idempotency-Key", submitHeaders["Idempotency-Key"])
	req.Header.Set("If-Match", submitHeaders["If-Match"])
	go func() {
		rec := httptest.NewRecorder()
		p.router.ServeHTTP(rec, req)
		replayDone <- replayResponse{status: rec.Code, headers: rec.Header(), body: rec.Body.String()}
	}()
	blocked := false
	blockDeadline := time.NewTimer(4 * time.Second)
	defer blockDeadline.Stop()
	probe := time.NewTicker(20 * time.Millisecond)
	defer probe.Stop()
	for !blocked {
		select {
		case reply := <-replayDone:
			t.Fatalf("reimbursement replay did not wait for receipt lock: status=%d body=%s", reply.status, reply.body)
		case <-blockDeadline.C:
			t.Fatal("reimbursement replay never appeared in pg_blocking_pids")
		case <-probe.C:
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT EXISTS(
				SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>$1
				AND $1=ANY(pg_blocking_pids(pid)))`, blockerPID).Scan(&blocked); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, memberGrant)
	if err := blocker.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case reply := <-replayDone:
		if (reply.status != 403 && reply.status != 404) || reply.headers.Get("Idempotent-Replayed") == "true" {
			t.Fatalf("receipt disclosed after authority revoked during PostgreSQL wait: status=%d body=%s", reply.status, reply.body)
		}
	case <-replayCtx.Done():
		t.Fatal("reimbursement replay did not finish after receipt lock released")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(clock_timestamp(),NULL,'[)') WHERE id=$1`, memberGrant)
	checkReplay("reimbursementmember", "/api/v1/reimbursements/"+createdID.String()+"/submit", nil, submitHeaders, 200, submitted)
	if after := snapshot(); after != lockBefore {
		t.Fatalf("blocked denied/restored submit receipt duplicated effects: before=%+v after=%+v", lockBefore, after)
	}
}
