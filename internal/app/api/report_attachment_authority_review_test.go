package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

func reportAttachmentReviewWire(t *testing.T, p *hf013nPilot) *documentAuthorityReviewStore {
	t.Helper()
	cursors, err := httpx.NewCursorCodec([]byte("report-attachment-review-cursor-32"))
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(),
		Reports: healthpg.NewReports(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	store := &documentAuthorityReviewStore{Memory: objectstore.NewMemory()}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App, Repo: documentpg.New(),
		Store: store, Audit: auditpg.New(), Cursors: cursors, Logger: p.logger,
		ReportAuthority: health})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, documents: documents, limiter: ratelimit.NewPostgres(p.h.App)})
	return store
}

// An ordinary document grant must not expose an attachment whose report has only
// a financial projection for this caller. This uses authenticated router requests
// and a persisted legacy link with the empty permission sent by the shared panel.
func TestReportAttachmentAuthorityLegacyLinkDisclosure(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	providerA := seed.provider
	providerB := p.h.CreateTenantOrganization(p.tenant, "Attachment review B", "PROVIDER")
	p.scopedConsumerActor("attachmentreader", providerA, providerB,
		"health.case.read", "document.read", "document.link")
	clinicalB := clinicalReviewGrant(p, "attachmentreader", "ATTACHMENT_CLINICAL_B", "health.clinical.read", providerB)
	reportID := uuid.New()
	reportTypeReviewInsert(p, reportID, seed.person, &providerA, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	providerHeaders := map[string]string{"X-Kapsora-App": "provider"}
	status, report, _ := p.request("attachmentreader", http.MethodGet,
		"/api/v1/medical-reports/"+reportID.String(), nil, providerHeaders)
	if status != http.StatusOK || report["projection"] != "FINANCIAL" ||
		len(report["documents"].([]any)) != 0 {
		t.Fatalf("report clinical projection baseline: status=%d body=%v", status, report)
	}

	store := reportAttachmentReviewWire(t, p)
	p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_SEED_UPLOAD", []string{"document.upload"})
	ordinaryID := documentAuthorityReviewCreate(t, p, "maker", providerA,
		"attachment-review-ordinary-"+uuid.NewString())
	documentID := documentAuthorityReviewCreate(t, p, "maker", providerA,
		"attachment-review-create-"+uuid.NewString())
	var objectKey string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(documentID)).Scan(&objectKey); err != nil {
		t.Fatal(err)
	}
	store.Put("secure", objectKey, []byte("review"))
	p.h.AdminExec(`UPDATE document.object SET bucket='secure',scan_status='CLEAN',
		byte_size=6,sha256=sha256('review'::bytea),original_filename='CLINICAL_ATTACHMENT_SENTINEL.pdf'
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(documentID))
	var linkID uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT') RETURNING id`,
		p.tenant, uuid.MustParse(documentID), reportID).Scan(&linkID); err != nil {
		t.Fatal(err)
	}

	status, detail, _ := p.request("attachmentreader", http.MethodGet,
		"/api/v1/documents/"+documentID, nil, providerHeaders)
	if status == http.StatusOK && strings.Contains(strings.ToUpper(strings.TrimSpace(detail["originalFilename"].(string))), "CLINICAL_ATTACHMENT_SENTINEL") {
		t.Errorf("document get disclosed report attachment filename without target clinical grant: status=%d", status)
	} else if status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("document get unexpected status=%d body=%v", status, detail)
	}
	status, page, _ := p.request("attachmentreader", http.MethodGet,
		"/api/v1/documents/?aggregateType=MEDICAL_REPORT&aggregateId="+reportID.String()+"&limit=1",
		nil, providerHeaders)
	if status != http.StatusOK {
		t.Errorf("document list status=%d body=%v", status, page)
	} else if items, ok := page["items"].([]any); !ok {
		t.Errorf("document list omitted items: %v", page)
	} else {
		for _, raw := range items {
			if raw.(map[string]any)["id"] == documentID {
				t.Errorf("document list disclosed report attachment without target clinical grant")
			}
		}
	}
	status, page, _ = p.request("attachmentreader", http.MethodGet,
		"/api/v1/documents/?limit=1", nil, providerHeaders)
	if status != http.StatusOK {
		t.Errorf("unfiltered document page status=%d body=%v", status, page)
	} else if items, ok := page["items"].([]any); !ok || len(items) != 1 ||
		items[0].(map[string]any)["id"] != ordinaryID || page["nextCursor"] != nil {
		t.Errorf("document page did not skip restricted newer attachment before pagination: %v", page)
	}
	beforeSign := store.presignGet
	status, downloaded, _ := p.request("attachmentreader", http.MethodPost,
		"/api/v1/documents/"+documentID+"/download", nil, providerHeaders)
	assertDocumentDownloadRefused(t, "document download without target clinical grant", store, beforeSign,
		status, downloaded, http.StatusNotFound, http.StatusForbidden)
	assertDocumentBytesRefused(t, "byte route without target clinical grant", p, "attachmentreader",
		documentID, providerHeaders, []byte("review"), http.StatusNotFound, http.StatusForbidden)
	status, _, _ = p.request("attachmentreader", http.MethodDelete,
		"/api/v1/documents/"+documentID+"/links/"+linkID.String(), nil, providerHeaders)
	if status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("document unlink status=%d without target report manage, want refusal", status)
	}
	var linksAfter int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND id=$2`, p.tenant, linkID).Scan(&linksAfter); err != nil {
		t.Fatal(err)
	}
	if linksAfter != 1 {
		t.Errorf("unauthorized unlink removed report relation")
	}

	clinicalReviewGrant(p, "attachmentreader", "ATTACHMENT_CLINICAL_A", "health.clinical.read", providerA)
	status, detail, _ = p.request("attachmentreader", http.MethodGet,
		"/api/v1/documents/"+documentID, nil, providerHeaders)
	if status != http.StatusOK || detail["originalFilename"] != "CLINICAL_ATTACHMENT_SENTINEL.pdf" {
		t.Errorf("authorized clinical attachment get status=%d body=%v", status, detail)
	}
	beforeSign = store.presignGet
	status, downloaded, _ = p.request("attachmentreader", http.MethodPost,
		"/api/v1/documents/"+documentID+"/download", nil, providerHeaders)
	assertDocumentDownloadGranted(t, "authorized clinical attachment download", store, beforeSign,
		status, downloaded, documentID)
	assertDocumentBytesServed(t, "authorized clinical attachment byte route", p, "attachmentreader",
		documentID, providerHeaders, []byte("review"))
	otherReportID := uuid.New()
	reportTypeReviewInsert(p, otherReportID, seed.person, &providerB, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 1, 0, 0, time.UTC))
	p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT')`,
		p.tenant, uuid.MustParse(documentID), otherReportID)
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, clinicalB)
	status, _, _ = p.request("attachmentreader", http.MethodGet,
		"/api/v1/documents/"+documentID, nil, providerHeaders)
	if status != http.StatusNotFound {
		t.Errorf("clinical A bypassed second restricted report B relation: status=%d", status)
	}
	status, page, _ = p.request("attachmentreader", http.MethodGet,
		"/api/v1/documents/?aggregateType=MEDICAL_REPORT&aggregateId="+reportID.String(),
		nil, providerHeaders)
	if status != http.StatusOK || len(page["items"].([]any)) != 0 {
		t.Errorf("aggregate A filter bypassed second report B relation: status=%d page=%v", status, page)
	}
	beforeSign = store.presignGet
	status, downloaded, _ = p.request("attachmentreader", http.MethodPost,
		"/api/v1/documents/"+documentID+"/download", nil, providerHeaders)
	assertDocumentDownloadRefused(t, "second report B relation allowed download", store, beforeSign,
		status, downloaded, http.StatusNotFound)
	assertDocumentBytesRefused(t, "second report B relation allowed byte route", p, "attachmentreader",
		documentID, providerHeaders, []byte("review"), http.StatusNotFound)
}

