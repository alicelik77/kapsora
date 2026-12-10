package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

func invoiceDocumentReviewPilot(t *testing.T) (*hf013nPilot, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec([]byte("invoice-document-review-cursor-key-32"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors,
		DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New()), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, billing: billing, limiter: ratelimit.NewPostgres(p.h.App)})
	providerA := p.h.CreateTenantOrganization(p.tenant, "Invoice document provider A", "PROVIDER")
	providerB := p.h.CreateTenantOrganization(p.tenant, "Invoice document provider B", "PROVIDER")
	p.h.AdminExec(`UPDATE directory.organization org SET tax_number_cipher=decode('00','hex'),
		tax_number_hash=sha256(rel.id::text::bytea) FROM directory.tenant_organization rel
		WHERE rel.tenant_id=$1 AND rel.id IN($2,$3) AND rel.organization_id=org.id`,
		p.tenant, providerA, providerB)
	linkGrant, role := p.scopedConsumerActor("invoicedocument", providerA, providerB, "document.link")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_id=$4`, p.tenant, p.actors["invoicedocument"].member, role, providerB)
	manageGrant := p.grant(p.tenant, p.actors["invoicedocument"].member,
		"INVOICE_DOCUMENT_MANAGE", []string{"invoice.manage"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1
		WHERE id=$2`, providerA, manageGrant)

	// This CLEAN object and its existing link have only B provenance. The actor
	// can manage invoices and link documents for A, but has neither grant for B.
	documentID := invoiceDocumentReviewSeedObject(t, p, providerB)
	return p, providerA, providerB, documentID, linkGrant
}

func invoiceDocumentReviewSeedObject(t *testing.T, p *hf013nPilot, owner uuid.UUID) uuid.UUID {
	t.Helper()
	var documentID uuid.UUID
	key := "invoice-document-review/" + uuid.NewString()
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
		(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,
		 byte_size,sha256,bucket,scan_status,uploaded_at)
		VALUES($1,$2,$3,'provider-b-invoice.pdf','application/pdf',6,sha256($3::text::bytea),
		 'secure','CLEAN',clock_timestamp()) RETURNING id`, p.tenant, owner, key).Scan(&documentID); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'REVIEW_TARGET',$3,'INVOICE_SOURCE')`, p.tenant, documentID, owner)
	return documentID
}

func invoiceDocumentReviewBody(provider uuid.UUID, number string) map[string]any {
	return map[string]any{"providerOrganizationId": provider.String(), "domainCode": "CARE",
		"currencyCode": "TRY", "invoiceNumber": number, "invoiceDate": "2026-03-15",
		"lineExtensionAmount": "1", "taxAmount": "0", "payableAmount": "1"}
}

func invoiceDocumentReviewBinding(t *testing.T, p *hf013nPilot, number string, document uuid.UUID) (int, int) {
	t.Helper()
	var invoices, links int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM billing.invoice
		WHERE tenant_id=$1 AND invoice_number=$2 AND document_id=$3`, p.tenant, number, document).Scan(&invoices); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link l
		JOIN billing.invoice i ON i.tenant_id=l.tenant_id AND i.id=l.aggregate_id
		WHERE l.tenant_id=$1 AND l.object_id=$2 AND l.aggregate_type='INVOICE'
		AND l.document_type_code='INVOICE' AND i.invoice_number=$3`, p.tenant, document, number).Scan(&links); err != nil {
		t.Fatal(err)
	}
	return invoices, links
}

