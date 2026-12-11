package api

import (
	"bytes"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"

	"github.com/celikbros/kapsora/internal/fiscal/signature"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestFiscalRevocationComposedAuthenticatedJourney(t *testing.T) {
	f := newFiscalComposedPilot(t)
	before, err := dbtest.TenantFinancialFingerprint(t.Context(), f.p.h.Admin, f.p.tenant)
	if err != nil {
		t.Fatal(err)
	}
	capability, _ := f.request(t, "reader", "GET", "/api/v1/fiscal/signature-capability", nil, nil, 200)
	rev := capability["revocation"].(map[string]any)
	if rev["enabled"] != true || rev["fixtureSha256"] != signature.SyntheticSignedInvoiceV2SHA256 || rev["evaluationTime"] != "2026-11-12T12:00:00Z" {
		t.Fatalf("v2 capability: %v", rev)
	}
	v1Raw, err := signature.SyntheticSignedInvoice()
	if err != nil {
		t.Fatal(err)
	}
	v1Doc := f.upload(t, v1Raw)
	v1Item, _ := f.request(t, "reader", "POST", "/api/v1/fiscal/inbox/", map[string]any{"documentId": v1Doc, "providerOrganizationId": f.provider.String()}, commandHeaders(""), 201)
	if !strings.EqualFold(v1Item["xmlUuid"].(string), "F47AC10B-58CC-4372-A567-0E02B2C3D479") {
		t.Fatalf("v1 UUID changed: %v", v1Item)
	}
	// A changed source with the same v1 XML UUID still conflicts. The v2 fixture
	// must solve this by carrying its own UUID, never by weakening deduplication.
	v1Changed := bytes.Replace(v1Raw, []byte("GIB20090000000001"), []byte("GIB20090000000002"), 1)
	if bytes.Equal(v1Changed, v1Raw) {
		t.Fatal("v1 fixture number missing")
	}
	v1ChangedDoc := f.upload(t, v1Changed)
	f.request(t, "reader", "POST", "/api/v1/fiscal/inbox/", map[string]any{"documentId": v1ChangedDoc, "providerOrganizationId": f.provider.String()}, commandHeaders(""), 409)
	raw, err := signature.SyntheticSignedInvoiceV2()
	if err != nil {
		t.Fatal(err)
	}
	doc := f.upload(t, raw)
	item, h := f.request(t, "reader", "POST", "/api/v1/fiscal/inbox/", map[string]any{"documentId": doc, "providerOrganizationId": f.provider.String()}, commandHeaders(""), 201)
	if !strings.EqualFold(item["xmlUuid"].(string), "9EC7C81D-2D3F-4D8A-BC78-3F60E5A2974C") || item["xmlUuid"] == v1Item["xmlUuid"] || item["id"] == v1Item["id"] {
		t.Fatalf("v1/v2 source identities collided: v1=%v v2=%v", v1Item, item)
	}
	path := "/api/v1/fiscal/inbox/" + item["id"].(string)
	version := h.Get("ETag")
	if version == "" {
		_, h = f.request(t, "reader", "GET", path, nil, nil, 200)
		version = h.Get("ETag")
	}
	sig, _ := f.request(t, "reader", "POST", path+"/signature-verification", map[string]any{}, commandHeaders(version), 200)
	signatureEvidence := sig["evidence"].(map[string]any)
	if signatureEvidence["integrity"] != "PASS" || signatureEvidence["signer"] != "PASS" || signatureEvidence["policySha256"] != rev["policy"].(map[string]any)["policySha256"] {
		t.Fatalf("v2 signature: %v", signatureEvidence)
	}
	checkPath := path + "/revocation-verification"
	good, err := signature.SyntheticCRLV2(false)
	if err != nil {
		t.Fatal(err)
	}
	revoked, err := signature.SyntheticCRLV2(true)
	if err != nil {
		t.Fatal(err)
	}
	body := func(crl []byte) map[string]any {
		return map[string]any{"signatureEvidenceId": signatureEvidence["id"], "crlDerBase64": base64.StdEncoding.EncodeToString(crl)}
	}
	f.request(t, "reader", "POST", checkPath, body(good), commandHeaders(""), 428)
	h1 := commandHeaders(version)
	first, _ := f.request(t, "reader", "POST", checkPath, body(good), h1, 200)
	firstEvidence := first["evidence"].(map[string]any)
	if firstEvidence["outcome"] != "GOOD" || firstEvidence["signatureEvidenceId"] != signatureEvidence["id"] {
		t.Fatalf("good evidence: %v", first)
	}
	_, replay := f.request(t, "reader", "POST", checkPath, body(good), h1, 200)
	if replay.Get("Idempotent-Replayed") != "true" {
		t.Fatal("CRL idempotency replay missing")
	}
	second, _ := f.request(t, "reader", "POST", checkPath, body(revoked), commandHeaders(version), 200)
	if second["evidence"].(map[string]any)["outcome"] != "REVOKED" {
		t.Fatalf("revoked evidence: %v", second)
	}
	history, _ := f.request(t, "reader", "GET", checkPath, nil, nil, 200)
	if len(history["evidence"].([]any)) != 2 {
		t.Fatalf("both CRLs missing: %v", history)
	}
	f.request(t, "reader", "POST", checkPath, body(good), commandHeaders(`"999"`), 412)
	f.request(t, "reader", "POST", checkPath, map[string]any{"signatureEvidenceId": signatureEvidence["id"], "crlDerBase64": base64.StdEncoding.EncodeToString([]byte("bad"))}, commandHeaders(version), 422)
	f.request(t, "reader", "POST", checkPath, map[string]any{"signatureEvidenceId": signatureEvidence["id"], "crlDerBase64": "not-base64!"}, commandHeaders(version), 422)
	f.request(t, "reader", "POST", checkPath, map[string]any{"signatureEvidenceId": signatureEvidence["id"], "crlDerBase64": base64.StdEncoding.EncodeToString(good), "issuerDerBase64": "client-controlled"}, commandHeaders(version), 400)
	_, limitHeaders := f.request(t, "reader", "POST", checkPath, map[string]any{"signatureEvidenceId": signatureEvidence["id"], "crlDerBase64": strings.Repeat("A", 955740)}, commandHeaders(version), 413)
	if limitHeaders.Get("Cache-Control") != "no-store" {
		t.Fatalf("limit response cache policy: %v", limitHeaders)
	}
	f.request(t, "reader", "POST", checkPath, map[string]any{"signatureEvidenceId": "00000000-0000-0000-0000-000000000001", "crlDerBase64": base64.StdEncoding.EncodeToString(good)}, commandHeaders(version), 409)
	f.request(t, "ungranted", "GET", checkPath, nil, nil, 200)
	f.request(t, "ungranted", "POST", checkPath, body(good), commandHeaders(version), 403)
	detail, _ := f.request(t, "reader", "GET", path, nil, nil, 200)
	if detail["item"].(map[string]any)["trustStatus"] != "PARSED_UNVERIFIED" || detail["item"].(map[string]any)["invoiceId"] != nil {
		t.Fatal("CRL check promoted source or created invoice")
	}
	after, err := dbtest.TenantFinancialFingerprint(t.Context(), f.p.h.Admin, f.p.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("financial fingerprint changed")
	}
	f.p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND permission_code='document.read' AND role_id IN(SELECT id FROM iam.role WHERE tenant_id=$1 AND code='FISCAL_COMPOSED_CHECKER')`, f.p.tenant)
	f.request(t, "ungranted", "GET", checkPath, nil, nil, 404)
	f.p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND permission_code='fiscal.signature.verify' AND role_id IN(SELECT id FROM iam.role WHERE tenant_id=$1 AND code='FISCAL_COMPOSED_MAKER')`, f.p.tenant)
	f.request(t, "reader", "POST", checkPath, body(good), h1, 403)
}
