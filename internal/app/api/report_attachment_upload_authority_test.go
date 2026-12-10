package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A digest match does not return a report-protected logical document to an
// uploader without that report's clinical projection. The ordinary upload
// reservation remains available.
func TestReportAttachmentProtectedDigestMissReservesIndependentUpload(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	store := reportAttachmentReviewWire(t, p)
	p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_UPLOAD_DIGEST", []string{"document.upload"})
	reportID := uuid.New()
	reportTypeReviewInsert(p, reportID, seed.person, &seed.provider, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	protectedID := documentAuthorityReviewCreate(t, p, "maker", seed.provider, "protected-digest-source-"+uuid.NewString())
	content := []byte("protected clinical bytes")
	digest := sha256.Sum256(content)
	p.h.AdminExec(`UPDATE document.object SET bucket='secure',scan_status='CLEAN',
 byte_size=$3,sha256=$4,original_filename='DIAGNOSIS_SENTINEL.pdf'
 WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(protectedID), len(content), digest[:])
	p.h.AdminExec(`INSERT INTO document.link
 (tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
 VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT')`, p.tenant, uuid.MustParse(protectedID), reportID)
	before := store.presignPut
	status, body, _ := p.request("maker", http.MethodPost, "/api/v1/documents/", map[string]any{
		"originalFilename": "independent.pdf", "contentType": "application/pdf",
		"byteSize": len(content), "sha256": hex.EncodeToString(digest[:]),
		"ownerOrganizationId": seed.provider.String(),
	}, map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "protected-digest-miss-" + uuid.NewString()})
	if status != http.StatusCreated || body["upload"] == nil ||
		body["document"].(map[string]any)["id"] == protectedID || store.presignPut != before+1 ||
		strings.Contains(strings.ToUpper(body["document"].(map[string]any)["originalFilename"].(string)), "DIAGNOSIS_SENTINEL") {
		t.Fatalf("protected digest disclosed/reused instead of independent upload: status=%d body=%v puts=%d", status, body, store.presignPut-before)
	}
}

// Stored upload responses carry object metadata. Replaying them after a report
// relation appears must use current clinical authority and current purpose.
func TestReportAttachmentUploadReceiptsAndCompleteUseCurrentDisclosure(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	store := reportAttachmentReviewWire(t, p)
	p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_UPLOAD_RECEIPT", []string{"document.upload"})
	reportID := uuid.New()
	reportTypeReviewInsert(p, reportID, seed.person, &seed.provider, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	createKey := "protected-create-receipt-" + uuid.NewString()
	create := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "maker", http.MethodPost, "/api/v1/documents/",
			map[string]any{"originalFilename": "private.pdf", "contentType": "application/pdf",
				"byteSize": 6, "ownerOrganizationId": seed.provider.String()},
			map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": createKey})
	}
	first := create()
	if first.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", first.Code, first.Body.String())
	}
	objectID := uuid.MustParse(documentAuthorityReviewJSON(t, first)["document"].(map[string]any)["id"].(string))
	var objectKey string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object
 WHERE tenant_id=$1 AND id=$2`, p.tenant, objectID).Scan(&objectKey); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO document.link
 (tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
 VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT')`, p.tenant, objectID, reportID)
	if replay := create(); replay.Code == http.StatusCreated || replay.Header().Get("Idempotent-Replayed") == "true" {
		t.Errorf("unprivileged create receipt replayed protected metadata: status=%d", replay.Code)
	}
	content := []byte("review")
	store.Put("quarantine", objectKey, content)
	digest := sha256.Sum256(content)
	completeBody := map[string]any{"sha256": hex.EncodeToString(digest[:]), "byteSize": len(content)}
	completeKey := "protected-complete-receipt-" + uuid.NewString()
	complete := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "maker", http.MethodPost,
			"/api/v1/documents/"+objectID.String()+"/complete", completeBody,
			map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": completeKey})
	}
	beforeProbe := store.exists
	denied := documentAuthorityReviewRaw(p, "maker", http.MethodPost,
		"/api/v1/documents/"+objectID.String()+"/complete", completeBody,
		map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "protected-complete-denied-" + uuid.NewString()})
	if denied.Code != http.StatusNotFound || store.exists != beforeProbe {
		t.Errorf("protected complete reached storage without clinical authority: status=%d probes=%d", denied.Code, store.exists-beforeProbe)
	}
	readGrant := p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_UPLOAD_CLINICAL",
		[]string{"health.case.read", "health.clinical.read"})
	if replay := create(); replay.Code != first.Code || replay.Header().Get("Idempotent-Replayed") != "true" ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) {
		t.Errorf("eligible create receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	completed := complete()
	if completed.Code != http.StatusOK {
		t.Fatalf("authorized complete status=%d body=%s", completed.Code, completed.Body.String())
	}
	if replay := complete(); replay.Code != completed.Code || replay.Header().Get("Idempotent-Replayed") != "true" ||
		!bytes.Equal(replay.Body.Bytes(), completed.Body.Bytes()) {
		t.Errorf("eligible complete receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	caseID := uuid.MustParse(seed.newCaseFor(seed.provider))
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE' WHERE tenant_id=$1 AND id=$2`, p.tenant, caseID)
	p.h.AdminExec(`UPDATE health.medical_report SET case_id=$3 WHERE tenant_id=$1 AND id=$2`, p.tenant, reportID, caseID)
	p.grant(p.tenant, p.actors["maker"].member, "ATTACHMENT_UPLOAD_SENSITIVE", []string{"health.sensitive.read"})
	if replay := create(); replay.Code == http.StatusCreated || replay.Header().Get("Idempotent-Replayed") == "true" {
		t.Errorf("sensitive create receipt replayed without current purpose: status=%d", replay.Code)
	}
	if replay := complete(); replay.Code == http.StatusOK || replay.Header().Get("Idempotent-Replayed") == "true" {
		t.Errorf("sensitive complete receipt replayed without current purpose: status=%d", replay.Code)
	}
	withPurpose := func(path string, body any, key string) *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "maker", http.MethodPost, path, body,
			map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": key,
				"X-Access-Purpose": "TREATMENT", "X-Access-Reason": "attachment%20review"})
	}
	if replay := withPurpose("/api/v1/documents/", map[string]any{
		"originalFilename": "private.pdf", "contentType": "application/pdf", "byteSize": 6,
		"ownerOrganizationId": seed.provider.String(),
	}, createKey); replay.Code != first.Code || replay.Header().Get("Idempotent-Replayed") != "true" ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) {
		t.Errorf("current purpose did not allow exact create receipt: status=%d body=%s", replay.Code, replay.Body.String())
	}
	if replay := withPurpose("/api/v1/documents/"+objectID.String()+"/complete", completeBody, completeKey); replay.Code != completed.Code || replay.Header().Get("Idempotent-Replayed") != "true" ||
		!bytes.Equal(replay.Body.Bytes(), completed.Body.Bytes()) {
		t.Errorf("current purpose did not allow exact complete receipt: status=%d body=%s", replay.Code, replay.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant
 SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, readGrant)
	if replay := complete(); replay.Code == http.StatusOK || replay.Header().Get("Idempotent-Replayed") == "true" {
		t.Errorf("revoked clinical authority replayed complete response: status=%d", replay.Code)
	}
}