// The source document's link permission does not authorize a different report
// target. The caller can link the source object but has no report manage grant.
func TestReportAttachmentAuthorityLinkTarget(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	providerA := seed.provider
	providerB := p.h.CreateTenantOrganization(p.tenant, "Attachment target B", "PROVIDER")
	p.scopedConsumerActor("attachmentlinker", providerA, providerB, "document.link", "document.read")
	foreignReportID := uuid.New()
	reportTypeReviewInsert(p, foreignReportID, seed.person, &providerB, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	ownedReportID := uuid.New()
	reportTypeReviewInsert(p, ownedReportID, seed.person, &providerA, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	reportAttachmentReviewWire(t, p)
	p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_LINK_SEED", []string{"document.upload"})
	documentID := documentAuthorityReviewCreate(t, p, "maker", providerA,
		"attachment-link-source-"+uuid.NewString())
	before := 0
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND object_id=$2`, p.tenant, uuid.MustParse(documentID)).Scan(&before); err != nil {
		t.Fatal(err)
	}
	status, _, _ := p.request("attachmentlinker", http.MethodPost,
		"/api/v1/documents/"+documentID+"/links",
		map[string]any{"aggregateType": "MEDICAL_REPORT", "aggregateId": foreignReportID.String(),
			"documentTypeCode": "MEDICAL_REPORT"},
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "attachment-link-target-" + uuid.NewString()})
	if status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("link to report without target report manage status=%d, want refusal", status)
	}
	var after int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND object_id=$2`, p.tenant, uuid.MustParse(documentID)).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("target refusal changed link count: before=%d after=%d", before, after)
	}
	manageA := clinicalReviewGrant(p, "attachmentlinker", "ATTACHMENT_MANAGE_A",
		"health.medical_report.manage", providerA)
	status, _, _ = p.request("attachmentlinker", http.MethodPost,
		"/api/v1/documents/"+documentID+"/links",
		map[string]any{"aggregateType": "MEDICAL_REPORT", "aggregateId": foreignReportID.String(),
			"documentTypeCode": "MEDICAL_REPORT"},
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "attachment-link-foreign-" + uuid.NewString()})
	if status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("report A manage widened report B target: status=%d", status)
	}
	linkBody := map[string]any{"aggregateType": "MEDICAL_REPORT", "aggregateId": ownedReportID.String(),
		"documentTypeCode": "MEDICAL_REPORT"}
	linkKey := "attachment-link-owned-" + uuid.NewString()
	link := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "attachmentlinker", http.MethodPost,
			"/api/v1/documents/"+documentID+"/links", linkBody,
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": linkKey})
	}
	first := link()
	if first.Code != http.StatusCreated {
		t.Fatalf("authorized draft link status=%d body=%s", first.Code, first.Body.String())
	}
	linkID := documentAuthorityReviewJSON(t, first)["id"].(string)
	replay := link()
	if replay.Code != first.Code || replay.Header().Get("Idempotent-Replayed") != "true" ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) {
		t.Errorf("unchanged link receipt was not exact: status=%d body=%s", replay.Code, replay.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, manageA)
	replay = link()
	if replay.Code == http.StatusCreated || replay.Header().Get("Idempotent-Replayed") == "true" {
		t.Errorf("revoked report manage replayed successful link: status=%d", replay.Code)
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, manageA)
	p.h.AdminExec(`UPDATE health.medical_report
		SET status='SUBMITTED',submitted_at=clock_timestamp(),submitted_by=$3
		WHERE tenant_id=$1 AND id=$2`, p.tenant, ownedReportID, p.actors["attachmentlinker"].id)
	replay = link()
	if replay.Code != first.Code || replay.Header().Get("Idempotent-Replayed") != "true" ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) {
		t.Errorf("frozen report changed eligible link receipt: status=%d", replay.Code)
	}
	status, _, _ = p.request("attachmentlinker", http.MethodDelete,
		"/api/v1/documents/"+documentID+"/links/"+linkID, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound && status != http.StatusForbidden && status != http.StatusConflict {
		t.Errorf("frozen report unlink status=%d, want refusal", status)
	}
	p.h.AdminExec(`UPDATE health.medical_report SET status='DRAFT',submitted_at=NULL,submitted_by=NULL
		WHERE tenant_id=$1 AND id=$2`, p.tenant, ownedReportID)
	status, _, _ = p.request("attachmentlinker", http.MethodDelete,
		"/api/v1/documents/"+documentID+"/links/"+linkID, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNoContent {
		t.Errorf("authorized draft unlink status=%d", status)
	}
	replay = link()
	if replay.Code != first.Code || replay.Header().Get("Idempotent-Replayed") != "true" ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) {
		t.Errorf("deleted link changed exact eligible receipt: status=%d", replay.Code)
	}
	var deletedLinkCount int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(linkID)).Scan(&deletedLinkCount); err != nil {
		t.Fatal(err)
	}
	if deletedLinkCount != 0 {
		t.Errorf("deleted link receipt recreated active relation")
	}
	status, _, _ = p.request("attachmentlinker", http.MethodGet,
		"/api/v1/documents/"+documentID, nil, map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("removed clinical link erased durable document guard: status=%d", status)
	}
}