func TestInvoiceDocumentAuthorityReviewCreateRejectsForeignProviderDocument(t *testing.T) {
	p, providerA, _, document, _ := invoiceDocumentReviewPilot(t)
	number := "INVOICE-DOCUMENT-FOREIGN-CREATE-" + uuid.NewString()[:8]
	body := invoiceDocumentReviewBody(providerA, number)
	body["documentId"] = document.String()
	before := invoiceDocumentReviewTenantCounts(t, p)
	status, problem, _ := p.request("invoicedocument", http.MethodPost, "/api/v1/invoices/", body,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "invoice-document-create-" + uuid.NewString()})
	invoices, links := invoiceDocumentReviewBinding(t, p, number, document)
	if status != http.StatusUnprocessableEntity || problem["code"] != "INVOICE_DOCUMENT_UNUSABLE" ||
		invoices != 0 || links != 0 {
		t.Fatalf("A invoice accepted B document: status=%d code=%v storedInvoices=%d invoiceLinks=%d",
			status, problem["code"], invoices, links)
	}
	if after := invoiceDocumentReviewTenantCounts(t, p); after != before {
		t.Fatalf("rejected create changed effects: before=%+v after=%+v", before, after)
	}
}

func TestInvoiceDocumentAuthorityReviewPatchRejectsForeignProviderDocument(t *testing.T) {
	p, providerA, _, document, _ := invoiceDocumentReviewPilot(t)
	number := "INVOICE-DOCUMENT-FOREIGN-PATCH-" + uuid.NewString()[:8]
	status, created, headers := p.request("invoicedocument", http.MethodPost, "/api/v1/invoices/",
		invoiceDocumentReviewBody(providerA, number),
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "invoice-document-empty-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("create A draft: status=%d code=%v", status, created["code"])
	}
	invoiceID := hf013nID(t, created, "id")
	before := invoiceDocumentReviewSnapshot(t, p, invoiceID)
	status, problem, _ := p.request("invoicedocument", http.MethodPatch,
		"/api/v1/invoices/"+invoiceID.String(), map[string]any{"documentId": document.String()},
		map[string]string{"X-Kapsora-App": "provider", "Content-Type": "application/merge-patch+json",
			"If-Match": headers.Get("ETag"), "Idempotency-Key": "invoice-document-patch-" + uuid.NewString()})
	invoices, links := invoiceDocumentReviewBinding(t, p, number, document)
	var version int64
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM billing.invoice
		WHERE tenant_id=$1 AND id=$2`, p.tenant, invoiceID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusUnprocessableEntity || problem["code"] != "INVOICE_DOCUMENT_UNUSABLE" ||
		invoices != 0 || links != 0 || version != 1 {
		t.Fatalf("A draft accepted B document: status=%d code=%v storedInvoices=%d invoiceLinks=%d rowVersion=%d",
			status, problem["code"], invoices, links, version)
	}
	if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
		t.Fatalf("rejected patch changed effects: before=%+v after=%+v", before, after)
	}
}

type invoiceDocumentReviewEffects struct {
	invoices, links, audits, outbox, claims int
	rowVersion                              int64
	documentID                              string
}

func invoiceDocumentReviewTenantCounts(t *testing.T, p *hf013nPilot) invoiceDocumentReviewEffects {
	t.Helper()
	var got invoiceDocumentReviewEffects
	for _, item := range []struct {
		query string
		count *int
	}{
		{`SELECT count(*) FROM billing.invoice WHERE tenant_id=$1`, &got.invoices},
		{`SELECT count(*) FROM document.link WHERE tenant_id=$1`, &got.links},
		{`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code LIKE 'invoice.%'`, &got.audits},
		{`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`, &got.outbox},
		{`SELECT count(*) FROM billing.invoice_claim WHERE tenant_id=$1`, &got.claims},
	} {
		if err := p.h.Admin.QueryRow(context.Background(), item.query, p.tenant).Scan(item.count); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

func invoiceDocumentReviewSnapshot(t *testing.T, p *hf013nPilot, invoiceID uuid.UUID) invoiceDocumentReviewEffects {
	t.Helper()
	got := invoiceDocumentReviewTenantCounts(t, p)
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version,coalesce(document_id::text,'')
		FROM billing.invoice WHERE tenant_id=$1 AND id=$2`, p.tenant, invoiceID).
		Scan(&got.rowVersion, &got.documentID); err != nil {
		t.Fatal(err)
	}
	return got
}

