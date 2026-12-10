package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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

type invoiceDisclosureReviewFixture struct {
	invoiceTargetReviewFixture
	store *documentAuthorityReviewStore
}

func (f invoiceDisclosureReviewFixture) grantUpload(t *testing.T) {
	t.Helper()
	grant := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_UPLOAD_A", []string{"document.upload"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerA, grant)
}

// The actor can read the logical source owned by A but has no invoice.read
// grant for the attached B invoice. This isolates invoice disclosure from the
// existing source-organization gate.
func invoiceDisclosureReviewPilot(t *testing.T) invoiceDisclosureReviewFixture {
	t.Helper()
	f := newInvoiceTargetReviewFixture(t)
	readGrant := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_DOCUMENT_READ_A", []string{"document.read"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerA, readGrant)
	f.seedLink(t, f.invoiceB, "SUPPORTING_DOCUMENT")
	cursors, err := httpx.NewCursorCodec([]byte("invoice-disclosure-review-cursor-32"))
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: f.p.h.App, Repo: healthpg.New(),
		Reports: healthpg.NewReports(), Audit: auditpg.New(), Cursors: cursors, Logger: f.p.logger})
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: f.p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors,
		DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New()), Logger: f.p.logger})
	if err != nil {
		t.Fatal(err)
	}
	store := &documentAuthorityReviewStore{Memory: objectstore.NewMemory()}
	documents, err := documentapp.New(documentapp.Deps{Pool: f.p.h.App, Repo: documentpg.New(),
		Store: store, Audit: auditpg.New(), Cursors: cursors, Logger: f.p.logger,
		ReportAuthority: health, InvoiceAuthority: billing})
	if err != nil {
		t.Fatal(err)
	}
	f.p.router = newRouter(routerDeps{cfg: f.p.cfg, pool: f.p.h.App, logger: f.p.logger,
		ident: f.p.ident, health: health, billing: billing, documents: documents,
		limiter: ratelimit.NewPostgres(f.p.h.App)})
	var key string
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object
		WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.source).Scan(&key); err != nil {
		t.Fatal(err)
	}
	store.Put("secure", key, []byte("review"))
	return invoiceDisclosureReviewFixture{invoiceTargetReviewFixture: f, store: store}
}