func TestReportAttachmentAuthoritySensitivePurposeAndProjection(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	providerA := seed.provider
	providerB := p.h.CreateTenantOrganization(p.tenant, "Sensitive attachment B", "PROVIDER")
	p.scopedConsumerActor("attachmentsensitive", providerA, providerB,
		"health.case.read", "document.read")
	clinicalReviewGrant(p, "attachmentsensitive", "ATTACHMENT_SENSITIVE_CLINICAL_A",
		"health.clinical.read", providerA)
	clinicalReviewGrant(p, "attachmentsensitive", "ATTACHMENT_SENSITIVE_GRANT_B",
		"health.sensitive.read", providerB)
	caseID := uuid.MustParse(seed.newCaseFor(providerA))
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE'
		WHERE tenant_id=$1 AND id=$2`, p.tenant, caseID)
	reportID := uuid.New()
	reportTypeReviewInsert(p, reportID, seed.person, &providerA, &caseID, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	status, report, _ := p.request("attachmentsensitive", http.MethodGet,
		"/api/v1/medical-reports/"+reportID.String(), nil,
		map[string]string{"X-Kapsora-App": "provider", "X-Access-Purpose": "TREATMENT"})
	if status != http.StatusOK || report["projection"] != "FINANCIAL" {
		t.Fatalf("sensitive report baseline: status=%d body=%v", status, report)
	}
	store := reportAttachmentReviewWire(t, p)
	p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_SENSITIVE_UPLOAD",
		[]string{"document.upload"})
	documentID := documentAuthorityReviewCreate(t, p, "maker", providerA,
		"attachment-sensitive-create-"+uuid.NewString())
	var key string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(documentID)).Scan(&key); err != nil {
		t.Fatal(err)
	}
	store.Put("secure", key, []byte("review"))
	p.h.AdminExec(`UPDATE document.object SET bucket='secure',scan_status='CLEAN',
		byte_size=6,sha256=sha256('review'::bytea) WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(documentID))
	p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT')`,
		p.tenant, uuid.MustParse(documentID), reportID)
	path := "/api/v1/documents/" + documentID
	withPurpose := map[string]string{"X-Kapsora-App": "provider", "X-Access-Purpose": "TREATMENT"}
	status, _, _ = p.request("attachmentsensitive", http.MethodGet, path, nil, withPurpose)
	if status != http.StatusNotFound {
		t.Errorf("sensitive B grant disclosed A attachment: status=%d", status)
	}
	clinicalReviewGrant(p, "attachmentsensitive", "ATTACHMENT_SENSITIVE_GRANT_A",
		"health.sensitive.read", providerA)
	deniedCount := func() int {
		t.Helper()
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.access_event
			WHERE tenant_id=$1 AND actor_id=$2 AND resource_type='MEDICAL_REPORT'
			AND resource_id=$3 AND outcome='DENIED'`, p.tenant,
			p.actors["attachmentsensitive"].id, reportID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	beforeDenied := deniedCount()
	status, body, _ := p.request("attachmentsensitive", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusPreconditionRequired || body["code"] != "ACCESS_PURPOSE_REQUIRED" {
		t.Errorf("sensitive attachment get without purpose status=%d body=%v", status, body)
	}
	if got := deniedCount(); got != beforeDenied+1 {
		t.Errorf("missing-purpose metadata denial audit count=%d, want=%d", got, beforeDenied+1)
	}
	status, body, _ = p.request("attachmentsensitive", http.MethodGet, path, nil, withPurpose)
	if status != http.StatusOK || body["id"] != documentID {
		t.Errorf("sensitive attachment get with purpose status=%d body=%v", status, body)
	}
	status, _, _ = p.request("attachmentsensitive", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "provider", "X-Access-Projection": "FINANCIAL"})
	if status != http.StatusNotFound {
		t.Errorf("financial-only request disclosed attachment: status=%d", status)
	}
	listPath := "/api/v1/documents/?aggregateType=MEDICAL_REPORT&aggregateId=" + reportID.String()
	status, body, _ = p.request("attachmentsensitive", http.MethodGet, listPath, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK || len(body["items"].([]any)) != 0 {
		t.Errorf("sensitive attachment list without purpose status=%d body=%v", status, body)
	}
	status, body, _ = p.request("attachmentsensitive", http.MethodGet, listPath, nil, withPurpose)
	if status != http.StatusOK || len(body["items"].([]any)) != 1 {
		t.Errorf("sensitive attachment list with purpose status=%d body=%v", status, body)
	}
	beforeSign := store.presignGet
	status, body, _ = p.request("attachmentsensitive", http.MethodPost, path+"/download",
		map[string]any{}, map[string]string{"X-Kapsora-App": "provider"})
	if body["code"] != "ACCESS_PURPOSE_REQUIRED" {
		t.Errorf("sensitive attachment download without purpose status=%d body=%v", status, body)
	}
	assertDocumentDownloadRefused(t, "sensitive attachment download without purpose", store, beforeSign,
		status, body, http.StatusPreconditionRequired)
	if got := deniedCount(); got != beforeDenied+2 {
		t.Errorf("missing-purpose download denial audit count=%d, want=%d", got, beforeDenied+2)
	}
	// After the audit count above: a refused byte request is itself an audited denial.
	assertDocumentBytesRefused(t, "sensitive attachment byte route without purpose", p, "attachmentsensitive",
		documentID, map[string]string{"X-Kapsora-App": "provider"}, []byte("review"),
		http.StatusPreconditionRequired)
	status, body, _ = p.request("attachmentsensitive", http.MethodPost, path+"/download",
		map[string]any{"purposeCode": "TREATMENT"}, map[string]string{"X-Kapsora-App": "provider"})
	assertDocumentDownloadGranted(t, "sensitive attachment download with purpose", store, beforeSign,
		status, body, documentID)
	assertDocumentBytesServed(t, "sensitive attachment byte route with purpose", p, "attachmentsensitive",
		documentID, withPurpose, []byte("review"))
	otherReportID := uuid.New()
	reportTypeReviewInsert(p, otherReportID, seed.person, &providerB, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 1, 0, 0, time.UTC))
	p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT')`,
		p.tenant, uuid.MustParse(documentID), otherReportID)
	status, _, _ = p.request("attachmentsensitive", http.MethodGet, path, nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusNotFound {
		t.Errorf("sensitive A missing purpose exposed second report B via 428: status=%d", status)
	}
	beforeSign = store.presignGet
	status, body, _ = p.request("attachmentsensitive", http.MethodPost, path+"/download",
		map[string]any{}, map[string]string{"X-Kapsora-App": "provider"})
	assertDocumentDownloadRefused(t, "sensitive A download exposed second report B", store, beforeSign,
		status, body, http.StatusNotFound)
	assertDocumentBytesRefused(t, "sensitive A byte route exposed second report B", p, "attachmentsensitive",
		documentID, map[string]string{"X-Kapsora-App": "provider"}, []byte("review"), http.StatusNotFound)
}

