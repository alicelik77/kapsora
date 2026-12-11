package api

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// Persisted synthetic actors enter through the production router. Financial records live
// only in dbtest's disposable database, never the durable presentation tenant.
func TestBatchPayerContextAuthenticatedCreateOnlyAndReplay(t *testing.T) {
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec([]byte("batch-payer-review-cursor-key-32bytes"))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident,
		billing: svc, limiter: ratelimit.NewPostgres(p.h.App)})
	providerA := p.h.CreateTenantOrganization(p.tenant, "Payer review provider A", "PROVIDER")
	providerB := p.h.CreateTenantOrganization(p.tenant, "Payer review provider B", "PROVIDER")
	outsideProvider := p.h.CreateTenantOrganization(p.tenant, "Unassigned provider", "PROVIDER")
	payer := p.h.CreateTenantOrganization(p.tenant, "Historical sponsor payer", "SPONSOR")
	p.h.AdminExec(`INSERT INTO billing.invoice(tenant_id,provider_organization_id,payer_organization_id,
		invoice_number,invoice_date,fiscal_year,provider_tax_id_hash,line_extension_amount,tax_amount,payable_amount)
		VALUES($1,$2,$3,'PAYER-LOOKUP-ONLY','2026-03-15',2026,sha256('isolated-review'::bytea),1,0,1)`, p.tenant, providerA, payer)
	grantA, role := p.scopedConsumerActor("payercreator", providerA, providerB, "batch.create")
	_, mixedRole := p.scopedConsumerActor("mixedpayercreator", providerA, providerB, "batch.create")
	var readerRole uuid.UUID
	if err = p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'PAYER_READ_ONLY_B','Unrelated B read') RETURNING id`, p.tenant).Scan(&readerRole); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'invoice.read')`, p.tenant, readerRole)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND role_id=$4 AND scope_id=$5`,
		readerRole, p.tenant, p.actors["mixedpayercreator"].member, mixedRole, providerB)
	mixedHeaders := map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "mixed-payer-authority-key"}
	mixedOptionsStatus, _, _ := p.request("mixedpayercreator", http.MethodGet,
		"/api/v1/batches/payer-options?providerOrganizationId="+providerB.String(), nil, mixedHeaders)
	mixedCreateStatus, _, _ := p.request("mixedpayercreator", http.MethodPost, "/api/v1/batches/", map[string]any{
		"providerOrganizationId": providerB.String(), "domainCode": "CARE", "currencyCode": "EUR",
		"periodFrom": "2026-03-15", "periodTo": "2026-03-31"}, mixedHeaders)
	if mixedOptionsStatus != 403 || mixedCreateStatus != 403 {
		t.Fatalf("B invoice.read must not widen A batch.create: options=%d create=%d", mixedOptionsStatus, mixedCreateStatus)
	}
	tenantGrant, tenantRole := p.scopedConsumerActor("tenantpayercreator", providerA, providerB, "batch.create")
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='TENANT',scope_id=NULL WHERE id=$1`, tenantGrant)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND role_id=$4 AND scope_id=$5`,
		readerRole, p.tenant, p.actors["tenantpayercreator"].member, tenantRole, providerB)
	anyAppHeaders := map[string]string{"X-Kapsora-App": "", "Idempotency-Key": "tenant-payer-authority-key"}
	tenantOptionsStatus, _, _ := p.request("tenantpayercreator", http.MethodGet,
		"/api/v1/batches/payer-options?providerOrganizationId="+providerA.String(), nil, anyAppHeaders)
	tenantCreateStatus, _, _ := p.request("tenantpayercreator", http.MethodPost, "/api/v1/batches/", map[string]any{
		"providerOrganizationId": providerA.String(), "domainCode": "CARE", "currencyCode": "EUR",
		"periodFrom": "2026-03-15", "periodTo": "2026-03-31"}, anyAppHeaders)
	if tenantOptionsStatus != 200 || tenantCreateStatus != 201 {
		t.Fatalf("tenant batch.create must retain authority alongside unrelated B read: options=%d create=%d", tenantOptionsStatus, tenantCreateStatus)
	}
	if status, _, _ := p.request("tenantpayercreator", http.MethodGet,
		"/api/v1/batches/payer-options?providerOrganizationId="+providerA.String(), nil,
		map[string]string{"X-Kapsora-App": "provider"}); status != 403 {
		t.Fatalf("provider app must not borrow tenant app create authority: status=%d", status)
	}
	headers := map[string]string{"X-Kapsora-App": "provider"}
	path := "/api/v1/batches/payer-options?providerOrganizationId=" + providerA.String()
	code, options, _ := p.request("payercreator", http.MethodGet, path, nil, headers)
	if code != 200 {
		t.Fatalf("create-only choices: status=%d", code)
	}
	items, ok := options["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("expected exactly the linked provider payer; items=%v", options["items"])
	}
	choice, ok := items[0].(map[string]any)
	if !ok || len(choice) != 2 || choice["id"] != payer.String() || choice["displayName"] != "Historical sponsor payer" {
		t.Fatalf("minimal payer projection: %v", choice)
	}
	for _, route := range []string{"/api/v1/organizations/", "/api/v1/contracts/", "/api/v1/invoices/"} {
		if status, _, _ := p.request("payercreator", http.MethodGet, route, nil, headers); status != 403 {
			t.Fatalf("create-only protected read %s: status=%d", route, status)
		}
	}
	if status, _, _ := p.request("ungranted", http.MethodGet, path, nil, headers); status != 403 {
		t.Fatalf("ungranted options status=%d", status)
	}
	if status, _, _ := p.request("payercreator", http.MethodGet,
		"/api/v1/batches/payer-options?providerOrganizationId="+outsideProvider.String(), nil, headers); status != 403 {
		t.Fatalf("foreign provider options status=%d", status)
	}
	body := map[string]any{"providerOrganizationId": providerA.String(), "payerOrganizationId": payer.String(),
		"domainCode": "CARE", "currencyCode": "EUR", "periodFrom": "2026-03-15", "periodTo": "2026-03-31"}
	createHeaders := map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "payer-create-review-stable-key"}
	code, created, _ := p.request("payercreator", http.MethodPost, "/api/v1/batches/", body, createHeaders)
	if code != 201 || created["payerOrganizationId"] != payer.String() || created["payerName"] != "Historical sponsor payer" {
		t.Fatalf("create-only named receipt: status=%d payer=%v name=%v", code, created["payerOrganizationId"], created["payerName"])
	}
	batchID := hf013nID(t, created, "id")
	if status, _, _ := p.request("payercreator", http.MethodGet, "/api/v1/batches/"+batchID.String(), nil, headers); status != 403 {
		t.Fatalf("create receipt must not grant batch reads: status=%d", status)
	}
	code, replayed, replayHeaders := p.request("payercreator", http.MethodPost, "/api/v1/batches/", body, createHeaders)
	if code != 201 || replayHeaders.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(created, replayed) {
		t.Fatalf("exact authorized replay: status=%d", code)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	code, _, _ = p.request("payercreator", http.MethodPost, "/api/v1/batches/", body, createHeaders)
	if code != 403 {
		t.Fatalf("revoked A scope must not reveal stored A create receipt: status=%d", code)
	}
	var count int
	if err = p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM billing.batch WHERE tenant_id=$1 AND id=$2`, p.tenant, batchID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("replay must retain exactly one batch: count=%d err=%v", count, err)
	}
	p.restoreScopedGrant(p.actors["payercreator"].member, role, providerA)
	code, replayed, replayHeaders = p.request("payercreator", http.MethodPost, "/api/v1/batches/", body, createHeaders)
	if code != 201 || replayHeaders.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(created, replayed) {
		t.Fatalf("restored provider scope exact replay: status=%d", code)
	}
	p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='batch.create'`, p.tenant, role)
	if code, _, _ = p.request("payercreator", http.MethodPost, "/api/v1/batches/", body, createHeaders); code != 403 {
		t.Fatalf("revoked permission must not reveal stored receipt: status=%d", code)
	}
	// IDs are runtime fixture values: no bank identifier participates in either contract.
	if batchID == uuid.Nil {
		t.Fatal("missing created fixture identity")
	}
}

// Independent L9 proof: grants persist separately, so a read for B must never
// authorize A's financial commands against B (or widen A's independent reads).
func TestBillingOperationScopesAuthenticatedIsolation(t *testing.T) {
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec([]byte("billing-operation-review-key-32bytes"))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, billing: svc, limiter: ratelimit.NewPostgres(p.h.App)})
	providerA := p.h.CreateTenantOrganization(p.tenant, "Operation provider A", "PROVIDER")
	providerB := p.h.CreateTenantOrganization(p.tenant, "Operation provider B", "PROVIDER")
	var invoiceA, invoiceB, batchA, batchB uuid.UUID
	for i, provider := range []uuid.UUID{providerA, providerB} {
		invoice, batch := &invoiceA, &batchA
		if i == 1 {
			invoice, batch = &invoiceB, &batchB
		}
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.invoice(tenant_id,provider_organization_id,invoice_number,invoice_date,fiscal_year,provider_tax_id_hash,line_extension_amount,tax_amount,payable_amount)
		VALUES($1,$2,$3,'2026-03-15',2026,sha256($2::uuid::text::bytea),1,0,1) RETURNING id`, p.tenant, provider, "OPERATIONS-"+provider.String()).Scan(invoice); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.batch(tenant_id,provider_organization_id,reference,period_from,period_to)
		VALUES($1,$2,$3,'2026-03-01','2026-03-31') RETURNING id`, p.tenant, provider, []string{"IC-202603-AAAAAAAA", "IC-202603-BBBBBBBB"}[i]).Scan(batch); err != nil {
			t.Fatal(err)
		}
	}
	grantA, commandRole := p.scopedConsumerActor("commandAreadB", providerA, providerB, "invoice.manage", "batch.create", "batch.submit", "batch.review")
	readGrantA, readRole := p.scopedConsumerActor("readAcommandB", providerA, providerB, "invoice.read")
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`, readRole, p.tenant, p.actors["commandAreadB"].member, providerB)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`, commandRole, p.tenant, p.actors["readAcommandB"].member, providerB)
	snapshot := func() string {
		t.Helper()
		parts := make([]string, 0, 9)
		for _, table := range []string{"billing.invoice", "billing.invoice_claim", "billing.batch", "billing.batch_invoice", "billing.batch_invoice_adjustment", "claim.adjustment", "system.outbox_event", "workflow.work_item"} {
			var rows string
			if err := p.h.Admin.QueryRow(context.Background(), "SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY r.id),'[]'::jsonb)::text FROM "+table+" r WHERE tenant_id=$1", p.tenant).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			parts = append(parts, rows)
		}
		var successes int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND outcome='SUCCESS' AND (action_code LIKE 'invoice.%' OR action_code LIKE 'batch.%')`, p.tenant).Scan(&successes); err != nil {
			t.Fatal(err)
		}
		return strings.Join(parts, "\n") + string(rune(successes))
	}
	before := snapshot()
	invoicePath := "/api/v1/invoices/" + invoiceB.String()
	batchPath := "/api/v1/batches/" + batchB.String()
	commands := []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, invoicePath + "/allocations", map[string]any{"allocations": []any{}}},
		{http.MethodPost, invoicePath + "/submit", nil},
		{http.MethodPost, invoicePath + "/cancel", nil},
		{http.MethodPut, batchPath + "/invoices", map[string]any{"invoiceIds": []any{}}},
		{http.MethodPost, batchPath + "/submit", nil},
		{http.MethodPost, batchPath + "/invoices/" + invoiceB.String() + "/review", map[string]any{"decision": "ACCEPT"}},
		{http.MethodPost, batchPath + "/decide", nil},
	}
	for _, command := range commands {
		status, _, _ := p.request("commandAreadB", command.method, command.path, command.body, map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": uuid.NewString()})
		if status != 404 {
			t.Fatalf("unrelated B read widened A command %s: status=%d", command.path, status)
		}
	}
	headers := map[string]string{"X-Kapsora-App": "provider"}
	for _, path := range []string{invoicePath, invoicePath + "/versions", batchPath, batchPath + "/summary", batchPath + "/invoice-candidates"} {
		status, _, _ := p.request("readAcommandB", http.MethodGet, path, nil, headers)
		if status != 404 {
			t.Fatalf("unrelated B commands widened A read %s: status=%d", path, status)
		}
	}
	for _, path := range []string{"/api/v1/invoices/", "/api/v1/batches/"} {
		status, page, _ := p.request("readAcommandB", http.MethodGet, path+"?providerOrganizationId="+providerB.String(), nil, headers)
		items, ok := page["items"].([]any)
		if status != 200 || !ok || len(items) != 0 {
			t.Fatalf("foreign filtered list %s: status=%d items=%v", path, status, page["items"])
		}
	}
	if after := snapshot(); after != before {
		t.Fatal("denied reads/commands changed financial rows, allocations, adjustments, successful audit, outbox or work items")
	}
	// A genuine operation grant succeeds even without invoice.read for A.
	putHeaders := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "operation-membership-authorized"}
	putBody := map[string]any{"invoiceIds": []any{}}
	status, memberReceipt, _ := p.request("commandAreadB", http.MethodPut, "/api/v1/batches/"+batchA.String()+"/invoices", putBody, putHeaders)
	if status != 200 {
		t.Fatalf("A create authority must permit A membership without A read: %d", status)
	}
	cancelHeaders := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "operation-cancel-authorized"}
	status, cancelReceipt, _ := p.request("commandAreadB", http.MethodPost, "/api/v1/invoices/"+invoiceA.String()+"/cancel", nil, cancelHeaders)
	if status != 200 || cancelReceipt["status"] != "CANCELLED" {
		t.Fatalf("A manage cancellation status=%d body=%v", status, cancelReceipt)
	}
	// An independent read grant continues to expose its own A objects.
	for _, path := range []string{"/api/v1/invoices/" + invoiceA.String(), "/api/v1/batches/" + batchA.String()} {
		if status, _, _ := p.request("readAcommandB", http.MethodGet, path, nil, headers); status != 200 {
			t.Fatalf("authorized A read %s status=%d", path, status)
		}
	}
	// Keep the command permissions for B while withdrawing A: the replay gate
	// must check resource scope, not merely whether the actor still has a permission.
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`, commandRole, p.tenant, p.actors["commandAreadB"].member, providerB)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	afterValid := snapshot()
	for _, replay := range []struct {
		method, path string
		body         any
		headers      map[string]string
		receipt      map[string]any
	}{
		{http.MethodPut, "/api/v1/batches/" + batchA.String() + "/invoices", putBody, putHeaders, memberReceipt},
		{http.MethodPost, "/api/v1/invoices/" + invoiceA.String() + "/cancel", nil, cancelHeaders, cancelReceipt},
	} {
		if status, _, _ := p.request("commandAreadB", replay.method, replay.path, replay.body, replay.headers); status != 404 {
			t.Fatalf("revoked operation replay status=%d", status)
		}
	}
	if after := snapshot(); after != afterValid {
		t.Fatal("revoked replay produced financial effects")
	}
	p.restoreScopedGrant(p.actors["commandAreadB"].member, commandRole, providerA)
	for _, replay := range []struct {
		method, path string
		body         any
		headers      map[string]string
		receipt      map[string]any
	}{
		{http.MethodPut, "/api/v1/batches/" + batchA.String() + "/invoices", putBody, putHeaders, memberReceipt},
		{http.MethodPost, "/api/v1/invoices/" + invoiceA.String() + "/cancel", nil, cancelHeaders, cancelReceipt},
	} {
		status, body, headers := p.request("commandAreadB", replay.method, replay.path, replay.body, replay.headers)
		if status != 200 || headers.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(body, replay.receipt) {
			t.Fatalf("restored operation exact replay status=%d", status)
		}
	}
	if after := snapshot(); after != afterValid {
		t.Fatal("authorized replay duplicated financial effects")
	}
	// Tenant-wide read authority is not narrowed by an unrelated B command grant,
	// and remains unavailable through the provider app lens.
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='TENANT',scope_id=NULL WHERE id=$1`, readGrantA)
	for _, path := range []string{"/api/v1/invoices/" + invoiceA.String(), "/api/v1/invoices/" + invoiceB.String(), "/api/v1/batches/" + batchA.String(), "/api/v1/batches/" + batchB.String()} {
		if status, _, _ := p.request("readAcommandB", http.MethodGet, path, nil, map[string]string{"X-Kapsora-App": ""}); status != 200 {
			t.Fatalf("genuine tenant read narrowed by B command %s: status=%d", path, status)
		}
		if status, _, _ := p.request("readAcommandB", http.MethodGet, path, nil, headers); status != 403 {
			t.Fatalf("provider app borrowed tenant read %s: status=%d", path, status)
		}
	}
}

