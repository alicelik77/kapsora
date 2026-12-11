package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

type documentAuthorityReviewStore struct {
	*objectstore.Memory
	presignPut, presignGet, exists int
}

func (s *documentAuthorityReviewStore) PresignPut(ctx context.Context, bucket, key string, c objectstore.PutConstraint) (objectstore.PresignedURL, error) {
	s.presignPut++
	return s.Memory.PresignPut(ctx, bucket, key, c)
}

func (s *documentAuthorityReviewStore) PresignGet(ctx context.Context, bucket, key string, ttl time.Duration) (objectstore.PresignedURL, error) {
	s.presignGet++
	return s.Memory.PresignGet(ctx, bucket, key, ttl)
}

func (s *documentAuthorityReviewStore) Exists(ctx context.Context, bucket, key string) (bool, error) {
	s.exists++
	return s.Memory.Exists(ctx, bucket, key)
}

// documentBytesRoute is the authenticated logical byte route of one document.
// Download no longer presigns the physical object: an authorized download answers
// with exactly this route, and every GET on it re-runs the download authority.
// The presign counter above can therefore never move on a download, so download
// assertions must look at the response itself.
func documentBytesRoute(documentID string) string {
	return "/api/v1/documents/" + documentID + "/bytes"
}

// assertDocumentDownloadGranted: the download succeeded, named exactly this
// document's byte route, and did not ask the store to presign.
func assertDocumentDownloadGranted(t *testing.T, label string, store *documentAuthorityReviewStore,
	beforeSign, status int, body map[string]any, documentID string,
) {
	t.Helper()
	if status != http.StatusOK || body["url"] != documentBytesRoute(documentID) || body["method"] != http.MethodGet {
		t.Errorf("%s: status=%d body=%v, want 200 with GET %s", label, status, body, documentBytesRoute(documentID))
	}
	if store.presignGet != beforeSign {
		t.Errorf("%s: download presigned the physical object %d times", label, store.presignGet-beforeSign)
	}
}

// assertDocumentDownloadRefused: the download was refused with one of the wanted
// statuses and its body carries no download URL and no byte route.
func assertDocumentDownloadRefused(t *testing.T, label string, store *documentAuthorityReviewStore,
	beforeSign, status int, body map[string]any, want ...int,
) {
	t.Helper()
	if !slices.Contains(want, status) {
		t.Errorf("%s: download status=%d body=%v, want one of %v", label, status, body, want)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if _, hasURL := body["url"]; hasURL || strings.Contains(string(raw), "/bytes") {
		t.Errorf("%s: refused download disclosed a byte route: body=%s", label, raw)
	}
	if store.presignGet != beforeSign {
		t.Errorf("%s: refused download presigned the physical object %d times", label, store.presignGet-beforeSign)
	}
}

// assertDocumentBytesRefused: GET on the byte route itself is refused with one of
// the wanted statuses and does not stream the stored content.
func assertDocumentBytesRefused(t *testing.T, label string, p *hf013nPilot, actor, documentID string,
	headers map[string]string, content []byte, want ...int,
) {
	t.Helper()
	w := documentAuthorityReviewRaw(p, actor, http.MethodGet, documentBytesRoute(documentID), nil, headers)
	if !slices.Contains(want, w.Code) || (len(content) > 0 && bytes.Contains(w.Body.Bytes(), content)) {
		t.Errorf("%s: byte route status=%d body=%q, want refusal %v", label, w.Code, w.Body.String(), want)
	}
}

// assertDocumentBytesServed: GET on the byte route streams exactly the stored content.
func assertDocumentBytesServed(t *testing.T, label string, p *hf013nPilot, actor, documentID string,
	headers map[string]string, content []byte,
) {
	t.Helper()
	w := documentAuthorityReviewRaw(p, actor, http.MethodGet, documentBytesRoute(documentID), nil, headers)
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), content) {
		t.Errorf("%s: byte route status=%d body=%q, want 200 with the stored bytes", label, w.Code, w.Body.String())
	}
}

func documentAuthorityReviewRaw(p *hf013nPilot, actor, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	p.t.Helper()
	var payload *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			p.t.Fatal(err)
		}
		payload = bytes.NewReader(raw)
	} else {
		payload = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, payload)
	req.Header.Set("Content-Type", "application/json")
	if actor != "" {
		a := p.actors[actor]
		req.AddCookie(a.cookie)
		req.Header.Set("X-CSRF-Token", a.csrf)
		req.Header.Set("X-Tenant-ID", p.tenant.String())
		req.Header.Set("X-Kapsora-App", "provider")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	return w
}

func documentAuthorityReviewJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("status=%d body=%q: %v", w.Code, w.Body.String(), err)
	}
	return body
}

func documentAuthorityReviewPilot(t *testing.T) (*hf013nPilot, *documentAuthorityReviewStore) {
	t.Helper()
	p := newHF013nPilot(t)
	return p, documentAuthorityReviewWire(t, p)
}