func invoiceDisclosureReviewAccessAudits(t *testing.T, f invoiceDisclosureReviewFixture) int {
	t.Helper()
	var n int
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND resource_type='DOCUMENT' AND resource_id=$2
		AND outcome='SUCCESS'`, f.p.tenant, f.source).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestInvoiceDisclosureAuthorityReviewSourceVisibleTargetUnreadable(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	path := "/api/v1/documents/" + f.source.String()
	beforeAudits := invoiceDisclosureReviewAccessAudits(t, f)
	t.Run("get", func(t *testing.T) {
		status, body, _ := f.p.request("invoicetarget", http.MethodGet, path, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
			t.Errorf("source-visible invoice B metadata exposed: status=%d body=%v", status, body)
		}
	})
	t.Run("aggregate-list", func(t *testing.T) {
		status, body, _ := f.p.request("invoicetarget", http.MethodGet,
			"/api/v1/documents/?aggregateType=INVOICE&aggregateId="+f.invoiceB.String(), nil,
			map[string]string{"X-Kapsora-App": "provider"})
		items, _ := body["items"].([]any)
		if status != http.StatusOK || len(items) != 0 {
			t.Errorf("invoice B document listed to source reader: status=%d items=%v body=%v", status, items, body)
		}
	})
	t.Run("download", func(t *testing.T) {
		beforeSigns := f.store.presignGet
		status, body, _ := f.p.request("invoicetarget", http.MethodPost, path+"/download", nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if body["code"] != "DOCUMENT_NOT_FOUND" {
			t.Errorf("invoice B download to source reader: status=%d body=%v", status, body)
		}
		assertDocumentDownloadRefused(t, "invoice B download to source reader", f.store, beforeSigns,
			status, body, http.StatusNotFound)
		assertDocumentBytesRefused(t, "invoice B byte route to source reader", f.p, "invoicetarget",
			f.source.String(), map[string]string{"X-Kapsora-App": "provider"}, []byte("review"),
			http.StatusNotFound)
	})
	t.Run("invoice-read-scoped-only-to-source-A", func(t *testing.T) {
		grantA := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
			"INVOICE_DISCLOSURE_READ_A_ONLY", []string{"invoice.read"})
		f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
			f.providerA, grantA)
		status, body, _ := f.p.request("invoicetarget", http.MethodGet, path, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
			t.Errorf("invoice.read A substituted for target B: status=%d body=%v", status, body)
		}
	})
	if afterAudits := invoiceDisclosureReviewAccessAudits(t, f); afterAudits != beforeAudits {
		t.Errorf("denied disclosure recorded success: before=%d after=%d", beforeAudits, afterAudits)
	}
}

func TestInvoiceDisclosureAuthorityReviewDigestUnavailableCandidateIsFreshUpload(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	f.grantUpload(t)
	var digest []byte
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT sha256 FROM document.object
		WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.source).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	status, body, _ := f.p.request("invoicetarget", http.MethodPost, "/api/v1/documents/",
		map[string]any{"originalFilename": "fresh.pdf", "contentType": "application/pdf",
			"byteSize": 6, "sha256": hex.EncodeToString(digest),
			"ownerOrganizationId": f.providerA.String()},
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "invoice-disclosure-digest-" + f.source.String()})
	if status != http.StatusCreated {
		t.Fatalf("fresh upload reservation after hidden digest candidate: status=%d body=%v", status, body)
	}
	document, _ := body["document"].(map[string]any)
	if document["id"] == f.source.String() || document["originalFilename"] == "provider-b-invoice.pdf" ||
		body["upload"] == nil {
		t.Fatalf("digest reused hidden invoice document: document=%v upload=%v", document, body["upload"])
	}
}

func TestInvoiceDisclosureAuthorityReviewUploadReceiptRechecksLaterInvoice(t *testing.T) {
	for _, command := range []string{"create", "complete"} {
		t.Run(command, func(t *testing.T) {
			f := invoiceDisclosureReviewPilot(t)
			f.grantUpload(t)
			body := map[string]any{"originalFilename": "later-invoice.pdf", "contentType": "application/pdf",
				"byteSize": 6, "ownerOrganizationId": f.providerA.String()}
			createKey := "invoice-disclosure-upload-create-" + uuid.NewString()
			create := func() *httptest.ResponseRecorder {
				return documentAuthorityReviewRaw(f.p, "invoicetarget", http.MethodPost,
					"/api/v1/documents/", body, map[string]string{"Idempotency-Key": createKey})
			}
			created := create()
			if created.Code != http.StatusCreated {
				t.Fatalf("upload create: status=%d body=%s", created.Code, created.Body.String())
			}
			doc := documentAuthorityReviewJSON(t, created)["document"].(map[string]any)
			id := uuid.MustParse(doc["id"].(string))
			request, first := create, created
			if command == "complete" {
				var key string
				if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object
					WHERE tenant_id=$1 AND id=$2`, f.p.tenant, id).Scan(&key); err != nil {
					t.Fatal(err)
				}
				f.store.Put("quarantine", key, []byte("review"))
				digest := sha256.Sum256([]byte("review"))
				completeKey := "invoice-disclosure-upload-complete-" + uuid.NewString()
				request = func() *httptest.ResponseRecorder {
					return documentAuthorityReviewRaw(f.p, "invoicetarget", http.MethodPost,
						"/api/v1/documents/"+id.String()+"/complete",
						map[string]any{"sha256": hex.EncodeToString(digest[:]), "byteSize": 6},
						map[string]string{"Idempotency-Key": completeKey})
				}
				first = request()
				if first.Code != http.StatusOK {
					t.Fatalf("upload complete: status=%d body=%s", first.Code, first.Body.String())
				}
			}
			f.p.h.AdminExec(`INSERT INTO document.link
				(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
				VALUES($1,$2,'INVOICE',$3,'SUPPORTING_DOCUMENT')`, f.p.tenant, id, f.invoiceB)
			replayed := request()
			if replayed.Code < 400 || bytes.Equal(replayed.Body.Bytes(), first.Body.Bytes()) ||
				replayed.Header().Get("Idempotent-Replayed") == "true" {
				t.Fatalf("%s receipt disclosed later invoice document: status=%d body=%s",
					command, replayed.Code, replayed.Body.String())
			}
			readB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
				"INVOICE_DISCLOSURE_RECEIPT_READ_B", []string{"invoice.read"})
			f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
				f.providerB, readB)
			replayed = request()
			if replayed.Code != first.Code || !bytes.Equal(replayed.Body.Bytes(), first.Body.Bytes()) ||
				replayed.Header().Get("Idempotent-Replayed") != "true" {
				t.Fatalf("%s authorized historical receipt changed: status=%d body=%s",
					command, replayed.Code, replayed.Body.String())
			}
		})
	}
}