func TestInvoicePayerContextAuthenticatedCreateEditAndReplay(t *testing.T) {
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec([]byte("invoice-payer-review-cursor-key-32bytes"))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident,
		billing: svc, limiter: ratelimit.NewPostgres(p.h.App)})
	providerA := p.h.CreateTenantOrganization(p.tenant, "Invoice payer provider A", "PROVIDER")
	providerB := p.h.CreateTenantOrganization(p.tenant, "Invoice payer provider B", "PROVIDER")
	payer := p.h.CreateTenantOrganization(p.tenant, "Manual sponsor invoice payer", "SPONSOR")
	p.h.AdminExec(`UPDATE directory.organization org SET tax_number_cipher=decode('00','hex'),
		tax_number_hash=sha256(rel.id::text::bytea) FROM directory.tenant_organization rel
		WHERE rel.tenant_id=$1 AND rel.id IN($2,$3) AND rel.organization_id=org.id`, p.tenant, providerA, providerB)
	grantA, role := p.scopedConsumerActor("invoicepayercreator", providerA, providerB, "invoice.manage")
	_, mixedRole := p.scopedConsumerActor("mixedinvoicepayer", providerA, providerB, "invoice.manage")
	var readerRole uuid.UUID
	if err = p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'INVOICE_PAYER_READ_B','Unrelated invoice B read') RETURNING id`, p.tenant).Scan(&readerRole); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'invoice.read')`, p.tenant, readerRole)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND role_id=$4 AND scope_id=$5`,
		readerRole, p.tenant, p.actors["mixedinvoicepayer"].member, mixedRole, providerB)
	headers := map[string]string{"X-Kapsora-App": "provider"}
	lookup := "/api/v1/invoices/payer-options?providerOrganizationId="
	if code, _, _ := p.request("invoicepayercreator", http.MethodGet, lookup+providerA.String(), nil, headers); code != 200 {
		t.Fatalf("invoice.manage-only option read: status=%d", code)
	}
	if code, _, _ := p.request("mixedinvoicepayer", http.MethodGet, lookup+providerB.String(), nil, headers); code != 403 {
		t.Fatalf("B read must not borrow A manage for payer options: status=%d", code)
	}
	bodyFor := func(provider uuid.UUID, number string) map[string]any {
		return map[string]any{"providerOrganizationId": provider.String(), "payerOrganizationId": payer.String(),
			"domainCode": "CARE", "currencyCode": "EUR", "invoiceNumber": number, "invoiceDate": "2026-03-15",
			"lineExtensionAmount": "1", "taxAmount": "0", "payableAmount": "1"}
	}
	if code, _, _ := p.request("mixedinvoicepayer", http.MethodPost, "/api/v1/invoices/",
		bodyFor(providerB, "ISOLATED-DENIED-B"), map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "invoice-mixed-denied-key"}); code != 403 {
		t.Fatalf("B read must not borrow A manage for create: status=%d", code)
	}
	body := bodyFor(providerA, "ISOLATED-NAMED-PAYER")
	createHeaders := map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "invoice-payer-create-stable-key"}
	code, created, createdHeaders := p.request("invoicepayercreator", http.MethodPost, "/api/v1/invoices/", body, createHeaders)
	if code != 201 || created["payerOrganizationId"] != payer.String() || created["payerName"] != "Manual sponsor invoice payer" {
		t.Fatalf("named invoice creation: status=%d payer=%v name=%v", code, created["payerOrganizationId"], created["payerName"])
	}
	invoiceID := hf013nID(t, created, "id")
	invoicePath := "/api/v1/invoices/" + invoiceID.String()
	if status, _, _ := p.request("invoicepayercreator", http.MethodGet, invoicePath, nil, headers); status != 403 {
		t.Fatalf("manage-only receipt must not grant invoice reads: status=%d", status)
	}
	patchBody := map[string]any{"payerOrganizationId": nil}
	patchHeaders := map[string]string{"X-Kapsora-App": "provider", "Content-Type": "application/merge-patch+json",
		"Idempotency-Key": "invoice-payer-clear-stable-key", "If-Match": createdHeaders.Get("ETag")}
	code, cleared, _ := p.request("invoicepayercreator", http.MethodPatch, invoicePath, patchBody, patchHeaders)
	if code != 200 || cleared["payerOrganizationId"] != nil || cleared["payerName"] != nil {
		t.Fatalf("explicit named-to-null draft edit: status=%d payer=%v name=%v", code, cleared["payerOrganizationId"], cleared["payerName"])
	}
	if code, replayed, replayHeaders := p.request("invoicepayercreator", http.MethodPatch, invoicePath, patchBody, patchHeaders); code != 200 || replayHeaders.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(cleared, replayed) {
		t.Fatalf("exact draft edit replay: status=%d", code)
	}
	var otherInvoice uuid.UUID
	if err = p.h.Admin.QueryRow(context.Background(), `INSERT INTO billing.invoice(tenant_id,provider_organization_id,
		invoice_number,invoice_date,fiscal_year,provider_tax_id_hash,line_extension_amount,tax_amount,payable_amount)
		VALUES($1,$2,'ISOLATED-EXISTING-B','2026-03-15',2026,sha256($2::uuid::text::bytea),1,0,1) RETURNING id`, p.tenant, providerB).Scan(&otherInvoice); err != nil {
		t.Fatal(err)
	}
	deniedPatchStatus, _, _ := p.request("mixedinvoicepayer", http.MethodPatch, "/api/v1/invoices/"+otherInvoice.String(), patchBody,
		map[string]string{"X-Kapsora-App": "provider", "Content-Type": "application/merge-patch+json", "Idempotency-Key": "invoice-mixed-patch-denied", "If-Match": `"1"`})
	if deniedPatchStatus != 404 {
		t.Fatalf("B read must not borrow A manage for draft patch: status=%d", deniedPatchStatus)
	}
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type,scope_id)
		VALUES($1,$2,$3,'ORGANIZATION',$4)`, p.tenant, p.actors["ungranted"].member, role, providerA)
	for _, actor := range []string{"ungranted", "mixedinvoicepayer"} {
		for _, target := range []uuid.UUID{otherInvoice, uuid.New()} {
			status, problem, _ := p.request(actor, http.MethodPatch, "/api/v1/invoices/"+target.String(), patchBody,
				map[string]string{"X-Kapsora-App": "provider", "Content-Type": "application/merge-patch+json",
					"Idempotency-Key": "invoice-hidden-resource-" + target.String(), "If-Match": `"1"`})
			if status != 404 || problem["code"] != "INVOICE_NOT_FOUND" {
				t.Fatalf("foreign and unknown invoice existence must remain hidden: status=%d code=%v", status, problem["code"])
			}
		}
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	if code, _, _ = p.request("invoicepayercreator", http.MethodPost, "/api/v1/invoices/", body, createHeaders); code != 403 {
		t.Fatalf("revoked A manage must not reveal creation receipt: status=%d", code)
	}
	if code, _, _ = p.request("invoicepayercreator", http.MethodPatch, invoicePath, patchBody, patchHeaders); code != 404 {
		t.Fatalf("revoked A manage must not reveal draft edit receipt: status=%d", code)
	}
	p.restoreScopedGrant(p.actors["invoicepayercreator"].member, role, providerA)
	if code, replayed, replayHeaders := p.request("invoicepayercreator", http.MethodPost, "/api/v1/invoices/", body, createHeaders); code != 201 || replayHeaders.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(created, replayed) {
		t.Fatalf("restored A manage creation replay: status=%d", code)
	}
	if code, replayed, replayHeaders := p.request("invoicepayercreator", http.MethodPatch, invoicePath, patchBody, patchHeaders); code != 200 || replayHeaders.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(cleared, replayed) {
		t.Fatalf("restored A manage patch replay: status=%d", code)
	}
	var rows, version int
	if err = p.h.Admin.QueryRow(context.Background(), `SELECT count(*),max(row_version) FROM billing.invoice WHERE tenant_id=$1 AND id=$2`, p.tenant, invoiceID).Scan(&rows, &version); err != nil || rows != 1 || version != 2 {
		t.Fatalf("replays must retain one invoice and one header edit: rows=%d version=%d err=%v", rows, version, err)
	}
}