func invoiceDocumentReviewExactReceipt(t *testing.T, original, replay *httptest.ResponseRecorder) {
	t.Helper()
	if replay.Code != original.Code || !bytes.Equal(replay.Body.Bytes(), original.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" ||
		replay.Header().Get("ETag") != original.Header().Get("ETag") ||
		replay.Header().Get("Content-Type") != original.Header().Get("Content-Type") ||
		replay.Header().Get("Location") != original.Header().Get("Location") {
		t.Fatalf("stored invoice receipt changed: originalStatus=%d replayStatus=%d replayed=%q originalBody=%s replayBody=%s",
			original.Code, replay.Code, replay.Header().Get("Idempotent-Replayed"),
			original.Body.String(), replay.Body.String())
	}
}

func invoiceDocumentReviewDeniedReceipt(t *testing.T, response *httptest.ResponseRecorder,
	original *httptest.ResponseRecorder) {
	t.Helper()
	problem := documentAuthorityReviewJSON(t, response)
	if response.Code != http.StatusUnprocessableEntity || problem["code"] != "INVOICE_DOCUMENT_UNUSABLE" ||
		response.Header().Get("Idempotent-Replayed") == "true" ||
		bytes.Equal(response.Body.Bytes(), original.Body.Bytes()) {
		t.Fatalf("source-revoked receipt disclosed stored result: status=%d code=%v replayed=%q",
			response.Code, problem["code"], response.Header().Get("Idempotent-Replayed"))
	}
}

func invoiceDocumentReviewMalformedReceipt(t *testing.T, response *httptest.ResponseRecorder,
	original *httptest.ResponseRecorder) {
	t.Helper()
	if response.Code < 400 || response.Header().Get("Idempotent-Replayed") == "true" ||
		bytes.Equal(response.Body.Bytes(), original.Body.Bytes()) {
		t.Fatalf("malformed receipt disclosed stored result: status=%d replayed=%q",
			response.Code, response.Header().Get("Idempotent-Replayed"))
	}
}

func invoiceDocumentReviewReceiptEnvelope(t *testing.T, p *hf013nPilot, command, key string) []byte {
	t.Helper()
	var envelope []byte
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
		p.tenant, p.actors["invoicedocument"].id, command, key).Scan(&envelope); err != nil {
		t.Fatal(err)
	}
	return envelope
}

func invoiceDocumentReviewPutReceiptEnvelope(t *testing.T, p *hf013nPilot,
	command, key string, envelope []byte) {
	t.Helper()
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$5::jsonb
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
		p.tenant, p.actors["invoicedocument"].id, command, key, string(envelope))
}

