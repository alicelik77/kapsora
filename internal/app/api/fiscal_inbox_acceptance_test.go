package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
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
	fiscalvalidation "github.com/celikbros/kapsora/internal/fiscal/validation"
	"github.com/celikbros/kapsora/internal/platform/antivirus"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// This scanner is deterministic; real ClamAV's clean/EICAR protocol is covered
// by the required-live document suite. No CLEAN rows are inserted by this test.
type fiscalAcceptanceScanner struct{}

func (fiscalAcceptanceScanner) Ping(context.Context) error { return nil }
func (fiscalAcceptanceScanner) Scan(_ context.Context, body io.Reader) (antivirus.Result, error) {
	_, err := io.Copy(io.Discard, body)
	return antivirus.Result{Outcome: antivirus.OutcomeClean, Engine: "acceptance-fixture", SignatureVersion: "1"}, err
}

func TestFiscalInboxAuthenticatedLifecycle(t *testing.T) {
	p := newHF013nPilot(t)
	ctx := t.Context()
	store, err := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir(), MaxUploadBytes: 2 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cursors, err := httpx.NewCursorCodec([]byte("fiscal-authenticated-acceptance-key-32"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, RefreshContextTx: p.ident.currentContextTx,
		DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New())})
	if err != nil {
		t.Fatal(err)
	}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App, Repo: documentpg.New(), Store: store,
		Scanner: fiscalAcceptanceScanner{}, Audit: auditpg.New(), Cursors: cursors, Logger: p.logger,
		Storage: documentapp.Storage{Local: true, MaxUploadBytes: 2 << 20}, InvoiceAuthority: billing,
		RefreshContextTx: p.ident.currentContextTx})
	if err != nil {
		t.Fatal(err)
	}
	fiscal, err := fiscalapp.New(p.h.App, documents, p.ident.currentContextTx, auditpg.New(), billing)
	if err != nil {
		t.Fatal(err)
	}
	xmlEngine, err := fiscalvalidation.Default()
	if err != nil {
		t.Fatal(err)
	}
	xmlChecks, err := fiscalapp.NewXMLValidationService(fiscal, xmlEngine)
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident,
		documents: documents, billing: billing, fiscal: fiscal, fiscalXML: xmlChecks, limiter: ratelimit.NewPostgres(p.h.App)})
	var grant uuid.UUID
	err = p.h.Admin.QueryRow(ctx, `INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id)
		SELECT $1,$2,id FROM iam.role WHERE tenant_id=$1 AND code='FINANCIAL_REVIEWER' RETURNING id`,
		p.tenant, p.actors["reader"].member).Scan(&grant)
	if err != nil {
		t.Fatal(err)
	}
	provider := p.h.CreateTenantOrganization(p.tenant, "Fiscal acceptance provider", "PROVIDER")
	p.h.AdminExec(`UPDATE directory.organization org SET tax_number_cipher=decode('00','hex'),tax_number_hash=sha256(rel.id::text::bytea)
		FROM directory.tenant_organization rel WHERE rel.tenant_id=$1 AND rel.id=$2 AND rel.organization_id=org.id`, p.tenant, provider)
	const xml = `<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2" xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2" xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2"><cbc:ID>AUTH-FISCAL-1</cbc:ID><cbc:UUID>da2a1885-ecb0-4c88-9f80-90d02f4c7ef7</cbc:UUID><cbc:IssueDate>2026-03-15</cbc:IssueDate><cbc:DocumentCurrencyCode>TRY</cbc:DocumentCurrencyCode><cac:LegalMonetaryTotal><cbc:PayableAmount currencyID="TRY">1.0000</cbc:PayableAmount></cac:LegalMonetaryTotal></Invoice>`
	request := func(method, path string, body any, headers map[string]string, want int) (map[string]any, http.Header) {
		t.Helper()
		status, out, h := p.request("reader", method, path, body, headers)
		if status != want {
			t.Fatalf("%s %s: got %d want %d: %v", method, path, status, want, out)
		}
		return out, h
	}
	digest := sha256.Sum256([]byte(xml))
	uploadXML := func() string {
		t.Helper()
		upload, _ := request("POST", "/api/v1/documents/", map[string]any{"originalFilename": "synthetic.xml", "contentType": "application/xml",
			"byteSize": len(xml), "ownerOrganizationId": provider.String()}, map[string]string{"Idempotency-Key": uuid.NewString()}, 201)
		docID := upload["document"].(map[string]any)["id"].(string)
		req := httptest.NewRequest("PUT", "/api/v1/documents/"+docID+"/bytes", bytes.NewBufferString(xml))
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
		request("POST", "/api/v1/documents/"+docID+"/complete", map[string]any{"byteSize": len(xml), "sha256": hex.EncodeToString(digest[:])}, map[string]string{"Idempotency-Key": uuid.NewString()}, 200)
		return docID
	}
	docID := uploadXML()
	importBody := map[string]any{"documentId": docID, "providerOrganizationId": provider.String()}
	request("POST", "/api/v1/fiscal/inbox/", importBody, map[string]string{"Idempotency-Key": uuid.NewString()}, 404)
	if _, err = documents.ScanObject(ctx, p.tenant, uuid.MustParse(docID)); err != nil {
		t.Fatal(err)
	}
	importHeaders := map[string]string{"Idempotency-Key": uuid.NewString()}
	item, h := request("POST", "/api/v1/fiscal/inbox/", importBody, importHeaders, 201)
	if item["trustStatus"] != "PARSED_UNVERIFIED" {
		t.Fatalf("unexpected trust: %v", item)
	}
	inboxPath := "/api/v1/fiscal/inbox/" + item["id"].(string)
	request("POST", "/api/v1/fiscal/inbox/", importBody, map[string]string{"Idempotency-Key": uuid.NewString()}, 200)
	_, replayH := request("POST", "/api/v1/fiscal/inbox/", importBody, importHeaders, 201)
	if replayH.Get("Idempotent-Replayed") != "true" {
		t.Fatal("saved import did not replay")
	}
	duplicateID := uploadXML()
	if _, err = documents.ScanObject(ctx, p.tenant, uuid.MustParse(duplicateID)); err != nil {
		t.Fatal(err)
	}
	duplicateBody := map[string]any{"documentId": duplicateID, "providerOrganizationId": provider.String()}
	duplicateHeaders := map[string]string{"Idempotency-Key": uuid.NewString()}
	duplicate, _ := request("POST", "/api/v1/fiscal/inbox/", duplicateBody, duplicateHeaders, 200)
	if duplicate["id"] != item["id"] || duplicate["documentId"] != docID {
		t.Fatal("reupload changed original fiscal evidence")
	}
	_, duplicateReplay := request("POST", "/api/v1/fiscal/inbox/", duplicateBody, duplicateHeaders, 200)
	if duplicateReplay.Get("Idempotent-Replayed") != "true" {
		t.Fatal("duplicate upload receipt failed")
	}
	page, _ := request("GET", "/api/v1/fiscal/inbox/", nil, nil, 200)
	if len(page["items"].([]any)) != 1 {
		t.Fatalf("list omitted source: %v", page)
	}
	xmlPath := inboxPath + "/xml-validation"
	unverified, _ := request("GET", xmlPath, nil, nil, 200)
	if unverified["evidence"] != nil {
		t.Fatalf("unexpected implicit XML validation: %v", unverified)
	}
	xmlHeaders := map[string]string{"Idempotency-Key": uuid.NewString()}
	structure, _ := request("POST", xmlPath, map[string]any{}, xmlHeaders, 200)
	evidence, ok := structure["evidence"].(map[string]any)
	if !ok || evidence["xsd"] != "REJECT" || evidence["rules"] != "UNAVAILABLE" || evidence["signature"] != "NOT_CHECKED" || evidence["rawSha256"] != item["rawSha256"] {
		t.Fatalf("partial XML mistakenly accepted: %v", structure)
	}
	_, xmlReplayH := request("POST", xmlPath, map[string]any{}, xmlHeaders, 200)
	if xmlReplayH.Get("Idempotent-Replayed") != "true" {
		t.Fatal("XML check receipt did not replay")
	}
	reused, _ := request("POST", xmlPath, map[string]any{}, map[string]string{"Idempotency-Key": uuid.NewString()}, 200)
	if reused["reused"] != true {
		t.Fatal("identical structural evidence was recomputed")
	}
	candidatePath := inboxPath + "/invoice-candidates?limit=1"
	none, _ := request("GET", candidatePath, nil, nil, 200)
	if none["multiplicity"] != "NONE" || len(none["items"].([]any)) != 0 {
		t.Fatalf("unexpected initial candidates: %v", none)
	}
	inv, _ := request("POST", "/api/v1/invoices/", invoiceDocumentReviewBody(provider, "AUTH-FISCAL-1"), map[string]string{"Idempotency-Key": uuid.NewString()}, 201)
	invoiceID := inv["id"].(string)
	one, candidateH := request("GET", candidatePath, nil, nil, 200)
	oneItems := one["items"].([]any)
	if one["multiplicity"] != "ONE" || len(oneItems) != 1 || oneItems[0].(map[string]any)["id"] != invoiceID || oneItems[0].(map[string]any)["associationEligible"] != true || candidateH.Get("Cache-Control") != "no-store" {
		t.Fatalf("exact candidate not eligible or cacheable: %v", one)
	}
	request("POST", "/api/v1/invoices/", invoiceDocumentReviewBody(provider, "DIFFERENT-NUMBER"), map[string]string{"Idempotency-Key": uuid.NewString()}, 201)
	many, _ := request("GET", candidatePath, nil, nil, 200)
	manyItems := many["items"].([]any)
	if many["multiplicity"] != "MANY" || len(manyItems) != 1 || manyItems[0].(map[string]any)["numberMatches"] != false || manyItems[0].(map[string]any)["associationEligible"] != false {
		t.Fatalf("mismatch candidate/global multiplicity: %v", many)
	}
	cursor, ok := many["nextCursor"].(string)
	if !ok || cursor == "" {
		t.Fatal("missing candidate next cursor")
	}
	nextPath := candidatePath + "&cursor=" + url.QueryEscape(cursor)
	second, _ := request("GET", nextPath, nil, nil, 200)
	secondItems := second["items"].([]any)
	if second["multiplicity"] != "MANY" || len(secondItems) != 1 || secondItems[0].(map[string]any)["id"] != invoiceID || second["nextCursor"] != nil {
		t.Fatalf("candidate paging lost scope or global multiplicity: %v", second)
	}
	linkBody := map[string]any{"invoiceId": invoiceID, "invoiceVersion": inv["rowVersion"]}
	request("PUT", inboxPath+"/invoice", linkBody, nil, 428)
	linked, linkedH := request("PUT", inboxPath+"/invoice", linkBody, map[string]string{"If-Match": h.Get("ETag")}, 200)
	if len(linked["history"].([]any)) != 1 {
		t.Fatalf("missing review history: %v", linked)
	}
	request("GET", nextPath, nil, nil, 412)
	linkedCandidates, _ := request("GET", inboxPath+"/invoice-candidates", nil, nil, 200)
	foundLinked := false
	for _, raw := range linkedCandidates["items"].([]any) {
		candidate := raw.(map[string]any)
		if candidate["id"] == invoiceID {
			foundLinked = candidate["alreadyLinked"] == true && candidate["associationEligible"] == false
		}
	}
	if !foundLinked {
		t.Fatalf("linked invoice remained selectable: %v", linkedCandidates)
	}
	request("PUT", inboxPath+"/invoice", linkBody, map[string]string{"If-Match": h.Get("ETag")}, 412)
	request("GET", inboxPath, nil, nil, 200)
	request("DELETE", inboxPath+"/invoice?invoiceVersion=1", nil, map[string]string{"If-Match": linkedH.Get("ETag")}, 200)
	var source, status, amount string
	var invoiceVersion, retained int64
	if err = p.h.Admin.QueryRow(ctx, `SELECT source,status,payable_amount::text,row_version FROM billing.invoice WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(invoiceID)).Scan(&source, &status, &amount, &invoiceVersion); err != nil {
		t.Fatal(err)
	}
	if source != "MANUAL" || status != "DRAFT" || amount != "1.000000" || invoiceVersion != 1 {
		t.Fatalf("fiscal review changed financial invoice: %s %s %s %d", source, status, amount, invoiceVersion)
	}
	if err = p.h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.invoice_protection WHERE tenant_id=$1 AND object_id=$2`, p.tenant, uuid.MustParse(docID)).Scan(&retained); err != nil || retained != 1 {
		t.Fatalf("retained protection: %d %v", retained, err)
	}
	for _, who := range []string{"", "ungranted", "otherReader"} {
		code, _, _ := p.request(who, "GET", inboxPath, nil, nil)
		if code != 401 && code != 403 && code != 404 {
			t.Fatalf("unauthorized %q fiscal read: %d", who, code)
		}
	}
	// The fiscal grants alone cannot keep a snapshot or saved receipt readable
	// after its source read or retained invoice disclosure permission is removed.
	for _, permission := range []string{"document.read", "invoice.read"} {
		p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=(SELECT role_id FROM iam.access_grant WHERE id=$2) AND permission_code=$3`, p.tenant, grant, permission)
		request("GET", inboxPath, nil, nil, 404)
		request("GET", candidatePath, nil, nil, 404)
		request("GET", xmlPath, nil, nil, 404)
		_, hiddenXMLReplay := request("POST", xmlPath, map[string]any{}, xmlHeaders, 404)
		if hiddenXMLReplay.Get("Idempotent-Replayed") == "true" {
			t.Fatalf("%s removal replayed structural evidence", permission)
		}
		hidden, _ := request("GET", "/api/v1/fiscal/inbox/", nil, nil, 200)
		if len(hidden["items"].([]any)) != 0 {
			t.Fatalf("%s removal leaked fiscal snapshot", permission)
		}
		_, deniedHeaders := request("POST", "/api/v1/fiscal/inbox/", importBody, importHeaders, 404)
		if deniedHeaders.Get("Idempotent-Replayed") == "true" {
			t.Fatalf("%s removal replayed fiscal snapshot", permission)
		}
		request("POST", "/api/v1/fiscal/inbox/", duplicateBody, duplicateHeaders, 404)
		p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) SELECT $1,role_id,$3 FROM iam.access_grant WHERE id=$2`, p.tenant, grant, permission)
	}
	var auditCount int
	if err = p.h.Admin.QueryRow(ctx, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND resource_id=$2 AND action_code IN ('fiscal.inbox.import','fiscal.inbox.link','fiscal.inbox.unlink')`, p.tenant, uuid.MustParse(item["id"].(string))).Scan(&auditCount); err != nil || auditCount != 3 {
		t.Fatalf("committed fiscal audit count=%d err=%v", auditCount, err)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	request("GET", inboxPath, nil, nil, 403)
	request("GET", candidatePath, nil, nil, 403)
	request("GET", xmlPath, nil, nil, 403)
	request("POST", xmlPath, map[string]any{}, xmlHeaders, 403)
	_, deniedReplayH := request("POST", "/api/v1/fiscal/inbox/", importBody, importHeaders, 403)
	if deniedReplayH.Get("Idempotent-Replayed") == "true" {
		t.Fatal("revoked grant replayed fiscal evidence")
	}
}
