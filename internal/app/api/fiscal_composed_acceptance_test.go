package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	fiscalapp "github.com/celikbros/kapsora/internal/fiscal/application"
	fiscalmock "github.com/celikbros/kapsora/internal/fiscal/mock"
	fiscalsignature "github.com/celikbros/kapsora/internal/fiscal/signature"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/outbox"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
	workflowapp "github.com/celikbros/kapsora/internal/workflow/application"
	workflowpg "github.com/celikbros/kapsora/internal/workflow/infrastructure/postgres"
)

type fiscalComposedPilot struct {
	p         *hf013nPilot
	documents *documentapp.Service
	responses *fiscalapp.MockResponseService
	inbox     *fiscalapp.Service
	provider  uuid.UUID
}

func newFiscalComposedPilot(t *testing.T) fiscalComposedPilot {
	t.Helper()
	p := newHF013nPilot(t)
	p.cfg.Demo.Enabled = true
	store, err := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir(), MaxUploadBytes: 2 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	codec, err := httpx.NewCursorCodec([]byte("fiscal-composed-acceptance-cursor-key"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: codec, Logger: p.logger, RefreshContextTx: p.ident.currentContextTx, DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New())})
	if err != nil {
		t.Fatal(err)
	}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App, Repo: documentpg.New(), Store: store, Scanner: fiscalAcceptanceScanner{}, Audit: auditpg.New(), Cursors: codec, Logger: p.logger, Storage: documentapp.Storage{Local: true, MaxUploadBytes: 2 << 20}, InvoiceAuthority: billing, RefreshContextTx: p.ident.currentContextTx})
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := fiscalapp.New(p.h.App, documents, p.ident.currentContextTx, auditpg.New(), billing)
	if err != nil {
		t.Fatal(err)
	}
	mailbox, err := fiscalapp.NewMailboxService(inbox, &fiscalmock.Adapter{Pool: p.h.App, Cursors: codec}, nil, codec)
	if err != nil {
		t.Fatal(err)
	}
	signatures, err := fiscalapp.NewSignatureEvidenceService(inbox, fiscalsignature.New(), true)
	if err != nil {
		t.Fatal(err)
	}
	responses, err := fiscalapp.NewMockResponseService(inbox, &fiscalmock.ResponseAdapter{Pool: p.h.App}, identitypg.NewFiscalActorAuthority(p.h.App), func() bool { return true }, nil)
	if err != nil {
		t.Fatal(err)
	}
	matching, err := fiscalapp.NewSyntheticMatchService(inbox, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	sla, err := fiscalapp.NewMockSLAService(inbox, workflowapp.FiscalDueRepository{}, func() bool { return true }, nil)
	if err != nil {
		t.Fatal(err)
	}
	mailbox.AttachMockSLA(sla)
	responses.AttachMockSLA(sla)
	workflows, err := workflowapp.New(workflowapp.Deps{Pool: p.h.App, Repo: workflowpg.New(), Audit: auditpg.New(), Cursors: codec, Logger: p.logger, RefreshContext: p.ident.currentExportContext})
	if err != nil {
		t.Fatal(err)
	}
	workflows.AttachFiscalVisibility(sla)
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, documents: documents, billing: billing, workflows: workflows, fiscal: inbox, fiscalMailbox: mailbox, fiscalSignature: signatures, fiscalResponse: responses, fiscalMatching: matching, fiscalMatchCursors: codec, fiscalSLA: sla, limiter: ratelimit.NewPostgres(p.h.App)})
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id) SELECT $1,$2,id FROM iam.role WHERE tenant_id=$1 AND code='FINANCIAL_REVIEWER'`, p.tenant, p.actors["reader"].member)
	p.grant(p.tenant, p.actors["reader"].member, "FISCAL_COMPOSED_MAKER", []string{fiscalapp.PermissionMockManage, fiscalapp.PermissionMockResponsePrepare, fiscalapp.PermissionSignatureVerify})
	p.grant(p.tenant, p.actors["ungranted"].member, "FISCAL_COMPOSED_CHECKER", []string{fiscalapp.PermissionMockManage, fiscalapp.PermissionMockResponseApprove, fiscalapp.PermissionRead, "document.read"})
	return fiscalComposedPilot{p: p, documents: documents, responses: responses, inbox: inbox, provider: p.h.CreateTenantOrganization(p.tenant, "Synthetic composed provider", "PROVIDER")}
}

func (f fiscalComposedPilot) request(t *testing.T, actor, method, path string, body any, headers map[string]string, want int) (map[string]any, http.Header) {
	t.Helper()
	code, out, h := f.p.request(actor, method, path, body, headers)
	if code != want {
		t.Fatalf("%s %s (%s): %d want %d: %v", method, path, actor, code, want, out)
	}
	return out, h
}

func commandHeaders(version string) map[string]string {
	return map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": version}
}

func (f fiscalComposedPilot) upload(t *testing.T, raw []byte) string {
	t.Helper()
	u, _ := f.request(t, "reader", "POST", "/api/v1/documents/", map[string]any{"originalFilename": "synthetic-fiscal.xml", "contentType": "application/xml", "byteSize": len(raw), "ownerOrganizationId": f.provider.String()}, commandHeaders(""), 201)
	id := u["document"].(map[string]any)["id"].(string)
	req := httptest.NewRequest("PUT", "/api/v1/documents/"+id+"/bytes", bytes.NewReader(raw))
	req.AddCookie(f.p.actors["reader"].cookie)
	req.Header.Set("X-CSRF-Token", f.p.actors["reader"].csrf)
	req.Header.Set("X-Tenant-ID", f.p.tenant.String())
	req.Header.Set("X-Kapsora-App", "backoffice")
	req.Header.Set("Content-Type", "application/xml")
	w := httptest.NewRecorder()
	f.p.router.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("source upload: %d %s", w.Code, w.Body.String())
	}
	hash := sha256.Sum256(raw)
	f.request(t, "reader", "POST", "/api/v1/documents/"+id+"/complete", map[string]any{"byteSize": len(raw), "sha256": hex.EncodeToString(hash[:])}, commandHeaders(""), 200)
	if _, err := f.documents.ScanObject(t.Context(), f.p.tenant, uuid.MustParse(id)); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestFiscalSignatureComposedAuthenticatedJourney(t *testing.T) {
	f := newFiscalComposedPilot(t)
	capability, _ := f.request(t, "reader", "GET", "/api/v1/fiscal/signature-capability", nil, nil, 200)
	if capability["enabled"] != true || capability["evaluationTimeIsCurrent"] != false {
		t.Fatalf("synthetic policy metadata: %v", capability)
	}
	raw, err := fiscalsignature.SyntheticSignedInvoice()
	if err != nil {
		t.Fatal(err)
	}
	doc := f.upload(t, raw)
	item, h := f.request(t, "reader", "POST", "/api/v1/fiscal/inbox/", map[string]any{"documentId": doc, "providerOrganizationId": f.provider.String()}, commandHeaders(""), 201)
	path := "/api/v1/fiscal/inbox/" + item["id"].(string)
	version := h.Get("ETag")
	if version == "" {
		_, h = f.request(t, "reader", "GET", path, nil, nil, 200)
		version = h.Get("ETag")
	}
	checkPath := path + "/signature-verification"
	f.request(t, "reader", "POST", checkPath, map[string]any{}, commandHeaders(""), 428)
	badCSRF := commandHeaders(version)
	badCSRF["X-CSRF-Token"] = ""
	f.request(t, "reader", "POST", checkPath, map[string]any{}, badCSRF, 403)
	headers := commandHeaders(version)
	view, _ := f.request(t, "reader", "POST", checkPath, map[string]any{}, headers, 200)
	e := view["evidence"].(map[string]any)
	if e["integrity"] != "PASS" || e["signer"] != "PASS" || e["revocation"] != "NOT_CHECKED" || e["trustDomain"] != "SYNTHETIC_TEST" || e["fixtureSha256"] != fiscalsignature.SyntheticSignedInvoiceSHA256 {
		t.Fatalf("signature evidence: %v", e)
	}
	_, replayed := f.request(t, "reader", "POST", checkPath, map[string]any{}, headers, 200)
	if replayed.Get("Idempotent-Replayed") != "true" {
		t.Fatal("signature receipt not replayed")
	}
	read, _ := f.request(t, "ungranted", "GET", checkPath, nil, nil, 200)
	if read["evidence"].(map[string]any)["id"] != e["id"] {
		t.Fatal("checker evidence differs")
	}
	f.request(t, "ungranted", "POST", checkPath, map[string]any{}, commandHeaders(version), 403)
	detail, _ := f.request(t, "reader", "GET", path, nil, nil, 200)
	if detail["item"].(map[string]any)["trustStatus"] != "PARSED_UNVERIFIED" || detail["item"].(map[string]any)["invoiceId"] != nil {
		t.Fatal("signature promoted fiscal trust or created invoice")
	}
	f.p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND permission_code='document.read' AND role_id IN(SELECT id FROM iam.role WHERE tenant_id=$1 AND code='FISCAL_COMPOSED_CHECKER')`, f.p.tenant)
	f.request(t, "ungranted", "GET", checkPath, nil, nil, 404)
	f.p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND permission_code='fiscal.signature.verify' AND role_id IN(SELECT id FROM iam.role WHERE tenant_id=$1 AND code='FISCAL_COMPOSED_MAKER')`, f.p.tenant)
	f.request(t, "reader", "POST", checkPath, map[string]any{}, headers, 403)
}

func TestFiscalResponseComposedMakerCheckerOutbox(t *testing.T) {
	f := newFiscalComposedPilot(t)
	financialBefore, err := dbtest.TenantFinancialFingerprint(t.Context(), f.p.h.Admin, f.p.tenant)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err := fiscalmock.Lookup("invoice-2")
	if err != nil {
		t.Fatal(err)
	}
	doc := f.upload(t, raw)
	box, h := f.request(t, "reader", "POST", "/api/v1/fiscal/mock-mailboxes/", map[string]any{"providerOrganizationId": f.provider.String()}, commandHeaders(""), 201)
	boxPath := "/api/v1/fiscal/mock-mailboxes/" + box["id"].(string)
	f.request(t, "reader", "POST", boxPath+"/entries", map[string]any{"fixtureKey": "invoice-2", "documentId": doc}, commandHeaders(h.Get("ETag")), 200)
	_, h = f.request(t, "reader", "GET", boxPath, nil, nil, 200)
	f.request(t, "reader", "POST", boxPath+"/runs", map[string]any{"pageSize": 2}, commandHeaders(h.Get("ETag")), 200)
	boxDetail, _ := f.request(t, "reader", "GET", boxPath, nil, nil, 200)
	inboxID := boxDetail["entries"].([]any)[0].(map[string]any)["inboxId"].(string)
	path := "/api/v1/fiscal/inbox/" + inboxID
	_, h = f.request(t, "reader", "GET", path, nil, nil, 200)
	responsePath := path + "/mock-response"
	availability, _ := f.request(t, "reader", "GET", responsePath, nil, nil, 200)
	if availability["eligible"] != true || availability["response"] != nil {
		t.Fatalf("response eligibility: %v", availability)
	}
	content := map[string]any{"decision": "REJECT", "reasonCode": "SYNTHETIC_MISMATCH", "reasonText": "Synthetic invoice comparison exercise"}
	f.request(t, "ungranted", "POST", responsePath, content, commandHeaders(h.Get("ETag")), 403)
	response, h := f.request(t, "reader", "POST", responsePath, content, commandHeaders(h.Get("ETag")), 201)
	id := response["id"].(string)
	commandPath := responsePath + "/" + id
	_, h = f.request(t, "reader", "POST", commandPath+"/submit", map[string]any{}, commandHeaders(h.Get("ETag")), 200)
	f.request(t, "reader", "POST", commandPath+"/approve", map[string]any{}, commandHeaders(h.Get("ETag")), 403)
	headers := commandHeaders(h.Get("ETag"))
	approved, _ := f.request(t, "ungranted", "POST", commandPath+"/approve", map[string]any{}, headers, 200)
	if approved["status"] != "APPROVED" {
		t.Fatalf("approval: %v", approved)
	}
	_, replayed := f.request(t, "ungranted", "POST", commandPath+"/approve", map[string]any{}, headers, 200)
	if replayed.Get("Idempotent-Replayed") != "true" {
		t.Fatal("approval receipt not replayed")
	}
	dispatcher := outbox.New(f.p.h.App, outbox.Options{Logger: f.p.logger})
	dispatcher.Handle(documentapp.ScanRequestedEvent, f.documents.HandleScanRequested)
	dispatcher.Handle(fiscalapp.MockResponseOutboxType, f.responses.HandleMockResponseApproved)
	if _, err = dispatcher.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, _ := f.request(t, "ungranted", "GET", responsePath, nil, nil, 200)
	ack := current["response"].(map[string]any)
	if ack["status"] != "ACKNOWLEDGED" || ack["receiptId"] == nil {
		t.Fatalf("actual outbox acknowledgement: %v", ack)
	}
	// Reconstruct the sender against the same durable state to model restart.
	restarted, err := fiscalapp.NewMockResponseService(f.inbox, &fiscalmock.ResponseAdapter{Pool: f.p.h.App}, identitypg.NewFiscalActorAuthority(f.p.h.App), func() bool { return true }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = restarted.DispatchMockResponse(t.Context(), f.p.tenant, uuid.MustParse(id)); err != nil {
		t.Fatal(err)
	}
	var receipts, money int
	if err = f.p.h.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM fiscal.mock_response_adapter_receipt WHERE tenant_id=$1),(SELECT count(*) FROM billing.invoice WHERE tenant_id=$1)+(SELECT count(*) FROM claim.claim WHERE tenant_id=$1)+(SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1)`, f.p.tenant).Scan(&receipts, &money); err != nil || receipts != 1 || money != 0 {
		t.Fatalf("repeat/financial invariant: receipts=%d money=%d %v", receipts, money, err)
	}
	financialAfter, err := dbtest.TenantFinancialFingerprint(t.Context(), f.p.h.Admin, f.p.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(financialBefore, financialAfter) {
		t.Fatalf("synthetic response changed financial rows: before=%+v after=%+v", financialBefore, financialAfter)
	}
	f.p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND permission_code='fiscal.mock.response.approve' AND role_id IN(SELECT id FROM iam.role WHERE tenant_id=$1 AND code='FISCAL_COMPOSED_CHECKER')`, f.p.tenant)
	f.request(t, "ungranted", "POST", commandPath+"/approve", map[string]any{}, headers, 403)
}

func TestFiscalMatchingComposedUploadedSources(t *testing.T) {
	f := newFiscalComposedPilot(t)
	financialBefore, err := dbtest.TenantFinancialFingerprint(t.Context(), f.p.h.Admin, f.p.tenant)
	if err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/fiscal/mock-match-cohorts/"
	catalog, _ := f.request(t, "reader", "GET", "/api/v1/fiscal/mock-match-catalog", nil, nil, 200)
	if len(catalog["items"].([]any)) != 2 {
		t.Fatal("fixed synthetic scenarios missing")
	}
	f.request(t, "ungranted", "GET", "/api/v1/fiscal/mock-match-catalog", nil, nil, 403)
	createBody := map[string]any{"providerOrganizationId": f.provider.String(), "scenarioKey": "synthetic-match-small-v1"}
	createHeaders := commandHeaders("")
	cohort, h := f.request(t, "reader", "POST", base, createBody, createHeaders, 201)
	path := base + cohort["id"].(string)
	f.request(t, "reader", "POST", path+"/seal", map[string]any{}, commandHeaders(h.Get("ETag")), 409)
	for i := range 4 {
		r := httptest.NewRequest("GET", "/api/v1/fiscal/mock-match-fixtures/synthetic-match-small-v1/"+strconv.Itoa(i), nil)
		r.AddCookie(f.p.actors["reader"].cookie)
		r.Header.Set("X-Tenant-ID", f.p.tenant.String())
		r.Header.Set("X-Kapsora-App", "backoffice")
		w := httptest.NewRecorder()
		f.p.router.ServeHTTP(w, r)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("fixed specimen download: %d %s", w.Code, w.Body.String())
		}
		doc := f.upload(t, w.Body.Bytes())
		item, _ := f.request(t, "reader", "POST", "/api/v1/fiscal/inbox/", map[string]any{"documentId": doc, "providerOrganizationId": f.provider.String()}, commandHeaders(""), 201)
		_, h = f.request(t, "reader", "GET", path, nil, nil, 200)
		body := map[string]any{"sequence": i, "documentId": doc, "inboxId": item["id"]}
		if i == 0 {
			f.request(t, "reader", "POST", path+"/sources", body, commandHeaders(""), 428)
		}
		cohort, h = f.request(t, "reader", "POST", path+"/sources", body, commandHeaders(h.Get("ETag")), 200)
	}
	if cohort["enrolledCount"] != float64(4) {
		t.Fatalf("source enrollment: %v", cohort)
	}
	f.request(t, "reader", "POST", path+"/seal", map[string]any{}, commandHeaders(`"1"`), 412)
	_, h = f.request(t, "reader", "POST", path+"/seal", map[string]any{}, commandHeaders(h.Get("ETag")), 200)
	runHeaders := commandHeaders(h.Get("ETag"))
	run, _ := f.request(t, "reader", "POST", path+"/runs", map[string]any{}, runHeaders, 200)
	if run["status"] != "COMPLETE" || run["nextSequence"] != float64(4) || run["matchedCount"] != float64(1) || run["ambiguousCount"] != float64(1) || run["unknownProviderCount"] != float64(1) || run["unmatchedCount"] != float64(1) {
		t.Fatalf("small whole-cohort outcomes: %v", run)
	}
	_, replay := f.request(t, "reader", "POST", path+"/runs", map[string]any{}, runHeaders, 200)
	if replay.Get("Idempotent-Replayed") != "true" {
		t.Fatal("completed matching receipt not replayed")
	}
	cohort, _ = f.request(t, "reader", "GET", path, nil, nil, 200)
	if cohort["latestRunId"] != run["id"] || cohort["state"] != "COMPLETE" {
		t.Fatalf("reload cannot recover run: %v", cohort)
	}
	runPath := "/api/v1/fiscal/mock-match-runs/" + run["id"].(string)
	f.request(t, "reader", "GET", runPath, nil, nil, 200)
	page, _ := f.request(t, "reader", "GET", runPath+"/traces?limit=2", nil, nil, 200)
	if len(page["items"].([]any)) != 2 || page["nextCursor"] == nil {
		t.Fatalf("trace page: %v", page)
	}
	cursor := page["nextCursor"].(string)
	next, _ := f.request(t, "reader", "GET", runPath+"/traces?limit=2&cursor="+url.QueryEscape(cursor), nil, nil, 200)
	if len(next["items"].([]any)) != 2 || next["nextCursor"] != nil {
		t.Fatalf("trace continuation: %v", next)
	}
	f.request(t, "reader", "GET", runPath+"/traces?limit=2&outcome=AMBIGUOUS&cursor="+url.QueryEscape(cursor), nil, nil, 400)
	var money, traces int
	if err := f.p.h.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM billing.invoice WHERE tenant_id=$1)+(SELECT count(*) FROM claim.claim WHERE tenant_id=$1)+(SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1),(SELECT count(*) FROM fiscal.synthetic_match_trace WHERE tenant_id=$1)`, f.p.tenant).Scan(&money, &traces); err != nil || money != 0 || traces != 4 {
		t.Fatalf("synthetic matching financial/trace invariant: money=%d traces=%d %v", money, traces, err)
	}
	financialAfter, err := dbtest.TenantFinancialFingerprint(t.Context(), f.p.h.Admin, f.p.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(financialBefore, financialAfter) {
		t.Fatalf("synthetic matching changed financial rows: before=%+v after=%+v", financialBefore, financialAfter)
	}
	f.p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND permission_code='document.read'`, f.p.tenant)
	f.request(t, "reader", "GET", path, nil, nil, 404)
	f.request(t, "reader", "GET", runPath+"/traces?limit=2", nil, nil, 404)
	f.request(t, "reader", "POST", base, createBody, createHeaders, 404)
	f.request(t, "reader", "POST", path+"/runs", map[string]any{}, runHeaders, 404)
}

func TestFiscalSLAComposedClockAndWorklist(t *testing.T) {
	f := newFiscalComposedPilot(t)
	fixture, raw, err := fiscalmock.Lookup("invoice-2")
	if err != nil {
		t.Fatal(err)
	}
	doc := f.upload(t, raw)
	box, h := f.request(t, "reader", "POST", "/api/v1/fiscal/mock-mailboxes/", map[string]any{"providerOrganizationId": f.provider.String()}, commandHeaders(""), 201)
	boxPath := "/api/v1/fiscal/mock-mailboxes/" + box["id"].(string)
	f.request(t, "reader", "POST", boxPath+"/entries", map[string]any{"fixtureKey": "invoice-2", "documentId": doc}, commandHeaders(h.Get("ETag")), 200)
	_, h = f.request(t, "reader", "GET", boxPath, nil, nil, 200)
	f.request(t, "reader", "POST", boxPath+"/runs", map[string]any{"pageSize": 2}, commandHeaders(h.Get("ETag")), 200)
	detail, _ := f.request(t, "reader", "GET", boxPath, nil, nil, 200)
	inboxID := detail["entries"].([]any)[0].(map[string]any)["inboxId"].(string)
	inboxPath := "/api/v1/fiscal/inbox/" + inboxID
	sla, _ := f.request(t, "reader", "GET", inboxPath+"/mock-response-sla", nil, nil, 200)
	due := fixture.SyntheticReceivedAt.Add(192 * time.Hour)
	parsedDue, err := time.Parse(time.RFC3339, sla["dueAt"].(string))
	if err != nil || !parsedDue.Equal(due) {
		t.Fatalf("receipt-derived deadline: %v %v", sla, err)
	}
	clock, h := f.request(t, "reader", "GET", boxPath+"/clock", nil, nil, 200)
	initial, err := time.Parse(time.RFC3339, clock["effectiveAt"].(string))
	if err != nil || !initial.Equal(fixture.SyntheticReceivedAt) {
		t.Fatalf("simulator initial instant: %v %v", clock, err)
	}
	listPath := "/api/v1/work-items/?aggregateType=FISCAL_MOCK_RESPONSE&overdue=true"
	before, _ := f.request(t, "reader", "GET", listPath, nil, nil, 200)
	if len(before["items"].([]any)) != 0 {
		t.Fatalf("virtual task prematurely overdue: %v", before)
	}
	advanceBody := map[string]any{"toUtc": due.Format(time.RFC3339)}
	f.request(t, "ungranted", "POST", boxPath+"/clock/advance", advanceBody, commandHeaders(h.Get("ETag")), 403)
	advanceHeaders := commandHeaders(h.Get("ETag"))
	clock, _ = f.request(t, "reader", "POST", boxPath+"/clock/advance", advanceBody, advanceHeaders, 200)
	advanced, err := time.Parse(time.RFC3339, clock["effectiveAt"].(string))
	if err != nil || !advanced.Equal(due) {
		t.Fatalf("virtual advance: %v", clock)
	}
	_, replay := f.request(t, "reader", "POST", boxPath+"/clock/advance", advanceBody, advanceHeaders, 200)
	if replay.Get("Idempotent-Replayed") != "true" {
		t.Fatal("advance receipt not replayed")
	}
	after, _ := f.request(t, "reader", "GET", listPath, nil, nil, 200)
	if len(after["items"].([]any)) != 1 {
		t.Fatalf("virtual deadline absent from overdue worklist: %v", after)
	}
	item := after["items"].([]any)[0].(map[string]any)
	if item["id"] != sla["workItemId"] {
		t.Fatal("SLA source task mismatch")
	}
	if item["clockKind"] != "SYNTHETIC_MAILBOX" || item["syntheticOverdue"] != true {
		t.Fatalf("missing simulator clock projection: %v", item)
	}
	_, h = f.request(t, "reader", "GET", inboxPath, nil, nil, 200)
	response, _ := f.request(t, "reader", "POST", inboxPath+"/mock-response", map[string]any{"decision": "ACCEPT"}, commandHeaders(h.Get("ETag")), 201)
	blocked, _ := f.request(t, "reader", "POST", inboxPath+"/mock-response/"+response["id"].(string)+"/submit", map[string]any{}, commandHeaders(`"`+strconv.Itoa(int(response["rowVersion"].(float64)))+`"`), 409)
	if blocked["code"] != "FISCAL_MOCK_RESPONSE_DEADLINE" {
		t.Fatalf("deadline refusal: %v", blocked)
	}
	f.p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND permission_code='document.read'`, f.p.tenant)
	hidden, _ := f.request(t, "reader", "GET", listPath, nil, nil, 200)
	if len(hidden["items"].([]any)) != 0 {
		t.Fatal("hidden fiscal source leaked through worklist")
	}
	f.request(t, "reader", "GET", "/api/v1/work-items/"+sla["workItemId"].(string), nil, nil, 404)
	f.request(t, "reader", "POST", boxPath+"/clock/advance", advanceBody, advanceHeaders, 404)
}
