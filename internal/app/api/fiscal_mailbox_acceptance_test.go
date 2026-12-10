package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	fiscalapp "github.com/celikbros/kapsora/internal/fiscal/application"
	fiscalmock "github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

func TestFiscalMockAuthenticatedMailbox(t *testing.T) {
	p := newHF013nPilot(t)
	p.cfg.Demo.Enabled = true
	store, err := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir(), MaxUploadBytes: 2 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cursors, err := httpx.NewCursorCodec([]byte("fiscal-mock-authenticated-test-key-32"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, RefreshContextTx: p.ident.currentContextTx, DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New())})
	if err != nil {
		t.Fatal(err)
	}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App, Repo: documentpg.New(), Store: store, Scanner: fiscalAcceptanceScanner{}, Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Storage: documentapp.Storage{Local: true, MaxUploadBytes: 2 << 20}, InvoiceAuthority: billing, RefreshContextTx: p.ident.currentContextTx})
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := fiscalapp.New(p.h.App, documents, p.ident.currentContextTx, auditpg.New(), billing)
	if err != nil {
		t.Fatal(err)
	}
	mailbox, err := fiscalapp.NewMailboxService(inbox, &fiscalmock.Adapter{Pool: p.h.App, Cursors: cursors}, nil, cursors)
	if err != nil {
		t.Fatal(err)
	}
	deps := routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, documents: documents, billing: billing, fiscal: inbox, fiscalMailbox: mailbox, limiter: ratelimit.NewPostgres(p.h.App)}
	p.router = newRouter(deps)
	// The installed financial role has import/document grants, but the synthetic
	// mutation permission is assigned only by this disposable test setup.
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id) SELECT $1,$2,id FROM iam.role WHERE tenant_id=$1 AND code='FINANCIAL_REVIEWER'`, p.tenant, p.actors["reader"].member)
	mockGrant := p.grant(p.tenant, p.actors["reader"].member, "FISCAL_MOCK_TEST", []string{fiscalapp.PermissionMockManage})
	provider := p.h.CreateTenantOrganization(p.tenant, "Mock provider", "PROVIDER")
	request := func(method, path string, body any, headers map[string]string, want int) (map[string]any, http.Header) {
		t.Helper()
		code, out, h := p.request("reader", method, path, body, headers)
		if code != want {
			t.Fatalf("%s %s: got %d want %d: %v", method, path, code, want, out)
		}
		return out, h
	}
	base := "/api/v1/fiscal/mock-mailboxes"
	capability, _ := request("GET", "/api/v1/fiscal/mock-capability", nil, nil, 200)
	if capability["enabled"] != true || len(capability["fixtures"].([]any)) != 5 {
		t.Fatalf("capability: %v", capability)
	}
	fixtureRequest := httptest.NewRequest("GET", "/api/v1/fiscal/mock-fixtures/invoice-1", nil)
	fixtureRequest.AddCookie(p.actors["reader"].cookie)
	fixtureRequest.Header.Set("X-Tenant-ID", p.tenant.String())
	fixtureRequest.Header.Set("X-Kapsora-App", "backoffice")
	fixtureResponse := httptest.NewRecorder()
	p.router.ServeHTTP(fixtureResponse, fixtureRequest)
	_, firstRaw, err := fiscalmock.Lookup("invoice-1")
	if err != nil {
		t.Fatal(err)
	}
	if fixtureResponse.Code != 200 || !bytes.Equal(fixtureResponse.Body.Bytes(), firstRaw) || fixtureResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("fixture download: %d %s", fixtureResponse.Code, fixtureResponse.Body.String())
	}
	createHeaders := map[string]string{"Idempotency-Key": uuid.NewString()}
	created, h := request("POST", base+"/", map[string]any{"providerOrganizationId": provider.String()}, createHeaders, 201)
	boxPath := base + "/" + created["id"].(string)
	version := h.Get("ETag")
	if version == "" {
		t.Fatal("mailbox ETag missing")
	}
	request(http.MethodPatch, boxPath, map[string]any{"enabled": false}, map[string]string{"If-Match": version, "X-CSRF-Token": ""}, 403)
	request(http.MethodPatch, boxPath, map[string]any{"enabled": false}, nil, 428)
	_, replayedH := request("POST", base+"/", map[string]any{"providerOrganizationId": provider.String()}, createHeaders, 201)
	if replayedH.Get("Idempotent-Replayed") != "true" {
		t.Fatal("create receipt not replayed")
	}
	uploaded := map[string]string{}
	upload := func(key string) string {
		t.Helper()
		f, raw, e := fiscalmock.Lookup(key)
		if e != nil {
			t.Fatal(e)
		}
		if id := uploaded[f.SHA256]; id != "" {
			return id
		}
		u, _ := request("POST", "/api/v1/documents/", map[string]any{"originalFilename": key + ".xml", "contentType": "application/xml", "byteSize": len(raw), "ownerOrganizationId": provider.String()}, map[string]string{"Idempotency-Key": uuid.NewString()}, 201)
		id := u["document"].(map[string]any)["id"].(string)
		req := httptest.NewRequest("PUT", "/api/v1/documents/"+id+"/bytes", bytes.NewReader(raw))
		req.AddCookie(p.actors["reader"].cookie)
		req.Header.Set("X-CSRF-Token", p.actors["reader"].csrf)
		req.Header.Set("X-Tenant-ID", p.tenant.String())
		req.Header.Set("X-Kapsora-App", "backoffice")
		req.Header.Set("Content-Type", "application/xml")
		w := httptest.NewRecorder()
		p.router.ServeHTTP(w, req)
		if w.Code != 204 {
			t.Fatalf("upload bytes: %d %s", w.Code, w.Body.String())
		}
		sum := sha256.Sum256(raw)
		request("POST", "/api/v1/documents/"+id+"/complete", map[string]any{"byteSize": len(raw), "sha256": hex.EncodeToString(sum[:])}, map[string]string{"Idempotency-Key": uuid.NewString()}, 200)
		if _, e = documents.ScanObject(t.Context(), p.tenant, uuid.MustParse(id)); e != nil {
			t.Fatal(e)
		}
		uploaded[f.SHA256] = id
		return id
	}
	for _, key := range []string{"invoice-1", "invoice-2", "invoice-1-duplicate", "invoice-1-altered"} {
		id := upload(key)
		body := map[string]any{"fixtureKey": key, "documentId": id}
		request("POST", boxPath+"/entries", body, map[string]string{"Idempotency-Key": uuid.NewString()}, 428)
		entry, _ := request("POST", boxPath+"/entries", body, map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": version}, 200)
		if entry["fixtureKey"] != key {
			t.Fatalf("enroll: %v", entry)
		}
		_, etag := request("GET", boxPath, nil, nil, 200)
		version = etag.Get("ETag")
	}
	listed, _ := request("GET", base+"/?providerOrganizationId="+provider.String(), nil, nil, 200)
	if len(listed["items"].([]any)) != 1 {
		t.Fatalf("scoped list: %v", listed)
	}
	firstRunKey := uuid.NewString()
	firstRun, runH := request("POST", boxPath+"/runs", map[string]any{"pageSize": 2}, map[string]string{"Idempotency-Key": firstRunKey, "If-Match": version}, 200)
	if firstRun["status"] != "COMPLETE" || firstRun["endingSequence"] != float64(2) {
		t.Fatalf("first run: %v", firstRun)
	}
	_, sameH := request("POST", boxPath+"/runs", map[string]any{"pageSize": 2}, map[string]string{"Idempotency-Key": firstRunKey, "If-Match": version}, 200)
	if sameH.Get("Idempotent-Replayed") != "true" || runH.Get("Cache-Control") != "no-store" {
		t.Fatalf("poll replay or cache: %+v %+v", sameH, runH)
	}
	_, etag := request("GET", boxPath, nil, nil, 200)
	version = etag.Get("ETag")
	secondRun, _ := request("POST", boxPath+"/runs", map[string]any{"pageSize": 2}, map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": version}, 200)
	if secondRun["endingSequence"] != float64(4) {
		t.Fatalf("second page: %v", secondRun)
	}
	detail, _ := request("GET", boxPath, nil, nil, 200)
	entries := detail["entries"].([]any)
	if len(entries) != 4 || entries[0].(map[string]any)["outcome"] != "IMPORTED" || entries[2].(map[string]any)["outcome"] != "DUPLICATE" || entries[3].(map[string]any)["outcome"] != "CONFLICT" {
		t.Fatalf("outcomes: %v", entries)
	}
	if detail["mailbox"].(map[string]any)["committedSequence"] != float64(4) {
		t.Fatalf("checkpoint: %v", detail)
	}
	history, _ := request("GET", boxPath+"/history?limit=2", nil, nil, 200)
	if len(history["items"].([]any)) != 2 || history["nextCursor"] == nil {
		t.Fatalf("history: %v", history)
	}
	request("GET", boxPath+"/history?limit=2&cursor="+url.QueryEscape(history["nextCursor"].(string)), nil, nil, 200)
	_, currentTag := request("GET", boxPath, nil, nil, 200)
	request(http.MethodPatch, boxPath, map[string]any{"enabled": false}, map[string]string{"If-Match": h.Get("ETag")}, 412)
	disabled, disabledTag := request(http.MethodPatch, boxPath, map[string]any{"enabled": false}, map[string]string{"If-Match": currentTag.Get("ETag")}, 200)
	if disabled["enabled"] != false {
		t.Fatal("mailbox remained enabled")
	}
	request("POST", boxPath+"/runs", map[string]any{"pageSize": 2}, map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": disabledTag.Get("ETag")}, 403)
	reenabled, _ := request(http.MethodPatch, boxPath, map[string]any{"enabled": true}, map[string]string{"If-Match": disabledTag.Get("ETag")}, 200)
	if reenabled["enabled"] != true {
		t.Fatal("mailbox did not reenable")
	}
	var money int
	if err = p.h.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM billing.invoice WHERE tenant_id=$1)+(SELECT count(*) FROM billing.invoice_claim WHERE tenant_id=$1)+(SELECT count(*) FROM claim.claim WHERE tenant_id=$1)+(SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1)`, p.tenant).Scan(&money); err != nil || money != 0 {
		t.Fatalf("money rows: %d %v", money, err)
	}
	// A source grant loss must make detail and the previously saved poll receipt unreadable.
	p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=(SELECT role_id FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2 AND role_id IN(SELECT id FROM iam.role WHERE code='FINANCIAL_REVIEWER') LIMIT 1) AND permission_code='document.read'`, p.tenant, p.actors["reader"].member)
	code, _, _ := p.request("reader", "GET", boxPath, nil, nil)
	if code != 404 {
		t.Fatalf("source loss read: %d", code)
	}
	code, _, replayHeaders := p.request("reader", "POST", boxPath+"/runs", map[string]any{"pageSize": 2}, map[string]string{"Idempotency-Key": firstRunKey, "If-Match": h.Get("ETag")})
	if code != 404 || replayHeaders.Get("Idempotent-Replayed") == "true" {
		t.Fatalf("source loss receipt: %d %+v", code, replayHeaders)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, mockGrant)
	code, _, _ = p.request("reader", "GET", boxPath, nil, nil)
	if code != 403 {
		t.Fatalf("revoked mock grant: %d", code)
	}
	// Rebuild only the router with demo disabled to prove the default-off route gate.
	p.cfg.Demo.Enabled = false
	deps.cfg = p.cfg
	p.router = newRouter(deps)
	code, _, _ = p.request("reader", "GET", boxPath, nil, nil)
	if code != 404 {
		t.Fatalf("disabled demo route: %d", code)
	}
	capability, _ = request("GET", "/api/v1/fiscal/mock-capability", nil, nil, 403)
	_ = capability
}
