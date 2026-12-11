package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	fiscalapp "github.com/celikbros/kapsora/internal/fiscal/application"
	fiscalvalidation "github.com/celikbros/kapsora/internal/fiscal/validation"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

func TestFiscalXMLAuthenticatedStructurePass(t *testing.T) {
	p := newHF013nPilot(t)
	store, err := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir(), MaxUploadBytes: 2 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	codec, err := httpx.NewCursorCodec([]byte("fiscal-xml-authenticated-test-key"))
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
	engine, err := fiscalvalidation.Default()
	if err != nil {
		t.Fatal(err)
	}
	xmlChecks, err := fiscalapp.NewXMLValidationService(inbox, engine)
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, documents: documents, billing: billing, fiscal: inbox, fiscalXML: xmlChecks, limiter: ratelimit.NewPostgres(p.h.App)})
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id) SELECT $1,$2,id FROM iam.role WHERE tenant_id=$1 AND code='FINANCIAL_REVIEWER'`, p.tenant, p.actors["reader"].member)
	provider := p.h.CreateTenantOrganization(p.tenant, "Synthetic XML structure provider", "PROVIDER")
	raw, err := os.ReadFile("../../fiscal/validation/testdata/TemelFaturaOrnegi.xml")
	if err != nil {
		t.Fatal(err)
	}
	start := bytes.Index(raw, []byte(` xsi:schemaLocation="`))
	if start < 0 {
		t.Fatal("fixture hint missing")
	}
	offset := start + len(` xsi:schemaLocation="`)
	end := bytes.IndexByte(raw[offset:], '"') + offset + 1
	raw = append(append([]byte(nil), raw[:start]...), raw[end:]...)
	raw = bytes.Replace(raw, []byte(`<?xml-stylesheet type="text/xsl" href="general.xslt"?>`), nil, 1)
	request := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		code, out, _ := p.request("reader", method, path, body, map[string]string{"Idempotency-Key": uuid.NewString()})
		if code != want {
			t.Fatalf("%s %s: %d %v", method, path, code, out)
		}
		return out
	}
	before := request("GET", "/api/v1/fiscal/inbox/", nil, 200)
	if len(before["items"].([]any)) != 0 {
		t.Fatal("unexpected prior inbox fixture")
	}
	upload := request("POST", "/api/v1/documents/", map[string]any{"originalFilename": "synthetic-official-derived.xml", "contentType": "application/xml", "byteSize": len(raw), "ownerOrganizationId": provider.String()}, 201)
	docID := upload["document"].(map[string]any)["id"].(string)
	req := httptest.NewRequest("PUT", "/api/v1/documents/"+docID+"/bytes", bytes.NewReader(raw))
	req.AddCookie(p.actors["reader"].cookie)
	req.Header.Set("X-CSRF-Token", p.actors["reader"].csrf)
	req.Header.Set("X-Tenant-ID", p.tenant.String())
	req.Header.Set("X-Kapsora-App", "backoffice")
	req.Header.Set("Content-Type", "application/xml")
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("upload %d %s", w.Code, w.Body.String())
	}
	digest := sha256.Sum256(raw)
	request("POST", "/api/v1/documents/"+docID+"/complete", map[string]any{"byteSize": len(raw), "sha256": hex.EncodeToString(digest[:])}, 200)
	if _, err := documents.ScanObject(t.Context(), p.tenant, uuid.MustParse(docID)); err != nil {
		t.Fatal(err)
	}
	item := request("POST", "/api/v1/fiscal/inbox/", map[string]any{"documentId": docID, "providerOrganizationId": provider.String()}, 201)
	path := "/api/v1/fiscal/inbox/" + item["id"].(string)
	checked := request("POST", path+"/xml-validation", map[string]any{}, 200)
	evidence, ok := checked["evidence"].(map[string]any)
	if !ok || evidence["xsd"] != "PASS" || evidence["rules"] != "UNAVAILABLE" || evidence["signature"] != "NOT_CHECKED" || evidence["rawSha256"] != hex.EncodeToString(digest[:]) {
		t.Fatalf("structural result: %v", checked)
	}
	read := request("GET", path+"/xml-validation", nil, 200)
	if read["evidence"].(map[string]any)["id"] != evidence["id"] {
		t.Fatal("evidence not persisted")
	}
	detail := request("GET", path, nil, 200)["item"].(map[string]any)
	if detail["trustStatus"] != "PARSED_UNVERIFIED" || detail["rowVersion"] != item["rowVersion"] || detail["invoiceId"] != nil {
		t.Fatalf("structural check promoted authority: %v", detail)
	}
	for _, actor := range []string{"", "ungranted", "otherReader"} {
		code, _, _ := p.request(actor, "GET", path+"/xml-validation", nil, nil)
		if code != 401 && code != 403 && code != 404 {
			t.Fatalf("actor %q read structural evidence: %d", actor, code)
		}
	}
}