func TestInvoiceDisclosureAuthorityReviewReadableIndependentProvider(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	readB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_INVOICE_READ_B", []string{"invoice.read"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerB, readB)
	status, body, _ := f.p.request("invoicetarget", http.MethodGet,
		"/api/v1/documents/"+f.source.String(), nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK || body["id"] != f.source.String() {
		t.Fatalf("source A / invoice B independent scopes denied: status=%d body=%v", status, body)
	}
	links, _ := body["links"].([]any)
	var found bool
	for _, item := range links {
		link, _ := item.(map[string]any)
		if link["aggregateType"] == "INVOICE" && link["aggregateId"] == f.invoiceB.String() {
			found = true
		}
	}
	if !found {
		t.Fatalf("authorized invoice link missing from document metadata: links=%v", links)
	}
}

func TestInvoiceDisclosureAuthorityReviewEveryInvoiceRelationRestricts(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	grantB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_MULTI_READ_B", []string{"invoice.read"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerB, grantB)
	path := "/api/v1/documents/" + f.source.String()
	status, _, _ := f.p.request("invoicetarget", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK {
		t.Fatalf("B-only authorized starting read: status=%d", status)
	}
	// Target A is independently manageable by this linker, but adding it must
	// immediately narrow existing readers who lack invoice.read over A.
	linked := f.linkRequest(f.invoiceA, "OTHER_DOCUMENT", uuid.NewString())
	if linked.Code != http.StatusCreated {
		t.Fatalf("add A relation: status=%d body=%s", linked.Code, linked.Body.String())
	}
	status, body, _ := f.p.request("invoicetarget", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
		t.Fatalf("B-only reader saw shared A/B document: status=%d body=%v", status, body)
	}
	grantA := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_MULTI_READ_A", []string{"invoice.read"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerA, grantA)
	status, body, _ = f.p.request("invoicetarget", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK || body["id"] != f.source.String() {
		t.Fatalf("A/B reader denied shared document: status=%d body=%v", status, body)
	}
}

func TestInvoiceDisclosureAuthorityReviewCurrentHeaderWithoutLink(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	f.p.h.AdminExec(`DELETE FROM document.link WHERE tenant_id=$1 AND object_id=$2
		AND aggregate_type='INVOICE' AND aggregate_id=$3`, f.p.tenant, f.source, f.invoiceB)
	f.p.h.AdminExec(`UPDATE billing.invoice SET document_id=$1 WHERE tenant_id=$2 AND id=$3`,
		f.source, f.p.tenant, f.invoiceB)
	status, body, _ := f.p.request("invoicetarget", http.MethodGet,
		"/api/v1/documents/"+f.source.String(), nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
		t.Fatalf("header-only invoice B source disclosed: status=%d body=%v", status, body)
	}
}

func TestInvoiceDisclosureAuthorityReviewUnlinkedRelationRemainsProtected(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	manageB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_UNLINK_MANAGE_B", []string{"invoice.manage"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerB, manageB)
	var link uuid.UUID
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT id FROM document.link
		WHERE tenant_id=$1 AND object_id=$2 AND aggregate_type='INVOICE' AND aggregate_id=$3`,
		f.p.tenant, f.source, f.invoiceB).Scan(&link); err != nil {
		t.Fatal(err)
	}
	removed := f.unlinkRequest(link)
	if removed.Code != http.StatusNoContent {
		t.Fatalf("unlink B draft: status=%d body=%s", removed.Code, removed.Body.String())
	}
	if f.linkCount(t, f.invoiceB) != 0 {
		t.Fatal("unlink retained an active invoice link")
	}
	status, body, _ := f.p.request("invoicetarget", http.MethodGet,
		"/api/v1/documents/"+f.source.String(), nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
		t.Fatalf("unlinked invoice relation lost protection: status=%d body=%v", status, body)
	}
	readB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_UNLINK_READ_B", []string{"invoice.read"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerB, readB)
	status, body, _ = f.p.request("invoicetarget", http.MethodGet,
		"/api/v1/documents/"+f.source.String(), nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK || body["id"] != f.source.String() {
		t.Fatalf("authorized reader denied retained object: status=%d body=%v", status, body)
	}
	for _, item := range body["links"].([]any) {
		link, _ := item.(map[string]any)
		if link["aggregateType"] == "INVOICE" && link["aggregateId"] == f.invoiceB.String() {
			t.Fatalf("retained protection recreated active link: %v", link)
		}
	}
}

func TestInvoiceDisclosureAuthorityReviewHeaderClearOrReplacementRetainsOldSource(t *testing.T) {
	for _, replacement := range []bool{false, true} {
		name := "clear"
		if replacement {
			name = "replace"
		}
		t.Run(name, func(t *testing.T) {
			f := invoiceDisclosureReviewPilot(t)
			// Model a pre-capture header-only row. The patch must remember the exact
			// old pair even though no active link exists when the header changes.
			f.p.h.AdminExec(`DELETE FROM document.link WHERE tenant_id=$1 AND object_id=$2
				AND aggregate_type='INVOICE' AND aggregate_id=$3`, f.p.tenant, f.source, f.invoiceB)
			f.p.h.AdminExec(`UPDATE billing.invoice SET document_id=$1 WHERE tenant_id=$2 AND id=$3`,
				f.source, f.p.tenant, f.invoiceB)
			manageB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
				"INVOICE_DISCLOSURE_HEADER_MANAGE_B", []string{"invoice.manage"})
			f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
				f.providerB, manageB)
			var version int64
			if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM billing.invoice
				WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.invoiceB).Scan(&version); err != nil {
				t.Fatal(err)
			}
			var next any
			if replacement {
				next = invoiceDocumentReviewSeedObject(t, f.p, f.providerA).String()
			}
			status, body, _ := f.p.request("invoicetarget", http.MethodPatch,
				"/api/v1/invoices/"+f.invoiceB.String(), map[string]any{"documentId": next},
				map[string]string{"X-Kapsora-App": "provider", "Content-Type": "application/merge-patch+json",
					"If-Match": fmt.Sprintf("\"%d\"", version), "Idempotency-Key": uuid.NewString()})
			if status != http.StatusOK {
				t.Fatalf("draft header %s: status=%d body=%v", name, status, body)
			}
			status, body, _ = f.p.request("invoicetarget", http.MethodGet,
				"/api/v1/documents/"+f.source.String(), nil,
				map[string]string{"X-Kapsora-App": "provider"})
			if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
				t.Fatalf("old source exposed after header %s: status=%d body=%v", name, status, body)
			}
			var retained int
			if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.invoice_protection
				WHERE tenant_id=$1 AND object_id=$2 AND invoice_id=$3`,
				f.p.tenant, f.source, f.invoiceB).Scan(&retained); err != nil {
				t.Fatal(err)
			}
			if retained != 1 {
				t.Fatalf("header %s retained old pair %d times", name, retained)
			}
		})
	}
}