func TestReportAttachmentAuthorityReceiptRefreshesTargetGrantAfterLockWait(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	provider := seed.provider
	otherProvider := p.h.CreateTenantOrganization(p.tenant, "Attachment wait other", "PROVIDER")
	p.scopedConsumerActor("attachmentwait", provider, otherProvider, "document.link")
	manage := clinicalReviewGrant(p, "attachmentwait", "ATTACHMENT_WAIT_MANAGE",
		"health.medical_report.manage", provider)
	reportID := uuid.New()
	reportTypeReviewInsert(p, reportID, seed.person, &provider, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	reportAttachmentReviewWire(t, p)
	p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_WAIT_UPLOAD",
		[]string{"document.upload"})
	documentID := documentAuthorityReviewCreate(t, p, "maker", provider,
		"attachment-wait-create-"+uuid.NewString())
	key := "attachment-wait-link-" + uuid.NewString()
	request := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "attachmentwait", http.MethodPost,
			"/api/v1/documents/"+documentID+"/links",
			map[string]any{"aggregateType": "MEDICAL_REPORT", "aggregateId": reportID.String(),
				"documentTypeCode": "MEDICAL_REPORT"},
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial report attachment link status=%d body=%s", first.Code, first.Body.String())
	}
	lock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.link_create'
		AND idempotency_key=$3`, p.tenant, p.actors["attachmentwait"].id, key); err != nil {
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
			t.Fatalf("receipt escaped lock: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("receipt never reached PostgreSQL lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, manage)
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case after := <-blocked:
		if after.Code < 400 || after.Header().Get("Idempotent-Replayed") == "true" ||
			bytes.Equal(after.Body.Bytes(), first.Body.Bytes()) {
			t.Errorf("revoked target grant escaped receipt wait: status=%d body=%s",
				after.Code, after.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receipt did not finish after lock release")
	}
	var links int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND object_id=$2 AND aggregate_type='MEDICAL_REPORT' AND aggregate_id=$3`,
		p.tenant, uuid.MustParse(documentID), reportID).Scan(&links); err != nil {
		t.Fatal(err)
	}
	if links != 1 {
		t.Errorf("receipt wait changed existing link count=%d", links)
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, manage)
	replay := request()
	if replay.Code != first.Code || replay.Header().Get("Idempotent-Replayed") != "true" ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) {
		t.Errorf("restored target grant changed exact receipt: status=%d body=%s",
			replay.Code, replay.Body.String())
	}
}