func invoiceDocumentReviewLegacyEnvelope(t *testing.T, original []byte,
	change func(map[string]any),
) []byte {
	t.Helper()
	var envelope map[string]any
	if err := json.Unmarshal(original, &envelope); err != nil {
		t.Fatal(err)
	}
	delete(envelope, "clinical")
	if change != nil {
		bodyEncoded, ok := envelope["body"].(string)
		if !ok {
			t.Fatal("stored receipt has no encoded body")
		}
		bodyBytes, err := base64.StdEncoding.DecodeString(bodyEncoded)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(bodyBytes, &body); err != nil {
			t.Fatal(err)
		}
		change(body)
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		envelope["body"] = base64.StdEncoding.EncodeToString(bodyBytes)
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// Receipt authorization follows the saved response's source even after an
// authorized later edit replaced or cleared the live invoice's document ID.
func TestInvoiceDocumentAuthorityReviewCreateReceiptUsesSavedSource(t *testing.T) {
	for _, live := range []string{"different-document", "cleared-document"} {
		t.Run(live, func(t *testing.T) {
			p, providerA, _, foreign, linkGrant := invoiceDocumentReviewPilot(t)
			own := invoiceDocumentReviewSeedObject(t, p, providerA)
			body := invoiceDocumentReviewBody(providerA, "INVOICE-DOCUMENT-RECEIPT-"+uuid.NewString()[:8])
			body["documentId"] = own.String()
			key := "invoice-document-receipt-create-" + uuid.NewString()
			request := func() *httptest.ResponseRecorder {
				return documentAuthorityReviewRaw(p, "invoicedocument", http.MethodPost,
					"/api/v1/invoices/", body, map[string]string{"Idempotency-Key": key})
			}
			first := request()
			if first.Code != http.StatusCreated {
				t.Fatalf("create with authorized source: status=%d body=%s", first.Code, first.Body.String())
			}
			created := documentAuthorityReviewJSON(t, first)
			if created["documentId"] != own.String() {
				t.Fatalf("create receipt source=%v want=%s", created["documentId"], own)
			}
			invoiceID := hf013nID(t, created, "id")
			if live == "different-document" {
				p.h.AdminExec(`UPDATE billing.invoice SET document_id=$1 WHERE tenant_id=$2 AND id=$3`,
					foreign, p.tenant, invoiceID)
			} else {
				p.h.AdminExec(`UPDATE billing.invoice SET document_id=NULL WHERE tenant_id=$1 AND id=$2`,
					p.tenant, invoiceID)
			}
			// Scanner state is a write-time condition, not a stored-result gate.
			p.h.AdminExec(`UPDATE document.object SET bucket='quarantine',scan_status='FAILED'
				WHERE tenant_id=$1 AND id=$2`, p.tenant, own)
			before := invoiceDocumentReviewSnapshot(t, p, invoiceID)
			invoiceDocumentReviewExactReceipt(t, first, request())
			if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
				t.Fatalf("exact create replay changed effects: before=%+v after=%+v", before, after)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
				WHERE id=$1`, linkGrant)
			invoiceDocumentReviewDeniedReceipt(t, request(), first)
			if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
				t.Fatalf("denied create receipt changed effects: before=%+v after=%+v", before, after)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)')
				WHERE id=$1`, linkGrant)
			invoiceDocumentReviewExactReceipt(t, first, request())
			if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
				t.Fatalf("restored create receipt changed effects: before=%+v after=%+v", before, after)
			}
			if live == "different-document" {
				var foreignOwner uuid.UUID
				if err := p.h.Admin.QueryRow(context.Background(), `SELECT owner_tenant_organization_id
					FROM document.object WHERE tenant_id=$1 AND id=$2`, p.tenant, foreign).
					Scan(&foreignOwner); err != nil {
					t.Fatal(err)
				}
				p.h.AdminExec(`UPDATE document.object SET owner_tenant_organization_id=$1
					WHERE tenant_id=$2 AND id=$3`, foreignOwner, p.tenant, own)
				invoiceDocumentReviewDeniedReceipt(t, request(), first)
				p.h.AdminExec(`UPDATE document.object SET owner_tenant_organization_id=$1
					WHERE tenant_id=$2 AND id=$3`, providerA, p.tenant, own)
				invoiceDocumentReviewExactReceipt(t, first, request())
				if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
					t.Fatalf("moved-source create receipt changed effects: before=%+v after=%+v", before, after)
				}
			}
		})
	}
}