func TestInvoiceDisclosureAuthorityReviewInvoiceDenialPrecedesReportPurpose(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	apiRouter := f.p.router
	seed := hf013nSeedAdmission(t, f.p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	f.p.router = apiRouter
	report := uuid.New()
	reportTypeReviewInsert(f.p, report, seed.person, &f.providerA, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	f.p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code,required_permission)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT','health.clinical.read')`,
		f.p.tenant, f.source, report)
	assertLinkCreatedReportProtection(t, f.p, f.source, report)
	status, body, _ := f.p.request("invoicetarget", http.MethodGet,
		"/api/v1/documents/"+f.source.String(), nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
		t.Fatalf("report purpose revealed invoice-protected object: status=%d body=%v", status, body)
	}
}

func TestInvoiceDisclosureAuthorityReviewUploadReceiptRechecksRevokedReadGrant(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	f.grantUpload(t)
	readB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_REVOKABLE_READ_B", []string{"invoice.read"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerB, readB)
	body := map[string]any{"originalFilename": "revoke-later.pdf", "contentType": "application/pdf",
		"byteSize": 6, "ownerOrganizationId": f.providerA.String()}
	key := "invoice-disclosure-revoke-receipt-" + uuid.NewString()
	request := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(f.p, "invoicetarget", http.MethodPost,
			"/api/v1/documents/", body, map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial upload create: status=%d body=%s", first.Code, first.Body.String())
	}
	id := uuid.MustParse(documentAuthorityReviewJSON(t, first)["document"].(map[string]any)["id"].(string))
	f.p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'INVOICE',$3,'SUPPORTING_DOCUMENT')`, f.p.tenant, id, f.invoiceB)
	replay := request()
	if replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("authorized upload receipt after link: status=%d body=%s", replay.Code, replay.Body.String())
	}
	f.p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE id=$1`, readB)
	replay = request()
	if replay.Code < 400 || bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatalf("revoked invoice.read disclosed upload receipt: status=%d body=%s", replay.Code, replay.Body.String())
	}
}