// Both commands must take the persisted report row lock before changing the
// active attachment set or deciding whether a CLEAN attachment exists.
func TestReportAttachmentAuthoritySubmitUnlinkSerializes(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	provider := seed.provider
	otherProvider := p.h.CreateTenantOrganization(p.tenant, "Attachment race other", "PROVIDER")
	p.scopedConsumerActor("attachmentrace", provider, otherProvider, "document.link", "document.read")
	clinicalReviewGrant(p, "attachmentrace", "ATTACHMENT_RACE_MANAGE",
		"health.medical_report.manage", provider)
	reportID := uuid.New()
	reportTypeReviewInsert(p, reportID, seed.person, &provider, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	var serviceID uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM catalog.service_definition
		WHERE tenant_id=$1 ORDER BY id LIMIT 1`, p.tenant).Scan(&serviceID); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO health.medical_report_service
		(tenant_id,report_id,service_definition_id) VALUES($1,$2,$3)`, p.tenant, reportID, serviceID)
	reportAttachmentReviewWire(t, p)
	p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_RACE_UPLOAD",
		[]string{"document.upload"})
	documentID := documentAuthorityReviewCreate(t, p, "maker", provider,
		"attachment-race-create-"+uuid.NewString())
	status, body, _ := p.request("attachmentrace", http.MethodPost,
		"/api/v1/documents/"+documentID+"/links",
		map[string]any{"aggregateType": "MEDICAL_REPORT", "aggregateId": reportID.String(),
			"documentTypeCode": "MEDICAL_REPORT"},
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "attachment-race-link-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("race setup link status=%d body=%v", status, body)
	}
	linkID := body["id"].(string)
	p.h.AdminExec(`UPDATE document.object SET bucket='secure',scan_status='CLEAN',
		byte_size=6,sha256=sha256('review'::bytea) WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(documentID))
	var version int64
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM health.medical_report
		WHERE tenant_id=$1 AND id=$2`, p.tenant, reportID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	lock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `SELECT 1 FROM health.medical_report
		WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, p.tenant, reportID); err != nil {
		t.Fatal(err)
	}
	type result struct {
		status int
		body   map[string]any
	}
	unlinked := make(chan result, 1)
	submitted := make(chan result, 1)
	go func() {
		code, got, _ := p.request("attachmentrace", http.MethodDelete,
			"/api/v1/documents/"+documentID+"/links/"+linkID, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		unlinked <- result{code, got}
	}()
	awaitReportWaits := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			var n int
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
				WHERE datname=current_database() AND pid<>pg_backend_pid()
				AND wait_event_type='Lock' AND query ILIKE '%medical_report%'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n >= want {
				return
			}
			select {
			case early := <-unlinked:
				t.Fatalf("unlink escaped report row lock: status=%d body=%v", early.status, early.body)
			default:
			}
			select {
			case early := <-submitted:
				t.Fatalf("submit escaped report row lock: status=%d body=%v", early.status, early.body)
			default:
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("only %d report command(s) reached a PostgreSQL lock wait", want-1)
	}
	awaitReportWaits(1)
	go func() {
		code, got, _ := p.request("attachmentrace", http.MethodPost,
			"/api/v1/medical-reports/"+reportID.String()+"/submit", nil,
			map[string]string{"X-Kapsora-App": "provider", "If-Match": fmt.Sprintf("\"%d\"", version),
				"Idempotency-Key": "attachment-race-submit-" + uuid.NewString()})
		submitted <- result{code, got}
	}()
	awaitReportWaits(2)
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	var unlinkResult, submitResult result
	select {
	case unlinkResult = <-unlinked:
	case <-time.After(10 * time.Second):
		t.Fatal("unlink did not finish after row lock release")
	}
	select {
	case submitResult = <-submitted:
	case <-time.After(10 * time.Second):
		t.Fatal("submit did not finish after row lock release")
	}
	var reportStatus string
	var activeLinks, protections int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT status FROM health.medical_report
		WHERE tenant_id=$1 AND id=$2`, p.tenant, reportID).Scan(&reportStatus); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND object_id=$2 AND aggregate_type='MEDICAL_REPORT' AND aggregate_id=$3`,
		p.tenant, uuid.MustParse(documentID), reportID).Scan(&activeLinks); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.medical_report_protection
		WHERE tenant_id=$1 AND object_id=$2 AND report_id=$3`,
		p.tenant, uuid.MustParse(documentID), reportID).Scan(&protections); err != nil {
		t.Fatal(err)
	}
	if protections != 1 {
		t.Errorf("serialized commands lost durable protection: count=%d", protections)
	}
	switch {
	case unlinkResult.status == http.StatusNoContent &&
		submitResult.status == http.StatusUnprocessableEntity &&
		submitResult.body["code"] == "MEDICAL_REPORT_DOCUMENT_REQUIRED" &&
		reportStatus == "DRAFT" && activeLinks == 0:
		status, _, _ := p.request("attachmentrace", http.MethodGet,
			"/api/v1/documents/"+documentID, nil, map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusNotFound {
			t.Errorf("unlinked object lost clinical protection: status=%d", status)
		}
	case submitResult.status == http.StatusOK &&
		unlinkResult.status == http.StatusConflict &&
		unlinkResult.body["code"] == "MEDICAL_REPORT_IMMUTABLE" &&
		reportStatus == "SUBMITTED" && activeLinks == 1:
		// Submission used the active CLEAN link and froze it before unlink.
	default:
		t.Errorf("submit/unlink was not serializable: submit=%d %v unlink=%d %v status=%s links=%d",
			submitResult.status, submitResult.body, unlinkResult.status, unlinkResult.body,
			reportStatus, activeLinks)
	}
}