func TestInvoiceDocumentAuthorityReviewPatchReceiptUsesSavedSource(t *testing.T) {
	for _, omitted := range []bool{false, true} {
		name := "explicit-document"
		if omitted {
			name = "omitted-retained-document"
		}
		t.Run(name, func(t *testing.T) {
			p, providerA, _, foreign, linkGrant := invoiceDocumentReviewPilot(t)
			own := invoiceDocumentReviewSeedObject(t, p, providerA)
			body := invoiceDocumentReviewBody(providerA, "INVOICE-DOCUMENT-PATCH-RECEIPT-"+uuid.NewString()[:8])
			if omitted {
				body["documentId"] = own.String()
			}
			created := documentAuthorityReviewRaw(p, "invoicedocument", http.MethodPost,
				"/api/v1/invoices/", body,
				map[string]string{"Idempotency-Key": "invoice-document-patch-base-" + uuid.NewString()})
			if created.Code != http.StatusCreated {
				t.Fatalf("create patch base: status=%d body=%s", created.Code, created.Body.String())
			}
			invoiceID := hf013nID(t, documentAuthorityReviewJSON(t, created), "id")
			patch := map[string]any{"notes": "source receipt review"}
			if !omitted {
				patch["documentId"] = own.String()
			}
			key := "invoice-document-receipt-patch-" + uuid.NewString()
			request := func() *httptest.ResponseRecorder {
				return documentAuthorityReviewRaw(p, "invoicedocument", http.MethodPatch,
					"/api/v1/invoices/"+invoiceID.String(), patch,
					map[string]string{"Content-Type": "application/merge-patch+json",
						"If-Match": created.Header().Get("ETag"), "Idempotency-Key": key})
			}
			first := request()
			if first.Code != http.StatusOK || documentAuthorityReviewJSON(t, first)["documentId"] != own.String() {
				t.Fatalf("patch receipt source: status=%d body=%s", first.Code, first.Body.String())
			}
			// The current row now points at a source the actor cannot link. The saved
			// patch response still named A's source, including for an omitted field.
			p.h.AdminExec(`UPDATE billing.invoice SET document_id=$1 WHERE tenant_id=$2 AND id=$3`,
				foreign, p.tenant, invoiceID)
			before := invoiceDocumentReviewSnapshot(t, p, invoiceID)
			invoiceDocumentReviewExactReceipt(t, first, request())
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
				WHERE id=$1`, linkGrant)
			invoiceDocumentReviewDeniedReceipt(t, request(), first)
			if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
				t.Fatalf("patch receipt changed effects: before=%+v after=%+v", before, after)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)')
				WHERE id=$1`, linkGrant)
			invoiceDocumentReviewExactReceipt(t, first, request())
			if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
				t.Fatalf("restored patch receipt changed effects: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestInvoiceDocumentAuthorityReviewNullSourceReceiptNeedsNoLinkGrant(t *testing.T) {
	p, providerA, _, _, linkGrant := invoiceDocumentReviewPilot(t)
	body := invoiceDocumentReviewBody(providerA, "INVOICE-DOCUMENT-NULL-"+uuid.NewString()[:8])
	createKey := "invoice-document-null-create-" + uuid.NewString()
	create := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "invoicedocument", http.MethodPost,
			"/api/v1/invoices/", body, map[string]string{"Idempotency-Key": createKey})
	}
	created := create()
	if created.Code != http.StatusCreated {
		t.Fatalf("create without source: status=%d body=%s", created.Code, created.Body.String())
	}
	invoiceID := hf013nID(t, documentAuthorityReviewJSON(t, created), "id")
	patchKey := "invoice-document-null-patch-" + uuid.NewString()
	patch := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "invoicedocument", http.MethodPatch,
			"/api/v1/invoices/"+invoiceID.String(), map[string]any{"notes": "null source receipt"},
			map[string]string{"Content-Type": "application/merge-patch+json",
				"If-Match": created.Header().Get("ETag"), "Idempotency-Key": patchKey})
	}
	patched := patch()
	if patched.Code != http.StatusOK {
		t.Fatalf("patch without source: status=%d body=%s", patched.Code, patched.Body.String())
	}
	before := invoiceDocumentReviewSnapshot(t, p, invoiceID)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE id=$1`, linkGrant)
	invoiceDocumentReviewExactReceipt(t, created, create())
	invoiceDocumentReviewExactReceipt(t, patched, patch())
	if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
		t.Fatalf("null-source receipts changed effects: before=%+v after=%+v", before, after)
	}
}

func TestInvoiceDocumentAuthorityReviewLegacyFinancialReceiptAndMalformedBinding(t *testing.T) {
	p, providerA, providerB, foreign, _ := invoiceDocumentReviewPilot(t)
	own := invoiceDocumentReviewSeedObject(t, p, providerA)
	body := invoiceDocumentReviewBody(providerA, "INVOICE-DOCUMENT-LEGACY-"+uuid.NewString()[:8])
	body["documentId"] = own.String()
	createKey := "invoice-document-legacy-create-" + uuid.NewString()
	create := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "invoicedocument", http.MethodPost,
			"/api/v1/invoices/", body, map[string]string{"Idempotency-Key": createKey})
	}
	created := create()
	if created.Code != http.StatusCreated {
		t.Fatalf("legacy fixture create: status=%d body=%s", created.Code, created.Body.String())
	}
	invoiceID := hf013nID(t, documentAuthorityReviewJSON(t, created), "id")
	otherStatus, otherBody, _ := p.request("invoicedocument", http.MethodPost, "/api/v1/invoices/",
		invoiceDocumentReviewBody(providerA, "INVOICE-DOCUMENT-OTHER-"+uuid.NewString()[:8]),
		map[string]string{"X-Kapsora-App": "provider",
			"Idempotency-Key": "invoice-document-other-" + uuid.NewString()})
	if otherStatus != http.StatusCreated {
		t.Fatalf("second same-provider invoice: status=%d code=%v", otherStatus, otherBody["code"])
	}
	otherID := hf013nID(t, otherBody, "id")
	createEnvelope := invoiceDocumentReviewReceiptEnvelope(t, p, "invoice.create", createKey)
	before := invoiceDocumentReviewSnapshot(t, p, invoiceID)
	invoiceDocumentReviewPutReceiptEnvelope(t, p, "invoice.create", createKey,
		invoiceDocumentReviewLegacyEnvelope(t, createEnvelope, nil))
	invoiceDocumentReviewExactReceipt(t, created, create())
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"foreign-id", func(body map[string]any) { body["id"] = uuid.NewString() }},
		{"other-same-provider-id", func(body map[string]any) { body["id"] = otherID.String() }},
		{"foreign-provider", func(body map[string]any) { body["providerOrganizationId"] = providerB.String() }},
		{"foreign-source", func(body map[string]any) { body["documentId"] = foreign.String() }},
		{"malformed-source", func(body map[string]any) { body["documentId"] = "invalid-uuid" }},
		{"clinical-projection-without-proof", func(body map[string]any) { body["projection"] = "CLINICAL" }},
	} {
		t.Run("create-"+tc.name, func(t *testing.T) {
			invoiceDocumentReviewPutReceiptEnvelope(t, p, "invoice.create", createKey,
				invoiceDocumentReviewLegacyEnvelope(t, createEnvelope, tc.change))
			invoiceDocumentReviewMalformedReceipt(t, create(), created)
		})
	}
	invoiceDocumentReviewPutReceiptEnvelope(t, p, "invoice.create", createKey, createEnvelope)
	invoiceDocumentReviewExactReceipt(t, created, create())
	if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
		t.Fatalf("legacy create receipt attempts changed effects: before=%+v after=%+v", before, after)
	}

	patchKey := "invoice-document-legacy-patch-" + uuid.NewString()
	patch := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "invoicedocument", http.MethodPatch,
			"/api/v1/invoices/"+invoiceID.String(), map[string]any{"notes": "legacy financial patch"},
			map[string]string{"Content-Type": "application/merge-patch+json",
				"If-Match": created.Header().Get("ETag"), "Idempotency-Key": patchKey})
	}
	patched := patch()
	if patched.Code != http.StatusOK || documentAuthorityReviewJSON(t, patched)["documentId"] != own.String() {
		t.Fatalf("legacy fixture patch: status=%d body=%s", patched.Code, patched.Body.String())
	}
	patchEnvelope := invoiceDocumentReviewReceiptEnvelope(t, p, "invoice.update", patchKey)
	before = invoiceDocumentReviewSnapshot(t, p, invoiceID)
	invoiceDocumentReviewPutReceiptEnvelope(t, p, "invoice.update", patchKey,
		invoiceDocumentReviewLegacyEnvelope(t, patchEnvelope, nil))
	invoiceDocumentReviewExactReceipt(t, patched, patch())
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"foreign-id", func(body map[string]any) { body["id"] = uuid.NewString() }},
		{"foreign-provider", func(body map[string]any) { body["providerOrganizationId"] = providerB.String() }},
		{"foreign-source", func(body map[string]any) { body["documentId"] = foreign.String() }},
		{"malformed-source", func(body map[string]any) { body["documentId"] = "invalid-uuid" }},
		{"clinical-projection-without-proof", func(body map[string]any) { body["projection"] = "CLINICAL" }},
	} {
		t.Run("patch-"+tc.name, func(t *testing.T) {
			invoiceDocumentReviewPutReceiptEnvelope(t, p, "invoice.update", patchKey,
				invoiceDocumentReviewLegacyEnvelope(t, patchEnvelope, tc.change))
			invoiceDocumentReviewMalformedReceipt(t, patch(), patched)
		})
	}
	invoiceDocumentReviewPutReceiptEnvelope(t, p, "invoice.update", patchKey, patchEnvelope)
	invoiceDocumentReviewExactReceipt(t, patched, patch())
	if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
		t.Fatalf("legacy receipt attempts changed effects: before=%+v after=%+v", before, after)
	}
}

func TestInvoiceDocumentAuthorityReviewReceiptRefreshesLinkGrantAfterLockWait(t *testing.T) {
	p, providerA, _, _, linkGrant := invoiceDocumentReviewPilot(t)
	own := invoiceDocumentReviewSeedObject(t, p, providerA)
	body := invoiceDocumentReviewBody(providerA, "INVOICE-DOCUMENT-LOCK-"+uuid.NewString()[:8])
	body["documentId"] = own.String()
	key := "invoice-document-lock-receipt-" + uuid.NewString()
	request := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "invoicedocument", http.MethodPost,
			"/api/v1/invoices/", body, map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial create: status=%d body=%s", first.Code, first.Body.String())
	}
	invoiceID := hf013nID(t, documentAuthorityReviewJSON(t, first), "id")
	before := invoiceDocumentReviewSnapshot(t, p, invoiceID)
	lock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='invoice.create' AND idempotency_key=$3`,
		p.tenant, p.actors["invoicedocument"].id, key); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan *httptest.ResponseRecorder, 1)
	go func() { blocked <- request() }()
	waiting := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock'
			AND query ILIKE '%system.idempotency_record%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waiting = true
			break
		}
		select {
		case early := <-blocked:
			t.Fatalf("invoice receipt escaped lock: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("invoice receipt never reached PostgreSQL lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE id=$1`, linkGrant)
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case after := <-blocked:
		invoiceDocumentReviewDeniedReceipt(t, after, first)
	case <-time.After(5 * time.Second):
		t.Fatal("invoice receipt did not finish after lock release")
	}
	if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
		t.Fatalf("lock-wait refusal changed effects: before=%+v after=%+v", before, after)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)')
		WHERE id=$1`, linkGrant)
	invoiceDocumentReviewExactReceipt(t, first, request())
	if after := invoiceDocumentReviewSnapshot(t, p, invoiceID); after != before {
		t.Fatalf("restored lock-wait receipt changed effects: before=%+v after=%+v", before, after)
	}
}