func TestInvoiceDisclosureAuthorityReviewHiddenRowsDoNotConsumePages(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	visible := map[int]uuid.UUID{}
	base := time.Now().UTC().Add(5 * time.Minute)
	for i := 0; i < 12; i++ {
		var id uuid.UUID
		if err := f.p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
			(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,created_at)
			VALUES($1,$2,$3,$4,'application/pdf',$5) RETURNING id`, f.p.tenant, f.providerA,
			"invoice-disclosure-page/"+uuid.NewString(), fmt.Sprintf("page-%02d.pdf", i),
			base.Add(time.Duration(i)*time.Minute)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if i == 8 || i == 4 || i == 1 {
			visible[i] = id
			continue
		}
		f.p.h.AdminExec(`INSERT INTO document.link
			(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
			VALUES($1,$2,'INVOICE',$3,'SUPPORTING_DOCUMENT')`, f.p.tenant, id, f.invoiceB)
	}
	page := func(cursor string) map[string]any {
		t.Helper()
		path := "/api/v1/documents/?limit=2"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		status, body, _ := f.p.request("invoicetarget", http.MethodGet, path, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusOK {
			t.Fatalf("document page: status=%d body=%v", status, body)
		}
		return body
	}
	first := page("")
	items, ok := first["items"].([]any)
	if !ok || len(items) != 2 || items[0].(map[string]any)["id"] != visible[8].String() ||
		items[1].(map[string]any)["id"] != visible[4].String() {
		t.Fatalf("hidden rows consumed first visible page: items=%v", first["items"])
	}
	cursor, ok := first["nextCursor"].(string)
	if !ok || cursor == "" {
		t.Fatalf("missing next visible cursor: %v", first)
	}
	second := page(cursor)
	items, ok = second["items"].([]any)
	if !ok || len(items) != 1 || items[0].(map[string]any)["id"] != visible[1].String() ||
		second["nextCursor"] != nil {
		t.Fatalf("hidden rows skipped or repeated final visible page: %v", second)
	}
}

func TestInvoiceDisclosureAuthorityReviewLogicalAliasKeepsIndependentRelations(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	var key string
	var digest []byte
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT object_key,sha256 FROM document.object
		WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.source).Scan(&key, &digest); err != nil {
		t.Fatal(err)
	}
	var alias uuid.UUID
	if err := f.p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
		(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,
		 byte_size,sha256,bucket,scan_status,duplicate_of_object_id,uploaded_at)
		VALUES($1,$2,$3,'independent-alias.pdf','application/pdf',6,$4,'secure','CLEAN',$5,clock_timestamp())
		RETURNING id`, f.p.tenant, f.providerA, key, digest, f.source).Scan(&alias); err != nil {
		t.Fatal(err)
	}
	status, body, _ := f.p.request("invoicetarget", http.MethodGet,
		"/api/v1/documents/"+alias.String(), nil, map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK || body["id"] != alias.String() {
		t.Fatalf("independent logical alias inherited canonical invoice: status=%d body=%v", status, body)
	}
	status, body, _ = f.p.request("invoicetarget", http.MethodGet,
		"/api/v1/documents/"+f.source.String(), nil, map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
		t.Fatalf("canonical invoice document became readable through alias: status=%d body=%v", status, body)
	}
}

func TestInvoiceDisclosureAuthorityReviewCompleteRefusalHasNoEffects(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	f.grantUpload(t)
	var digest []byte
	var beforeVersion int64
	var beforeStatus string
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT sha256,row_version,scan_status
		FROM document.object WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.source).
		Scan(&digest, &beforeVersion, &beforeStatus); err != nil {
		t.Fatal(err)
	}
	var beforeOutbox int
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.outbox_event
		WHERE tenant_id=$1`, f.p.tenant).Scan(&beforeOutbox); err != nil {
		t.Fatal(err)
	}
	beforeExists := f.store.exists
	beforeAudits := invoiceDisclosureReviewAccessAudits(t, f)
	response := documentAuthorityReviewRaw(f.p, "invoicetarget", http.MethodPost,
		"/api/v1/documents/"+f.source.String()+"/complete",
		map[string]any{"sha256": hex.EncodeToString(digest), "byteSize": 6},
		map[string]string{"Idempotency-Key": uuid.NewString()})
	if response.Code != http.StatusNotFound || documentAuthorityReviewJSON(t, response)["code"] != "DOCUMENT_NOT_FOUND" {
		t.Fatalf("invoice-protected complete did not hide target: status=%d body=%s", response.Code, response.Body.String())
	}
	var afterVersion int64
	var afterStatus string
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT row_version,scan_status
		FROM document.object WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.source).
		Scan(&afterVersion, &afterStatus); err != nil {
		t.Fatal(err)
	}
	var afterOutbox int
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.outbox_event
		WHERE tenant_id=$1`, f.p.tenant).Scan(&afterOutbox); err != nil {
		t.Fatal(err)
	}
	if f.store.exists != beforeExists || afterVersion != beforeVersion || afterStatus != beforeStatus ||
		afterOutbox != beforeOutbox || invoiceDisclosureReviewAccessAudits(t, f) != beforeAudits {
		t.Fatalf("denied complete changed effects: exists=%d/%d version=%d/%d status=%s/%s outbox=%d/%d",
			beforeExists, f.store.exists, beforeVersion, afterVersion, beforeStatus, afterStatus, beforeOutbox, afterOutbox)
	}
}

