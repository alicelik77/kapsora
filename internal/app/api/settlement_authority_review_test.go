package api

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// These are real authenticated sessions and persisted grants, with all money rows in
// dbtest's disposable database. A grant for one operation cannot lend its scope to another.
func TestSettlementAuthorityAuthenticatedMixedGrantsAndReceipts(t *testing.T) {
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec([]byte("settlement-review-cursor-key-32-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Settlements: billingpg.NewSettlementRepository(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident,
		billing: svc, limiter: ratelimit.NewPostgres(p.h.App)})
	a := p.h.CreateTenantOrganization(p.tenant, "Settlement authority A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Settlement authority B", "PROVIDER")
	c := p.h.CreateTenantOrganization(p.tenant, "Settlement authority C", "PROVIDER")
	seed := func(provider uuid.UUID, tail, status string) uuid.UUID {
		t.Helper()
		var batch, settlement uuid.UUID
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.batch
			(tenant_id,provider_organization_id,reference,period_from,period_to)
			VALUES($1,$2,$3,'2026-03-01','2026-03-31') RETURNING id`,
			p.tenant, provider, "IC-202603-"+tail).Scan(&batch); err != nil {
			t.Fatal(err)
		}
		if status == "APPROVED" {
			err = p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.settlement
				(tenant_id,reference,batch_id,provider_organization_id,approved_amount,payable_amount,
				 due_date,settlement_method,status,approved_by,approved_at)
				VALUES($1,$2,$3,$4,10,10,'2026-04-01','BANK_TRANSFER',$5,$6,clock_timestamp()) RETURNING id`,
				p.tenant, "ST-202603-"+tail, batch, provider, status, p.actors["checker"].id).Scan(&settlement)
		} else {
			err = p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.settlement
				(tenant_id,reference,batch_id,provider_organization_id,approved_amount,payable_amount,
				 due_date,settlement_method,status)
				VALUES($1,$2,$3,$4,10,10,'2026-04-01','BANK_TRANSFER',$5) RETURNING id`,
				p.tenant, "ST-202603-"+tail, batch, provider, status).Scan(&settlement)
		}
		if err != nil {
			t.Fatal(err)
		}
		return settlement
	}
	approveA := seed(a, "AAAAAAAA", "PENDING_APPROVAL")
	cancelA := seed(a, "AAAAAAAB", "PENDING_APPROVAL")
	paidA := seed(a, "AAAAAAAC", "APPROVED")
	tenantApproveA := seed(a, "AAAAAAAD", "PENDING_APPROVAL")
	approveB := seed(b, "BBBBBBBB", "PENDING_APPROVAL")
	paidB := seed(b, "BBBBBBBC", "APPROVED")
	paidC := seed(c, "CCCCCCCC", "APPROVED")

	readGrant, readRole := p.scopedConsumerActor("settlementreader", a, b, "settlement.read")
	approveGrant, approveRole := p.scopedConsumerActor("settlementapprover", a, b, "settlement.approve")
	_, altApproveRole := p.scopedConsumerActor("settlementalternative", a, b, "settlement.approve")
	p.scopedConsumerActor("settlementreverse", a, b, "settlement.record_payment")
	tenantGrant, _ := p.scopedConsumerActor("settlementtenant", a, b, "settlement.approve")
	var paymentRole uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'SETTLEMENT_PAYMENT_B','Payment B') RETURNING id`, p.tenant).Scan(&paymentRole); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		VALUES($1,$2,'settlement.record_payment')`, p.tenant, paymentRole)
	// Read A / approve B, approve A / read B, and approve A / record B.
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`,
		approveRole, p.tenant, p.actors["settlementreader"].member, b)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`,
		readRole, p.tenant, p.actors["settlementapprover"].member, b)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`,
		paymentRole, p.tenant, p.actors["settlementalternative"].member, b)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`,
		approveRole, p.tenant, p.actors["settlementreverse"].member, b)
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='TENANT',scope_id=NULL WHERE id=$1`, tenantGrant)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`,
		readRole, p.tenant, p.actors["settlementtenant"].member, b)
	providerHeaders := map[string]string{"X-Kapsora-App": "provider"}
	path := func(id uuid.UUID) string { return "/api/v1/settlements/" + id.String() }
	for _, id := range []uuid.UUID{approveB, paidB} {
		for _, suffix := range []string{"", "/payment-records"} {
			status, problem, _ := p.request("settlementreader", http.MethodGet, path(id)+suffix, nil, providerHeaders)
			if status != 404 || problem["code"] != "SETTLEMENT_NOT_FOUND" {
				t.Fatalf("unrelated B approve widened A read: path=%s status=%d code=%v", path(id)+suffix, status, problem["code"])
			}
		}
	}
	if status, problem, _ := p.request("settlementreader", http.MethodGet, path(uuid.New()), nil, providerHeaders); status != 404 || problem["code"] != "SETTLEMENT_NOT_FOUND" {
		t.Fatalf("unknown settlement read distinguishable: status=%d code=%v", status, problem["code"])
	}
	p.grant(p.other, p.actors["otherReader"].member, "SETTLEMENT_OTHER_TENANT", []string{"settlement.read"})
	if status, problem, _ := p.request("otherReader", http.MethodGet, path(approveA), nil,
		map[string]string{"X-Tenant-ID": p.other.String(), "X-Kapsora-App": "backoffice"}); status != 404 || problem["code"] != "SETTLEMENT_NOT_FOUND" {
		t.Fatalf("cross-tenant settlement read distinguishable: status=%d code=%v", status, problem["code"])
	}
	for _, id := range []uuid.UUID{approveA, paidA} {
		if status, _, _ := p.request("settlementreader", http.MethodGet, path(id), nil, providerHeaders); status != 200 {
			t.Fatalf("A read narrowed by unrelated B approve: status=%d", status)
		}
	}
	for _, filter := range []string{"", "?providerOrganizationId=" + b.String()} {
		status, body, _ := p.request("settlementreader", http.MethodGet, "/api/v1/settlements/"+filter, nil, providerHeaders)
		items, ok := body["items"].([]any)
		if status != 200 || !ok {
			t.Fatalf("settlement list status=%d body=%v", status, body)
		}
		for _, raw := range items {
			item := raw.(map[string]any)
			if item["providerOrganizationId"] == b.String() {
				t.Fatalf("foreign B leaked in settlement list: %v", item)
			}
		}
		if filter != "" && len(items) != 0 {
			t.Fatalf("foreign B filtered list: %v", items)
		}
	}
	for _, id := range []uuid.UUID{approveB, uuid.New()} {
		status, problem, _ := p.request("settlementapprover", http.MethodPost, path(id)+"/approve", nil,
			map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "settlement-denied-" + id.String()})
		if status != 404 || problem["code"] != "SETTLEMENT_NOT_FOUND" {
			t.Fatalf("foreign/unknown command distinguishable: status=%d code=%v", status, problem["code"])
		}
	}
	if status, _, _ := p.request("settlementapprover", http.MethodGet, path(approveA), nil, providerHeaders); status != 404 {
		t.Fatalf("command grant unexpectedly yielded read: status=%d", status)
	}
	approveHeaders := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "settlement-authority-approve-A"}
	status, approval, _ := p.request("settlementapprover", http.MethodPost, path(approveA)+"/approve", nil, approveHeaders)
	if status != 200 || approval["status"] != "APPROVED" {
		t.Fatalf("approve without read: status=%d body=%v", status, approval)
	}
	cancelHeaders := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "settlement-authority-cancel-A"}
	cancelBody := map[string]any{"reasonCode": "CORRECTION"}
	status, cancelled, _ := p.request("settlementapprover", http.MethodPost, path(cancelA)+"/cancel", cancelBody, cancelHeaders)
	if status != 200 || cancelled["status"] != "CANCELLED" {
		t.Fatalf("cancel without read: status=%d body=%v", status, cancelled)
	}
	paymentHeaders := map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "settlement-authority-payment-A"}
	paymentBody := map[string]any{"externalReference": "SETTLEMENT-REVIEW-001", "amount": "2", "paidAt": "2026-03-15T12:00:00Z"}
	status, paid, _ := p.request("settlementalternative", http.MethodPost, path(paidA)+"/payment-records", paymentBody, paymentHeaders)
	if status != 201 || paid["paidAmount"] != "2" {
		t.Fatalf("approve A alternative must authorize A payment despite record B: status=%d body=%v", status, paid)
	}
	if status, _, _ := p.request("settlementalternative", http.MethodGet, path(paidA), nil, providerHeaders); status != 403 {
		t.Fatalf("payment command grant unexpectedly yielded read: status=%d", status)
	}
	if status, _, _ := p.request("settlementalternative", http.MethodPost, path(paidC)+"/payment-records", paymentBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "settlement-C-denied"}); status != 404 {
		t.Fatalf("neither payment alternative permits C: status=%d", status)
	}
	var deniedCPayments int
	var deniedCPaidAmount string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(pr.id),trim_scale(s.paid_amount)::text
		FROM billing.settlement s LEFT JOIN billing.payment_record pr ON pr.tenant_id=s.tenant_id AND pr.settlement_id=s.id
		WHERE s.tenant_id=$1 AND s.id=$2 GROUP BY s.paid_amount`, p.tenant, paidC).Scan(&deniedCPayments, &deniedCPaidAmount); err != nil {
		t.Fatal(err)
	}
	if deniedCPayments != 0 || deniedCPaidAmount != "0" {
		t.Fatalf("denied C payment changed financial state: records=%d paid=%s", deniedCPayments, deniedCPaidAmount)
	}
	reverseBody := map[string]any{"externalReference": "SETTLEMENT-REVIEW-002", "amount": "1", "paidAt": "2026-03-15T12:00:00Z"}
	reverseHeaders := map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "settlement-authority-reverse-A"}
	if status, result, _ := p.request("settlementreverse", http.MethodPost, path(paidA)+"/payment-records", reverseBody, reverseHeaders); status != 201 || result["paidAmount"] != "3" {
		t.Fatalf("record A alternative must authorize A payment despite approve B: status=%d body=%v", status, result)
	}
	if status, _, _ := p.request("settlementtenant", http.MethodGet, path(tenantApproveA), nil,
		map[string]string{"X-Kapsora-App": ""}); status != 404 {
		t.Fatalf("unrelated B read widened tenant command actor's A read: status=%d", status)
	}
	if status, _, _ := p.request("settlementtenant", http.MethodPost, path(tenantApproveA)+"/approve", nil,
		map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "tenant-approval-wrong-app"}); status != 403 {
		t.Fatalf("provider app borrowed tenant approve grant: status=%d", status)
	}
	for _, id := range []uuid.UUID{tenantApproveA, approveB} {
		status, result, _ := p.request("settlementtenant", http.MethodPost, path(id)+"/approve", nil,
			map[string]string{"X-Kapsora-App": "", "If-Match": `"1"`, "Idempotency-Key": "tenant-approval-" + id.String()})
		if status != 200 || result["status"] != "APPROVED" {
			t.Fatalf("tenant approve narrowed by unrelated B read: target=%s status=%d body=%v", id, status, result)
		}
	}
	checkReplay := func(actor, method, route string, body any, headers map[string]string, wantStatus int, want map[string]any) {
		t.Helper()
		gotStatus, got, responseHeaders := p.request(actor, method, route, body, headers)
		if gotStatus != wantStatus || responseHeaders.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(got, want) {
			t.Fatalf("exact replay %s: status=%d replay=%q body=%v", route, gotStatus, responseHeaders.Get("Idempotent-Replayed"), got)
		}
	}
	checkReplay("settlementapprover", http.MethodPost, path(approveA)+"/approve", nil, approveHeaders, 200, approval)
	checkReplay("settlementapprover", http.MethodPost, path(cancelA)+"/cancel", cancelBody, cancelHeaders, 200, cancelled)
	checkReplay("settlementalternative", http.MethodPost, path(paidA)+"/payment-records", paymentBody, paymentHeaders, 201, paid)
	// Preserve an unrelated B permission of the same kind while withdrawing A.
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'settlement.approve')`, p.tenant, readRole)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, approveGrant)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE tenant_id=$1 AND tenant_membership_id=$2 AND role_id=$3 AND scope_id=$4`,
		p.tenant, p.actors["settlementalternative"].member, altApproveRole, a)
	var beforePayments, beforeSuccess, beforeOutbox int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1 AND settlement_id=$2`, p.tenant, paidA).Scan(&beforePayments); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND outcome='SUCCESS' AND action_code LIKE 'settlement.%'`, p.tenant).Scan(&beforeSuccess); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`, p.tenant).Scan(&beforeOutbox); err != nil {
		t.Fatal(err)
	}
	for _, replay := range []struct {
		actor, route string
		body         any
		headers      map[string]string
	}{
		{"settlementapprover", path(approveA) + "/approve", nil, approveHeaders},
		{"settlementapprover", path(cancelA) + "/cancel", cancelBody, cancelHeaders},
		{"settlementalternative", path(paidA) + "/payment-records", paymentBody, paymentHeaders},
	} {
		if status, _, _ := p.request(replay.actor, http.MethodPost, replay.route, replay.body, replay.headers); status != 404 {
			t.Fatalf("revoked A stored receipt exposed by B permission: route=%s status=%d", replay.route, status)
		}
	}
	p.restoreScopedGrant(p.actors["settlementapprover"].member, approveRole, a)
	p.restoreScopedGrant(p.actors["settlementalternative"].member, altApproveRole, a)
	checkReplay("settlementapprover", http.MethodPost, path(approveA)+"/approve", nil, approveHeaders, 200, approval)
	checkReplay("settlementapprover", http.MethodPost, path(cancelA)+"/cancel", cancelBody, cancelHeaders, 200, cancelled)
	checkReplay("settlementalternative", http.MethodPost, path(paidA)+"/payment-records", paymentBody, paymentHeaders, 201, paid)
	var afterPayments, afterSuccess, afterOutbox int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1 AND settlement_id=$2`, p.tenant, paidA).Scan(&afterPayments); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND outcome='SUCCESS' AND action_code LIKE 'settlement.%'`, p.tenant).Scan(&afterSuccess); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`, p.tenant).Scan(&afterOutbox); err != nil {
		t.Fatal(err)
	}
	if beforePayments != 2 || afterPayments != beforePayments || afterSuccess != beforeSuccess || afterOutbox != beforeOutbox {
		t.Fatalf("receipt replay changed effects: payment=%d/%d audit=%d/%d outbox=%d/%d", beforePayments, afterPayments, beforeSuccess, afterSuccess, beforeOutbox, afterOutbox)
	}
	// Tenant-wide read remains effective with an unrelated B organization grant.
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='TENANT',scope_id=NULL WHERE id=$1`, readGrant)
	for _, id := range []uuid.UUID{approveA, approveB} {
		if status, _, _ := p.request("settlementreader", http.MethodGet, path(id), nil, map[string]string{"X-Kapsora-App": ""}); status != 200 {
			t.Fatalf("tenant read narrowed by B organization grant: status=%d", status)
		}
		if status, _, _ := p.request("settlementreader", http.MethodGet, path(id), nil, providerHeaders); status != 403 {
			t.Fatalf("provider app borrowed tenant read: status=%d", status)
		}
	}
}