// Source authorization permits a reference to a protected report file when
// document.link covers the logical object. The durable report protection still
// controls metadata and bytes, including after the invoice header is cleared.
func TestInvoiceDocumentAuthorityReviewProtectedReportSourceRetainsDisclosureGuard(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	provider := seed.provider
	other := p.h.CreateTenantOrganization(p.tenant, "Protected invoice other provider", "PROVIDER")
	p.h.AdminExec(`UPDATE directory.organization org SET tax_number_cipher=decode('00','hex'),
		tax_number_hash=sha256(rel.id::text::bytea) FROM directory.tenant_organization rel
		WHERE rel.tenant_id=$1 AND rel.id=$2 AND rel.organization_id=org.id`, p.tenant, provider)
	_, role := p.scopedConsumerActor("invoiceprotected", provider, other,
		"invoice.manage", "invoice.read", "document.link", "document.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_id=$4`, p.tenant, p.actors["invoiceprotected"].member, role, other)
	cursors, err := httpx.NewCursorCodec([]byte("invoice-protected-source-cursor-key"))
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(),
		Reports: healthpg.NewReports(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors,
		DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New()), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	store := &documentAuthorityReviewStore{Memory: objectstore.NewMemory()}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App, Repo: documentpg.New(),
		Store: store, Audit: auditpg.New(), Cursors: cursors, Logger: p.logger,
		ReportAuthority: health, InvoiceAuthority: billing})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, documents: documents, billing: billing,
		limiter: ratelimit.NewPostgres(p.h.App)})

	reportID := uuid.New()
	reportTypeReviewInsert(p, reportID, seed.person, &provider, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	documentID := invoiceDocumentReviewSeedObject(t, p, provider)
	p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code,required_permission)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT','health.clinical.read')`,
		p.tenant, documentID, reportID)
	assertLinkCreatedReportProtection(t, p, documentID, reportID)
	checkGuard := func(label string) {
		t.Helper()
		var protections int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*)
			FROM document.medical_report_protection WHERE tenant_id=$1 AND object_id=$2 AND report_id=$3`,
			p.tenant, documentID, reportID).Scan(&protections); err != nil {
			t.Fatal(err)
		}
		if protections != 1 {
			t.Fatalf("%s lost durable report protection: rows=%d", label, protections)
		}
		headers := map[string]string{"X-Kapsora-App": "provider"}
		status, _, _ := p.request("invoiceprotected", http.MethodGet,
			"/api/v1/documents/"+documentID.String(), nil, headers)
		if status != http.StatusNotFound && status != http.StatusForbidden {
			t.Fatalf("%s exposed protected document metadata: status=%d", label, status)
		}
		status, listed, _ := p.request("invoiceprotected", http.MethodGet,
			"/api/v1/documents/?aggregateType=MEDICAL_REPORT&aggregateId="+reportID.String(), nil, headers)
		if status != http.StatusOK {
			t.Fatalf("%s protected document list status=%d code=%v", label, status, listed["code"])
		}
		items, ok := listed["items"].([]any)
		if !ok || len(items) != 0 {
			t.Fatalf("%s listed protected document: items=%v", label, listed["items"])
		}
		beforeSign := store.presignGet
		status, downloaded, _ := p.request("invoiceprotected", http.MethodPost,
			"/api/v1/documents/"+documentID.String()+"/download", nil, headers)
		assertDocumentDownloadRefused(t, label+" downloaded protected document", store, beforeSign,
			status, downloaded, http.StatusNotFound, http.StatusForbidden)
		assertDocumentBytesRefused(t, label+" streamed protected document", p, "invoiceprotected",
			documentID.String(), headers, nil, http.StatusNotFound, http.StatusForbidden)
		if t.Failed() {
			t.FailNow()
		}
	}
	checkGuard("before invoice")
	body := invoiceDocumentReviewBody(provider, "INVOICE-PROTECTED-"+uuid.NewString()[:8])
	body["documentId"] = documentID.String()
	status, created, headers := p.request("invoiceprotected", http.MethodPost, "/api/v1/invoices/",
		body, map[string]string{"X-Kapsora-App": "provider",
			"Idempotency-Key": "invoice-protected-create-" + uuid.NewString()})
	if status != http.StatusCreated || created["documentId"] != documentID.String() {
		t.Fatalf("authorized protected source reference: status=%d code=%v document=%v",
			status, created["code"], created["documentId"])
	}
	invoiceID := hf013nID(t, created, "id")
	checkGuard("after invoice create")
	status, cleared, _ := p.request("invoiceprotected", http.MethodPatch,
		"/api/v1/invoices/"+invoiceID.String(), map[string]any{"documentId": nil},
		map[string]string{"X-Kapsora-App": "provider", "Content-Type": "application/merge-patch+json",
			"If-Match": headers.Get("ETag"), "Idempotency-Key": "invoice-protected-clear-" + uuid.NewString()})
	if status != http.StatusOK || cleared["documentId"] != nil {
		t.Fatalf("clear protected source reference: status=%d code=%v document=%v",
			status, cleared["code"], cleared["documentId"])
	}
	checkGuard("after invoice clear")
}