func TestInvoiceDisclosureAuthorityReviewReceiptRefreshesReadGrantAfterLockWait(t *testing.T) {
	f := invoiceDisclosureReviewPilot(t)
	f.grantUpload(t)
	readB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_DISCLOSURE_WAIT_READ_B", []string{"invoice.read"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerB, readB)
	body := map[string]any{"originalFilename": "wait-receipt.pdf", "contentType": "application/pdf",
		"byteSize": 6, "ownerOrganizationId": f.providerA.String()}
	key := "invoice-disclosure-wait-" + uuid.NewString()
	request := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(f.p, "invoicetarget", http.MethodPost,
			"/api/v1/documents/", body, map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial upload: status=%d body=%s", first.Code, first.Body.String())
	}
	id := uuid.MustParse(documentAuthorityReviewJSON(t, first)["document"].(map[string]any)["id"].(string))
	f.p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'INVOICE',$3,'SUPPORTING_DOCUMENT')`, f.p.tenant, id, f.invoiceB)
	if replay := request(); replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("authorized receipt before lock: status=%d body=%s", replay.Code, replay.Body.String())
	}
	lock, err := f.p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.upload_create' AND idempotency_key=$3`,
		f.p.tenant, f.p.actors["invoicetarget"].id, key); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan *httptest.ResponseRecorder, 1)
	go func() { blocked <- request() }()
	waiting := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var n int
		if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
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
			t.Fatalf("receipt escaped lock wait: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("upload receipt never reached PostgreSQL idempotency lock wait")
	}
	f.p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE id=$1`, readB)
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case denied := <-blocked:
		if denied.Code < 400 || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
			denied.Header().Get("Idempotent-Replayed") == "true" {
			t.Fatalf("revoked invoice.read escaped receipt lock: status=%d body=%s", denied.Code, denied.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receipt did not finish after lock release")
	}
}