func documentAuthorityReviewWire(t *testing.T, p *hf013nPilot) *documentAuthorityReviewStore {
	t.Helper()
	cursors, err := httpx.NewCursorCodec([]byte("document-authority-review-cursor-key"))
	if err != nil {
		t.Fatal(err)
	}
	store := &documentAuthorityReviewStore{Memory: objectstore.NewMemory()}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App, Repo: documentpg.New(),
		Store: store, Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, documents: documents, limiter: ratelimit.NewPostgres(p.h.App)})
	return store
}

func documentAuthorityReviewCreate(t *testing.T, p *hf013nPilot, actor string, owner uuid.UUID, key string) string {
	t.Helper()
	app := "provider"
	if actor == "maker" {
		app = "backoffice"
	}
	status, body, _ := p.request(actor, http.MethodPost, "/api/v1/documents/", map[string]any{
		"originalFilename": "review.pdf", "contentType": "application/pdf", "byteSize": 6,
		"ownerOrganizationId": owner.String(),
	}, map[string]string{"X-Kapsora-App": app, "Idempotency-Key": key})
	if status != http.StatusCreated {
		t.Fatalf("create %s status=%d body=%v", actor, status, body)
	}
	doc := body["document"].(map[string]any)
	return doc["id"].(string)
}

func TestDocumentAuthorityReviewOperationScopeIsIndependent(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Document review A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Document review B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "DOCUMENT_REVIEW_SEED", []string{"document.upload"})
	idA := documentAuthorityReviewCreate(t, p, "maker", a, "document-review-seed-a")
	idB := documentAuthorityReviewCreate(t, p, "maker", b, "document-review-seed-b")
	status, tenantUpload, _ := p.request("maker", http.MethodPost, "/api/v1/documents/", map[string]any{
		"originalFilename": "tenant.pdf", "contentType": "application/pdf", "byteSize": 6,
	}, map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "document-review-seed-tenant"})
	if status != http.StatusCreated {
		t.Fatalf("tenant-owned seed status=%d body=%v", status, tenantUpload)
	}
	tenantID := tenantUpload["document"].(map[string]any)["id"].(string)
	grantA, readRole := p.scopedConsumerActor("documentreviewread", a, b, "document.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, readRole, b)
	uploadB := p.grant(p.tenant, p.actors["documentreviewread"].member, "DOCUMENT_UPLOAD_B", []string{"document.upload"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, b, uploadB)
	for _, tc := range []struct {
		id   string
		want int
	}{{idA, http.StatusOK}, {idB, http.StatusNotFound}, {tenantID, http.StatusOK}} {
		status, body, _ := p.request("documentreviewread", http.MethodGet, "/api/v1/documents/"+tc.id, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != tc.want {
			t.Errorf("read %s status=%d want=%d body=%v", tc.id, status, tc.want, body)
		}
	}
	beforeSign := store.presignGet
	status, body, _ := p.request("documentreviewread", http.MethodPost, "/api/v1/documents/"+idB+"/download", nil,
		map[string]string{"X-Kapsora-App": "provider"})
	assertDocumentDownloadRefused(t, "unrelated upload B widened download B", store, beforeSign, status, body,
		http.StatusNotFound)
	assertDocumentBytesRefused(t, "unrelated upload B widened byte route B", p, "documentreviewread", idB,
		map[string]string{"X-Kapsora-App": "provider"}, nil, http.StatusNotFound)
	var keyB string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(idB)).Scan(&keyB); err != nil {
		t.Fatal(err)
	}
	store.Put("quarantine", keyB, []byte("review"))
	digest := sha256.Sum256([]byte("review"))
	completeBody := map[string]any{"sha256": hex.EncodeToString(digest[:]), "byteSize": 6}
	status, body, _ = p.request("documentreviewread", http.MethodPost, "/api/v1/documents/"+idB+"/complete", completeBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-review-complete-b"})
	if status != http.StatusOK {
		t.Errorf("upload B could not complete B without read B: status=%d body=%v", status, body)
	}
	beforeProbe := store.exists
	status, body, _ = p.request("documentreviewread", http.MethodPost, "/api/v1/documents/"+idA+"/complete", completeBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-review-complete-a-denied"})
	if status != http.StatusNotFound || store.exists != beforeProbe {
		t.Errorf("read A widened complete A or probed storage: status=%d body=%v probes=%d", status, body, store.exists-beforeProbe)
	}
	_, linkRole := p.scopedConsumerActor("documentreviewlink", a, b, "document.link")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, linkRole, b)
	linkBody := map[string]any{"aggregateType": "REVIEW_TARGET", "aggregateId": uuid.NewString(), "documentTypeCode": "REVIEW_DOCUMENT"}
	status, linkA, _ := p.request("documentreviewlink", http.MethodPost, "/api/v1/documents/"+idA+"/links", linkBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-review-link-a"})
	if status != http.StatusCreated {
		t.Fatalf("valid link A status=%d body=%v", status, linkA)
	}
	linkBody["aggregateId"] = uuid.NewString()
	status, body, _ = p.request("documentreviewlink", http.MethodPost, "/api/v1/documents/"+idB+"/links", linkBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-review-link-b-denied"})
	if status != http.StatusNotFound {
		t.Errorf("link A granted link B: status=%d body=%v", status, body)
	}
	p.grant(p.tenant, p.actors["maker"].member, "DOCUMENT_REVIEW_SEED_LINK", []string{"document.link"})
	status, linkB, _ := p.request("maker", http.MethodPost, "/api/v1/documents/"+idB+"/links", linkBody,
		map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "document-review-seed-link-b"})
	if status != http.StatusCreated {
		t.Fatalf("seed link B status=%d body=%v", status, linkB)
	}
	status, body, _ = p.request("documentreviewlink", http.MethodDelete, "/api/v1/documents/"+idB+"/links/"+linkB["id"].(string), nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound {
		t.Errorf("link A deleted B link: status=%d body=%v", status, body)
	}
	status, body, _ = p.request("documentreviewlink", http.MethodDelete, "/api/v1/documents/"+idA+"/links/"+linkA["id"].(string), nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNoContent {
		t.Errorf("valid unlink A status=%d body=%v", status, body)
	}
	status, body, _ = p.request("documentreviewread", http.MethodGet, "/api/v1/documents/?limit=1", nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK {
		t.Fatalf("list status=%d body=%v", status, body)
	}
	for _, raw := range body["items"].([]any) {
		if raw.(map[string]any)["id"] == idB {
			t.Errorf("upload B widened read A list: %v", body)
		}
	}
	var objectsBefore, objectsAfter int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.object WHERE tenant_id=$1`, p.tenant).Scan(&objectsBefore); err != nil {
		t.Fatal(err)
	}
	status, body, _ = p.request("documentreviewread", http.MethodPost, "/api/v1/documents/", map[string]any{
		"originalFilename": "borrowed.pdf", "contentType": "application/pdf", "byteSize": 6,
		"ownerOrganizationId": a.String(),
	}, map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-review-borrow-upload-a"})
	if status < 400 {
		t.Errorf("read A widened upload B: status=%d body=%v", status, body)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.object WHERE tenant_id=$1`, p.tenant).Scan(&objectsAfter); err != nil {
		t.Fatal(err)
	}
	if objectsAfter != objectsBefore {
		t.Errorf("denied upload inserted object: before=%d after=%d", objectsBefore, objectsAfter)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	status, body, _ = p.request("documentreviewread", http.MethodGet, "/api/v1/documents/"+idA, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusForbidden {
		t.Fatalf("upload B supplied missing read provenance: status=%d body=%v", status, body)
	}
	status, body, _ = p.request("documentreviewread", http.MethodGet, "/api/v1/documents/"+tenantID, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusForbidden {
		t.Errorf("upload B admitted tenant-owned row after read revoked: status=%d body=%v", status, body)
	}
}

func TestDocumentAuthorityReviewSuccessfulReceiptsRecheckGrant(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Receipt review A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Receipt review B", "PROVIDER")
	grantA, role := p.scopedConsumerActor("documentreceipt", a, b, "document.upload", "document.link")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	key := "document-review-receipt-create"
	createBody := map[string]any{"originalFilename": "receipt.pdf", "contentType": "application/pdf", "byteSize": 6,
		"ownerOrganizationId": a.String()}
	create := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "documentreceipt", http.MethodPost,
			"/api/v1/documents/", createBody, map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": key})
	}
	firstResponse := create()
	first := documentAuthorityReviewJSON(t, firstResponse)
	if firstResponse.Code != http.StatusCreated {
		t.Fatalf("initial create status=%d body=%v", firstResponse.Code, first)
	}
	id := first["document"].(map[string]any)["id"].(string)
	var objectKey string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id)).Scan(&objectKey); err != nil {
		t.Fatal(err)
	}
	store.Put("quarantine", objectKey, []byte("review"))
	digest := sha256.Sum256([]byte("review"))
	completeBody := map[string]any{"sha256": hex.EncodeToString(digest[:]), "byteSize": 6}
	complete := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "documentreceipt", http.MethodPost,
			"/api/v1/documents/"+id+"/complete", completeBody,
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-review-receipt-complete"})
	}
	completeResponse := complete()
	completed := documentAuthorityReviewJSON(t, completeResponse)
	if completeResponse.Code != http.StatusOK {
		t.Fatalf("initial complete status=%d body=%v", completeResponse.Code, completed)
	}
	linkBody := map[string]any{"aggregateType": "REVIEW_TARGET", "aggregateId": uuid.NewString(), "documentTypeCode": "REVIEW_DOCUMENT"}
	link := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "documentreceipt", http.MethodPost,
			"/api/v1/documents/"+id+"/links", linkBody,
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-review-receipt-link"})
	}
	linkResponse := link()
	linked := documentAuthorityReviewJSON(t, linkResponse)
	if linkResponse.Code != http.StatusCreated {
		t.Fatalf("initial link status=%d body=%v", linkResponse.Code, linked)
	}
	type effects struct {
		objects, links, outbox, scans, auditSuccess int
		version                                     int64
	}
	checkEffects := func() effects {
		t.Helper()
		var e effects
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*),coalesce(max(row_version),0) FROM document.object WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id)).Scan(&e.objects, &e.version); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link WHERE tenant_id=$1 AND object_id=$2`, p.tenant, uuid.MustParse(id)).Scan(&e.links); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1 AND aggregate_id=$2`, p.tenant, uuid.MustParse(id)).Scan(&e.outbox); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.scan_result WHERE tenant_id=$1 AND object_id=$2`, p.tenant, uuid.MustParse(id)).Scan(&e.scans); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND resource_type='DOCUMENT' AND resource_id=$2 AND outcome='SUCCESS'`, p.tenant, uuid.MustParse(id)).Scan(&e.auditSuccess); err != nil {
			t.Fatal(err)
		}
		return e
	}
	before := checkEffects()
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	storageBefore := [3]int{store.presignPut, store.presignGet, store.exists}
	for name, replay := range map[string]func() *httptest.ResponseRecorder{"create": create, "complete": complete, "link": link} {
		response := replay()
		if response.Code < 400 || response.Header().Get("Idempotent-Replayed") == "true" {
			t.Errorf("revoked %s replay leaked success: status=%d body=%s", name, response.Code, response.Body.String())
		}
	}
	if got := [3]int{store.presignPut, store.presignGet, store.exists}; got != storageBefore {
		t.Errorf("denied receipts touched storage: before=%v after=%v", storageBefore, got)
	}
	if after := checkEffects(); before != after {
		t.Fatalf("denied replays changed effects: before=%+v after=%+v", before, after)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grantA)
	for _, tc := range []struct {
		name     string
		replay   func() *httptest.ResponseRecorder
		original *httptest.ResponseRecorder
	}{
		{"create", create, firstResponse},
		{"complete", complete, completeResponse},
		{"link", link, linkResponse},
	} {
		response := tc.replay()
		if response.Code != tc.original.Code || !bytes.Equal(response.Body.Bytes(), tc.original.Body.Bytes()) ||
			response.Header().Get("Content-Type") != tc.original.Header().Get("Content-Type") ||
			response.Header().Get("Cache-Control") != tc.original.Header().Get("Cache-Control") ||
			response.Header().Get("Idempotent-Replayed") != "true" {
			t.Errorf("restored %s receipt changed: status=%d body=%s replayed=%q", tc.name, response.Code, response.Body.String(), response.Header().Get("Idempotent-Replayed"))
		}
	}
	if got := [3]int{store.presignPut, store.presignGet, store.exists}; got != storageBefore {
		t.Errorf("restored receipts touched storage: before=%v after=%v", storageBefore, got)
	}
	if after := checkEffects(); before != after {
		t.Fatalf("successful replays changed effects: before=%+v after=%+v", before, after)
	}
	for _, tc := range []struct {
		name    string
		headers map[string]string
	}{
		{"other app", map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": key}},
		{"other tenant", map[string]string{"X-Kapsora-App": "provider", "X-Tenant-ID": p.other.String(), "Idempotency-Key": key}},
	} {
		attempt := documentAuthorityReviewRaw(p, "documentreceipt", http.MethodPost, "/api/v1/documents/", createBody, tc.headers)
		if attempt.Code < 400 || bytes.Equal(attempt.Body.Bytes(), firstResponse.Body.Bytes()) || attempt.Header().Get("Idempotent-Replayed") == "true" {
			t.Errorf("%s recovered provider A receipt: status=%d body=%s", tc.name, attempt.Code, attempt.Body.String())
		}
		if got := checkEffects(); got != before {
			t.Errorf("%s receipt attempt changed original effects: before=%+v after=%+v", tc.name, before, got)
		}
	}
	for _, tc := range []struct {
		name, command, key string
		replay             func() *httptest.ResponseRecorder
		first              *httptest.ResponseRecorder
		legacyAllowed      bool
	}{
		{"create", "document.upload_create", key, create, firstResponse, true},
		{"complete", "document.upload_complete", "document-review-receipt-complete", complete, completeResponse, true},
		{"link", "document.link_create", "document-review-receipt-link", link, linkResponse, false},
	} {
		var original []byte
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
			p.tenant, p.actors["documentreceipt"].id, tc.command, tc.key).Scan(&original); err != nil {
			t.Fatal(err)
		}
		mutate := func(label string, edit func(map[string]any)) {
			t.Helper()
			var envelope map[string]any
			if err := json.Unmarshal(original, &envelope); err != nil {
				t.Fatal(err)
			}
			edit(envelope)
			encoded, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
				string(encoded), p.tenant, p.actors["documentreceipt"].id, tc.command, tc.key)
			storageBefore := [3]int{store.presignPut, store.presignGet, store.exists}
			effectsBefore := checkEffects()
			response := tc.replay()
			if response.Code < 400 || bytes.Equal(response.Body.Bytes(), tc.first.Body.Bytes()) || response.Header().Get("Idempotent-Replayed") == "true" {
				t.Errorf("%s %s malformed receipt replayed: status=%d body=%s", tc.name, label, response.Code, response.Body.String())
			}
			if got := [3]int{store.presignPut, store.presignGet, store.exists}; got != storageBefore {
				t.Errorf("%s %s touched storage: before=%v after=%v", tc.name, label, storageBefore, got)
			}
			if got := checkEffects(); got != effectsBefore {
				t.Errorf("%s %s changed effects: before=%+v after=%+v", tc.name, label, effectsBefore, got)
			}
			p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
				string(original), p.tenant, p.actors["documentreceipt"].id, tc.command, tc.key)
		}
		mutate("unknown version", func(e map[string]any) { e["document"].(map[string]any)["version"] = 99 })
		mutate("wrong document ID", func(e map[string]any) { e["document"].(map[string]any)["documentId"] = uuid.NewString() })
		mutate("missing owner proof", func(e map[string]any) { e["document"].(map[string]any)["ownerKnown"] = false })
		if tc.name == "link" {
			mutate("wrong branch", func(e map[string]any) { e["document"].(map[string]any)["branch"] = "booking_evidence" })
			mutate("wrong link ID", func(e map[string]any) { e["document"].(map[string]any)["linkId"] = uuid.NewString() })
		} else {
			mutate("contradictory response ID", func(e map[string]any) {
				raw, err := base64.StdEncoding.DecodeString(e["body"].(string))
				if err != nil {
					t.Fatal(err)
				}
				var body map[string]any
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				if tc.name == "create" {
					body["document"].(map[string]any)["id"] = uuid.NewString()
				} else {
					body["id"] = uuid.NewString()
				}
				encoded, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				e["body"] = base64.StdEncoding.EncodeToString(encoded)
			})
		}
		var legacy map[string]any
		if err := json.Unmarshal(original, &legacy); err != nil {
			t.Fatal(err)
		}
		delete(legacy, "document")
		encoded, err := json.Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
			string(encoded), p.tenant, p.actors["documentreceipt"].id, tc.command, tc.key)
		legacyResponse := tc.replay()
		if tc.legacyAllowed {
			if legacyResponse.Code != tc.first.Code || !bytes.Equal(legacyResponse.Body.Bytes(), tc.first.Body.Bytes()) || legacyResponse.Header().Get("Idempotent-Replayed") != "true" {
				t.Errorf("valid legacy %s receipt changed: status=%d body=%s", tc.name, legacyResponse.Code, legacyResponse.Body.String())
			}
		} else if legacyResponse.Code < 400 || legacyResponse.Header().Get("Idempotent-Replayed") == "true" {
			t.Errorf("legacy link receipt exposed success: status=%d body=%s", legacyResponse.Code, legacyResponse.Body.String())
		}
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
			string(original), p.tenant, p.actors["documentreceipt"].id, tc.command, tc.key)
	}
	linkID := linked["id"].(string)
	status, _, _ := p.request("documentreceipt", http.MethodDelete, "/api/v1/documents/"+id+"/links/"+linkID, nil, map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNoContent {
		t.Fatalf("delete linked row status=%d", status)
	}
	beforeDeleted := checkEffects()
	replayedDeleted := link()
	if replayedDeleted.Code != linkResponse.Code || !bytes.Equal(replayedDeleted.Body.Bytes(), linkResponse.Body.Bytes()) || replayedDeleted.Header().Get("Idempotent-Replayed") != "true" {
		t.Errorf("deleted link receipt lost private proof: status=%d body=%s", replayedDeleted.Code, replayedDeleted.Body.String())
	}
	if got := checkEffects(); got != beforeDeleted {
		t.Errorf("deleted-link replay reinserted link or changed effects: before=%+v after=%+v", beforeDeleted, got)
	}
}

func TestDocumentAuthorityReviewReceiptRefreshesAfterLockWait(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Document wait A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Document wait B", "PROVIDER")
	grant, role := p.scopedConsumerActor("documentwait", a, b, "document.upload")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	key := "document-review-lockwait-" + uuid.NewString()
	body := map[string]any{"originalFilename": "wait.pdf", "contentType": "application/pdf", "byteSize": 6, "ownerOrganizationId": a.String()}
	request := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "documentwait", http.MethodPost,
			"/api/v1/documents/", body, map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial create status=%d body=%s", first.Code, first.Body.String())
	}
	beforeSign := store.presignPut
	lock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.upload_create' AND idempotency_key=$3`,
		p.tenant, p.actors["documentwait"].id, key); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan *httptest.ResponseRecorder, 1)
	go func() { blocked <- request() }()
	waiting := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND query ILIKE '%system.idempotency_record%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waiting = true
			break
		}
		select {
		case early := <-blocked:
			t.Fatalf("replay escaped lock: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("document replay never reached observable PostgreSQL idempotency lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case after := <-blocked:
		if after.Code < 400 || bytes.Equal(after.Body.Bytes(), first.Body.Bytes()) || after.Header().Get("Idempotent-Replayed") == "true" {
			t.Errorf("revoked upload replay escaped lock wait: status=%d body=%s", after.Code, after.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("document replay did not finish after lock release")
	}
	if store.presignPut != beforeSign {
		t.Errorf("lock-wait replay signed storage: before=%d after=%d", beforeSign, store.presignPut)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
	sessionLock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sessionLock.Rollback(context.Background()) }()
	if _, err := sessionLock.Exec(context.Background(), `DELETE FROM system.idempotency_record WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.upload_create' AND idempotency_key=$3`,
		p.tenant, p.actors["documentwait"].id, key); err != nil {
		t.Fatal(err)
	}
	blockedSession := make(chan *httptest.ResponseRecorder, 1)
	go func() { blockedSession <- request() }()
	waiting = false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND query ILIKE '%system.idempotency_record%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waiting = true
			break
		}
		select {
		case early := <-blockedSession:
			t.Fatalf("session replay escaped lock: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("document session replay never reached observable PostgreSQL idempotency lock wait")
	}
	p.h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NULL`, p.actors["documentwait"].id, p.tenant)
	if err := sessionLock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case after := <-blockedSession:
		if after.Code != http.StatusUnauthorized || bytes.Equal(after.Body.Bytes(), first.Body.Bytes()) || after.Header().Get("Idempotent-Replayed") == "true" {
			t.Errorf("revoked session replay escaped lock wait: status=%d body=%s", after.Code, after.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("session replay did not finish after lock release")
	}
	if store.presignPut != beforeSign {
		t.Errorf("session lock-wait replay signed storage: before=%d after=%d", beforeSign, store.presignPut)
	}
	p.h.AdminExec(`UPDATE iam.session SET revoked_at=NULL WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NOT NULL`, p.actors["documentwait"].id, p.tenant)
	restored := request()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) || restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Errorf("restored session receipt changed: status=%d body=%s", restored.Code, restored.Body.String())
	}
}

// The existing member flow is a compatibility branch only. This test does not
// certify ownership of shared, linkless-after-revocation, or digest-hit objects.
func TestDocumentAuthorityReviewMemberCompatibilityDoesNotEnterStaffApps(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	var person uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Document','Member','document member') RETURNING id`, p.tenant).Scan(&person); err != nil {
		t.Fatal(err)
	}
	memberGrant := p.grant(p.tenant, p.actors["reader"].member, "DOCUMENT_REVIEW_MEMBER", []string{"document.upload", "document.read", "document.link"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE id=$2`, person, memberGrant)
	body := map[string]any{"originalFilename": "member.pdf", "contentType": "application/pdf", "byteSize": 6, "classification": "PERSONAL"}
	status, created, _ := p.request("reader", http.MethodPost, "/api/v1/documents/", body,
		map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "document-member-compat-create"})
	if status != http.StatusCreated {
		t.Fatalf("member linkless upload status=%d body=%v", status, created)
	}
	id := created["document"].(map[string]any)["id"].(string)
	status, got, _ := p.request("reader", http.MethodGet, "/api/v1/documents/"+id, nil, map[string]string{"X-Kapsora-App": "member"})
	if status != http.StatusOK || got["id"] != id {
		t.Fatalf("member pending linkless GET status=%d body=%v", status, got)
	}
	for _, app := range []string{"provider", "backoffice", ""} {
		status, got, _ = p.request("reader", http.MethodGet, "/api/v1/documents/"+id, nil, map[string]string{"X-Kapsora-App": app})
		if status < 400 {
			t.Errorf("PERSON member grant entered %q staff/ambiguous app: status=%d body=%v", app, status, got)
		}
	}
	var key string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id)).Scan(&key); err != nil {
		t.Fatal(err)
	}
	store.Put("quarantine", key, []byte("review"))
	digest := sha256.Sum256([]byte("review"))
	status, got, _ = p.request("reader", http.MethodPost, "/api/v1/documents/"+id+"/complete", map[string]any{"sha256": hex.EncodeToString(digest[:]), "byteSize": 6},
		map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "document-member-compat-complete"})
	if status != http.StatusOK {
		t.Errorf("member linkless complete status=%d body=%v", status, got)
	}
}

func TestDocumentAuthorityReviewCompleteAndLinkReceiptsRefreshAfterLockWait(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Document wait commands A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Document wait commands B", "PROVIDER")
	grant, role := p.scopedConsumerActor("documentwaitcommands", a, b, "document.upload", "document.link")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	create := documentAuthorityReviewRaw(p, "documentwaitcommands", http.MethodPost, "/api/v1/documents/",
		map[string]any{"originalFilename": "waitcommands.pdf", "contentType": "application/pdf", "byteSize": 6, "ownerOrganizationId": a.String()},
		map[string]string{"Idempotency-Key": "document-wait-commands-create"})
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	id := documentAuthorityReviewJSON(t, create)["document"].(map[string]any)["id"].(string)
	var key string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id)).Scan(&key); err != nil {
		t.Fatal(err)
	}
	store.Put("quarantine", key, []byte("review"))
	digest := sha256.Sum256([]byte("review"))
	completeKey := "document-wait-commands-complete"
	complete := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "documentwaitcommands", http.MethodPost,
			"/api/v1/documents/"+id+"/complete", map[string]any{"sha256": hex.EncodeToString(digest[:]), "byteSize": 6},
			map[string]string{"Idempotency-Key": completeKey})
	}
	firstComplete := complete()
	if firstComplete.Code != http.StatusOK {
		t.Fatalf("complete status=%d body=%s", firstComplete.Code, firstComplete.Body.String())
	}
	linkKey := "document-wait-commands-link"
	linkBody := map[string]any{"aggregateType": "REVIEW_TARGET", "aggregateId": uuid.NewString(), "documentTypeCode": "REVIEW_DOCUMENT"}
	link := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "documentwaitcommands", http.MethodPost,
			"/api/v1/documents/"+id+"/links", linkBody, map[string]string{"Idempotency-Key": linkKey})
	}
	firstLink := link()
	if firstLink.Code != http.StatusCreated {
		t.Fatalf("link status=%d body=%s", firstLink.Code, firstLink.Body.String())
	}
	for _, tc := range []struct {
		name, command, key string
		request            func() *httptest.ResponseRecorder
		first              *httptest.ResponseRecorder
	}{
		{"complete", "document.upload_complete", completeKey, complete, firstComplete},
		{"link", "document.link_create", linkKey, link, firstLink},
	} {
		t.Run(tc.name, func(t *testing.T) {
			beforeStorage := [3]int{store.presignPut, store.presignGet, store.exists}
			lock, err := p.h.Admin.Begin(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lock.Rollback(context.Background()) }()
			if _, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
				p.tenant, p.actors["documentwaitcommands"].id, tc.command, tc.key); err != nil {
				t.Fatal(err)
			}
			blocked := make(chan *httptest.ResponseRecorder, 1)
			go func() { blocked <- tc.request() }()
			waiting := false
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
				var n int
				if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND query ILIKE '%system.idempotency_record%'`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n > 0 {
					waiting = true
					break
				}
				select {
				case early := <-blocked:
					t.Fatalf("%s replay escaped lock: status=%d body=%s", tc.name, early.Code, early.Body.String())
				default:
				}
				time.Sleep(20 * time.Millisecond)
			}
			if !waiting {
				t.Fatalf("%s replay never reached PostgreSQL lock wait", tc.name)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
			if err := lock.Rollback(context.Background()); err != nil {
				t.Fatal(err)
			}
			select {
			case after := <-blocked:
				if after.Code < 400 || bytes.Equal(after.Body.Bytes(), tc.first.Body.Bytes()) || after.Header().Get("Idempotent-Replayed") == "true" {
					t.Errorf("revoked %s receipt escaped lock wait: status=%d body=%s", tc.name, after.Code, after.Body.String())
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s replay did not finish after lock release", tc.name)
			}
			if got := [3]int{store.presignPut, store.presignGet, store.exists}; got != beforeStorage {
				t.Errorf("%s replay touched storage: before=%v after=%v", tc.name, beforeStorage, got)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
		})
	}
}

func TestDocumentAuthorityReviewBookingAlternativeUsesPersistedProvider(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC) })
	_ = documentAuthorityReviewWire(t, p)
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Booking evidence B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "DOCUMENT_BOOKING_SEED_UPLOAD", []string{"document.upload"})
	id := documentAuthorityReviewCreate(t, p, "maker", b, "document-booking-seed-b")
	var service, property, room, booking uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant).Scan(&service); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO accommodation.property(tenant_id,provider_organization_id,code,name,property_type) VALUES($1,$2,'DOCBOOKB','Document Booking B','HOTEL') RETURNING id`, p.tenant, b).Scan(&property); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO accommodation.room_type(tenant_id,property_id,code,name,max_adults,max_children,max_occupancy,service_definition_id) VALUES($1,$2,'STD','Standard',2,0,2,$3) RETURNING id`, p.tenant, property, service).Scan(&room); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO accommodation.booking(tenant_id,reference,person_id,enrollment_id,program_id,property_id,room_type_id,check_in,check_out,nights,adults,status,quote_snapshot,channel,confirmed_at) VALUES($1,'BK-20261020-DOCBOOKB',$2,$3,$4,$5,$6,'2026-10-20','2026-10-21',1,1,'CONFIRMED','{}'::jsonb,'API',clock_timestamp()) RETURNING id`,
		p.tenant, seed.person, seed.enrollment, seed.program, property, room).Scan(&booking); err != nil {
		t.Fatal(err)
	}
	generalA, role := p.scopedConsumerActor("documentbooking", a, b, "document.link")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	evidenceB := p.grant(p.tenant, p.actors["documentbooking"].member, "DOCUMENT_EVIDENCE_B", []string{"document.booking_evidence.link"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, b, evidenceB)
	linkBody := map[string]any{"aggregateType": "BOOKING", "aggregateId": booking.String(), "documentTypeCode": "NO_SHOW_EVIDENCE"}
	key := "document-booking-alternative"
	request := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "documentbooking", http.MethodPost,
			"/api/v1/documents/"+id+"/links", linkBody, map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("general link A masked valid narrow booking B: status=%d body=%s", first.Code, first.Body.String())
	}
	linkID := documentAuthorityReviewJSON(t, first)["id"].(string)
	p.h.AdminExec(`UPDATE accommodation.booking SET status='NO_SHOW' WHERE tenant_id=$1 AND id=$2`, p.tenant, booking)
	replayed := request()
	if replayed.Code != first.Code || !bytes.Equal(replayed.Body.Bytes(), first.Body.Bytes()) || replayed.Header().Get("Idempotent-Replayed") != "true" {
		t.Errorf("booking progressed after link but receipt changed: status=%d body=%s", replayed.Code, replayed.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, generalA)
	arbitrary := map[string]any{"aggregateType": "REVIEW_TARGET", "aggregateId": uuid.NewString(), "documentTypeCode": "REVIEW_DOCUMENT"}
	status, body, _ := p.request("documentbooking", http.MethodPost, "/api/v1/documents/"+id+"/links", arbitrary,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-booking-arbitrary-denied"})
	if status < 400 {
		t.Errorf("narrow evidence grant created arbitrary link: status=%d body=%v", status, body)
	}
	status, body, _ = p.request("documentbooking", http.MethodDelete, "/api/v1/documents/"+id+"/links/"+linkID, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status < 400 {
		t.Errorf("narrow evidence grant deleted link: status=%d body=%v", status, body)
	}
}

func TestDocumentAuthorityReviewDigestReceiptUsesReturnedOwner(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Digest review A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Digest review B", "PROVIDER")
	grantA, role := p.scopedConsumerActor("documentdigest", a, b, "document.upload")
	canonical := documentAuthorityReviewCreate(t, p, "documentdigest", a, "document-digest-canonical")
	var key string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(canonical)).Scan(&key); err != nil {
		t.Fatal(err)
	}
	store.Put("quarantine", key, []byte("review"))
	digest := sha256.Sum256([]byte("review"))
	status, body, _ := p.request("documentdigest", http.MethodPost, "/api/v1/documents/"+canonical+"/complete",
		map[string]any{"sha256": hex.EncodeToString(digest[:]), "byteSize": 6}, map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "document-digest-complete"})
	if status != http.StatusOK {
		t.Fatalf("canonical complete status=%d body=%v", status, body)
	}
	p.h.AdminExec(`UPDATE document.object SET scan_status='CLEAN',bucket='secure' WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(canonical))
	store.Put("secure", key, []byte("review"))
	claim := map[string]any{"originalFilename": "same.pdf", "contentType": "application/pdf", "byteSize": 6, "sha256": hex.EncodeToString(digest[:]), "ownerOrganizationId": b.String()}
	claimRequest := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "documentdigest", http.MethodPost, "/api/v1/documents/", claim,
			map[string]string{"Idempotency-Key": "document-digest-claim"})
	}
	first := claimRequest()
	if first.Code != http.StatusCreated {
		t.Fatalf("digest hit status=%d body=%s", first.Code, first.Body.String())
	}
	returned := documentAuthorityReviewJSON(t, first)
	if returned["document"].(map[string]any)["id"] != canonical || returned["document"].(map[string]any)["ownerOrganizationId"] != a.String() || returned["upload"] != nil {
		t.Fatalf("digest hit did not return canonical A row: %v", returned)
	}
	beforePut := store.presignPut
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, a)
	_ = grantA
	denied := claimRequest()
	if denied.Code < 400 || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) || denied.Header().Get("Idempotent-Replayed") == "true" {
		t.Errorf("upload B replayed digest hit owned by A: status=%d body=%s", denied.Code, denied.Body.String())
	}
	if store.presignPut != beforePut {
		t.Errorf("digest receipt replay signed PUT: before=%d after=%d", beforePut, store.presignPut)
	}
}

func TestDocumentAuthorityReviewDuplicateSameOrganizationUploadGrantDefaultsOwner(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Duplicate document owner A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Unrelated document owner B", "PROVIDER")
	_, role := p.scopedConsumerActor("documentduplicate", a, b, "document.upload")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	duplicate := p.grant(p.tenant, p.actors["documentduplicate"].member, "DOCUMENT_DUPLICATE_UPLOAD_A", []string{"document.upload"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, a, duplicate)
	response := documentAuthorityReviewRaw(p, "documentduplicate", http.MethodPost, "/api/v1/documents/",
		map[string]any{"originalFilename": "duplicate.pdf", "contentType": "application/pdf", "byteSize": 6},
		map[string]string{"Idempotency-Key": "document-duplicate-owner"})
	if response.Code != http.StatusCreated {
		t.Fatalf("two same-org upload roles lost sole owner: status=%d body=%s", response.Code, response.Body.String())
	}
	body := documentAuthorityReviewJSON(t, response)
	doc := body["document"].(map[string]any)
	if doc["ownerOrganizationId"] != a.String() {
		t.Fatalf("default owner = %v, want %s", doc["ownerOrganizationId"], a)
	}
	if store.presignPut != 1 {
		t.Fatalf("successful upload signed %d PUTs, want one", store.presignPut)
	}
}
