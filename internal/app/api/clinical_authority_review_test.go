package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	claimapp "github.com/celikbros/kapsora/internal/claim/application"
	claimpg "github.com/celikbros/kapsora/internal/claim/infrastructure/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// Authenticated sessions and persisted, app-eligible grants exercise the production
// clinical projection through the same router as ordinary provider users.
func TestClinicalAuthorityMixedProviderProjection(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Clinical review B", "PROVIDER")
	p.scopedConsumerActor("clinicalmix", a, b, "health.case.read")
	clinicalB := p.grant(p.tenant, p.actors["clinicalmix"].member,
		"CLINICAL_REVIEW_B", []string{"health.clinical.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, b, clinicalB)
	type caseSeed struct {
		id   string
		note string
	}
	create := func(provider uuid.UUID, note string) caseSeed {
		t.Helper()
		id := seed.newCaseFor(provider)
		p.h.AdminExec(`INSERT INTO health.encounter
			(tenant_id,case_id,encounter_type,started_at,branch_code,notes_clinical)
			VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z','ONCOLOGY',$3)`, p.tenant, uuid.MustParse(id), note)
		return caseSeed{id: id, note: note}
	}
	caseA := create(a, "CLINICAL_A_SENTINEL")
	caseB := create(b, "CLINICAL_B_SENTINEL")
	p.scopedConsumerActor("clinicalbase", a, b, "health.case.read")
	if status, body, _ := p.request("clinicalbase", http.MethodGet,
		"/api/v1/health-cases/"+caseA.id, nil,
		map[string]string{"X-Kapsora-App": "provider"}); status != http.StatusOK ||
		body["projection"] != "FINANCIAL" || body["encounters"].([]any)[0].(map[string]any)["notesClinical"] != nil {
		t.Fatalf("ordinary member with case read acquired clinical access: status=%d body=%v", status, body)
	}
	headers := map[string]string{"X-Kapsora-App": "provider"}
	read := func(id string) (int, map[string]any) {
		t.Helper()
		status, body, _ := p.request("clinicalmix", http.MethodGet,
			"/api/v1/health-cases/"+id, nil, headers)
		return status, body
	}
	check := func(t *testing.T, label string, body map[string]any, projection, note string) {
		t.Helper()
		if body["projection"] != projection {
			t.Fatalf("%s projection=%v want=%s body=%v", label, body["projection"], projection, body)
		}
		encounters, ok := body["encounters"].([]any)
		if !ok || len(encounters) != 1 {
			t.Fatalf("%s encounters=%v", label, body["encounters"])
		}
		got := encounters[0].(map[string]any)["notesClinical"]
		if note == "" && got != nil {
			t.Fatalf("%s leaked clinical note %v", label, got)
		}
		if note != "" && got != note {
			t.Fatalf("%s lost authorized clinical note: got=%v want=%s", label, got, note)
		}
	}
	t.Run("detail", func(t *testing.T) {
		status, body := read(caseA.id)
		if status != http.StatusOK {
			t.Fatalf("A case read: status=%d body=%v", status, body)
		}
		check(t, "A", body, "FINANCIAL", "")
		status, body = read(caseB.id)
		if status != http.StatusOK {
			t.Fatalf("B case read: status=%d body=%v", status, body)
		}
		check(t, "B", body, "CLINICAL", caseB.note)
	})
	t.Run("mixed_list", func(t *testing.T) {
		status, body, _ := p.request("clinicalmix", http.MethodGet,
			"/api/v1/health-cases/?limit=10", nil, headers)
		if status != http.StatusOK {
			t.Fatalf("case list: status=%d body=%v", status, body)
		}
		items, ok := body["items"].([]any)
		if !ok || len(items) != 2 {
			t.Fatalf("case list items=%v", body["items"])
		}
		seen := map[string]bool{}
		for _, raw := range items {
			item := raw.(map[string]any)
			id := item["id"].(string)
			switch id {
			case caseA.id:
				check(t, "A list row", item, "FINANCIAL", "")
			case caseB.id:
				check(t, "B list row", item, "CLINICAL", caseB.note)
			default:
				t.Fatalf("unexpected case %s", id)
			}
			seen[id] = true
		}
		if !seen[caseA.id] || !seen[caseB.id] {
			t.Fatalf("missing provider case: %v", seen)
		}
	})
}

func clinicalReviewRaw(t *testing.T, p *hf013nPilot, actor, method, path string,
	body any, headers map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	a := p.actors[actor]
	req.AddCookie(a.cookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", a.csrf)
	req.Header.Set("X-Tenant-ID", p.tenant.String())
	req.Header.Set("X-Kapsora-App", "provider")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	p.router.ServeHTTP(rec, req)
	return rec
}

func TestClinicalAuthorityEncounterReceiptRechecksOriginalGrant(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Receipt decoy B", "PROVIDER")
	p.scopedConsumerActor("clinicalreceipt", a, b, "health.case.manage")
	clinicalA := clinicalReviewGrant(p, "clinicalreceipt", "RECEIPT_CLINICAL_A", "health.clinical.read", a)
	_ = clinicalReviewGrant(p, "clinicalreceipt", "RECEIPT_CLINICAL_B", "health.clinical.read", b)
	caseID := seed.newCaseFor(a)
	path := "/api/v1/health-cases/" + caseID + "/encounters"
	body := map[string]any{
		"encounterType": "OUTPATIENT", "startedAt": "2026-03-15T12:00:00Z",
		"branchCode": "ONCOLOGY", "notesClinical": "RECEIPT_A_SENTINEL",
	}
	key := "clinical-receipt-" + uuid.NewString()
	request := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "clinicalreceipt", http.MethodPost, path, body,
			map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte("RECEIPT_A_SENTINEL")) {
		t.Fatalf("initial clinical command status=%d body=%s", first.Code, first.Body.String())
	}
	encounterCount := func() int {
		t.Helper()
		var n int
		if err := p.h.Admin.QueryRow(t.Context(),
			`SELECT count(*) FROM health.encounter WHERE tenant_id=$1 AND case_id=$2`,
			p.tenant, uuid.MustParse(caseID)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := encounterCount(); n != 1 {
		t.Fatalf("initial command created %d encounters", n)
	}
	claimLock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = claimLock.Rollback(context.Background()) }()
	if _, err := claimLock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='health_encounter.create' AND idempotency_key=$3`,
		p.tenant, p.actors["clinicalreceipt"].id, key); err != nil {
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
			t.Fatalf("clinical replay completed before PostgreSQL claim lock released: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("clinical replay never reached observable PostgreSQL idempotency lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, clinicalA)
	if err := claimLock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case afterWait := <-blocked:
		if afterWait.Code == http.StatusCreated || bytes.Contains(afterWait.Body.Bytes(), []byte("RECEIPT_A_SENTINEL")) {
			t.Fatalf("clinical receipt leaked after grant revoked during claim lock: status=%d body=%s", afterWait.Code, afterWait.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("clinical replay did not finish after PostgreSQL claim lock release")
	}
	if denied := request(); denied.Code == http.StatusCreated || bytes.Contains(denied.Body.Bytes(), []byte("RECEIPT_A_SENTINEL")) {
		t.Fatalf("revoked A clinical grant retrieved historical receipt: status=%d body=%s", denied.Code, denied.Body.String())
	}
	if n := encounterCount(); n != 1 {
		t.Fatalf("denied replay duplicated encounter: count=%d", n)
	}
	clinicalReviewGrant(p, "clinicalreceipt", "RECEIPT_CLINICAL_A_RESTORED", "health.clinical.read", a)
	restored := request()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored replay changed historical bytes: status=%d body=%s replay=%q", restored.Code, restored.Body.String(), restored.Header().Get("Idempotent-Replayed"))
	}
	if n := encounterCount(); n != 1 {
		t.Fatalf("restored replay duplicated encounter: count=%d", n)
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body - 'clinical'
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='health_encounter.create' AND idempotency_key=$3`,
		p.tenant, p.actors["clinicalreceipt"].id, key)
	if legacy := request(); legacy.Code == http.StatusCreated || bytes.Contains(legacy.Body.Bytes(), []byte("RECEIPT_A_SENTINEL")) {
		t.Fatalf("legacy clinical receipt without provenance leaked: status=%d body=%s", legacy.Code, legacy.Body.String())
	}
	if n := encounterCount(); n != 1 {
		t.Fatalf("legacy receipt check duplicated encounter: count=%d", n)
	}
}

func TestClinicalAuthorityLegacyFinancialReceiptRemainsReplayable(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	b := p.h.CreateTenantOrganization(p.tenant, "Financial receipt B", "PROVIDER")
	p.scopedConsumerActor("financialreceipt", seed.provider, b, "health.case.manage")
	body := map[string]any{
		"personId": seed.person.String(), "programId": seed.program.String(),
		"enrollmentId": seed.enrollment.String(), "providerOrganizationId": seed.provider.String(),
		"caseType": "INPATIENT", "openedAt": "2026-03-15T12:00:00Z",
	}
	key := "financial-receipt-" + uuid.NewString()
	request := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "financialreceipt", http.MethodPost,
			"/api/v1/health-cases/", body, map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte(`"projection":"FINANCIAL"`)) {
		t.Fatalf("initial financial case receipt status=%d body=%s", first.Code, first.Body.String())
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body - 'clinical'
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='health_case.create' AND idempotency_key=$3`,
		p.tenant, p.actors["financialreceipt"].id, key)
	replayed := request()
	if replayed.Code != first.Code || !bytes.Equal(replayed.Body.Bytes(), first.Body.Bytes()) ||
		replayed.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("legacy financial receipt changed: status=%d body=%s replay=%q", replayed.Code, replayed.Body.String(), replayed.Header().Get("Idempotent-Replayed"))
	}
	var n int
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM health.health_case WHERE tenant_id=$1 AND person_id=$2`,
		p.tenant, seed.person).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("legacy financial replay duplicated case: count=%d", n)
	}
}

func TestClinicalAuthoritySensitiveReceiptKeepsOriginalClassificationAndCurrentPurpose(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Sensitive receipt B", "PROVIDER")
	p.scopedConsumerActor("sensreceipt", a, b, "health.case.manage")
	clinicalReviewGrant(p, "sensreceipt", "SENS_RECEIPT_CLINICAL_A", "health.clinical.read", a)
	sensitiveA := clinicalReviewGrant(p, "sensreceipt", "SENS_RECEIPT_SENSITIVE_A", "health.sensitive.read", a)
	clinicalReviewGrant(p, "sensreceipt", "SENS_RECEIPT_SENSITIVE_B", "health.sensitive.read", b)
	caseID := seed.newCaseFor(a)
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(caseID))
	p.h.AdminExec(`INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at,ended_at,notes_clinical)
		VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z','2026-03-15T13:00:00Z','ORIGINAL_SENSITIVE_SENTINEL')`,
		p.tenant, uuid.MustParse(caseID))
	var version int64
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT row_version FROM health.health_case WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(caseID)).Scan(&version); err != nil {
		t.Fatal(err)
	}
	key := "sensitive-case-receipt-" + uuid.NewString()
	path := "/api/v1/health-cases/" + caseID + "/close"
	request := func(extra map[string]string) *httptest.ResponseRecorder {
		headers := map[string]string{
			"Idempotency-Key": key, "If-Match": fmt.Sprintf(`"%d"`, version), "X-Access-Purpose": "TREATMENT",
		}
		for name, value := range extra {
			headers[name] = value
		}
		return clinicalReviewRaw(t, p, "sensreceipt", http.MethodPost, path, nil, headers)
	}
	first := request(nil)
	if first.Code != http.StatusOK || !bytes.Contains(first.Body.Bytes(), []byte("ORIGINAL_SENSITIVE_SENTINEL")) ||
		!bytes.Contains(first.Body.Bytes(), []byte(`"projection":"CLINICAL"`)) {
		t.Fatalf("initial sensitive receipt status=%d body=%s", first.Code, first.Body.String())
	}
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='STANDARD' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(caseID))
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, sensitiveA)
	if denied := request(nil); denied.Code == http.StatusOK || bytes.Contains(denied.Body.Bytes(), []byte("ORIGINAL_SENSITIVE_SENTINEL")) {
		t.Fatalf("case reclassification bypassed original sensitive authority: status=%d body=%s", denied.Code, denied.Body.String())
	}
	clinicalReviewGrant(p, "sensreceipt", "SENS_RECEIPT_SENSITIVE_A_AGAIN", "health.sensitive.read", a)
	if missing := request(map[string]string{"X-Access-Purpose": ""}); missing.Code != http.StatusPreconditionRequired ||
		bytes.Contains(missing.Body.Bytes(), []byte("ORIGINAL_SENSITIVE_SENTINEL")) {
		t.Fatalf("cached original purpose supplied missing current purpose: status=%d body=%s", missing.Code, missing.Body.String())
	}
	if invalid := request(map[string]string{"X-Access-Purpose": "UNKNOWN"}); invalid.Code == http.StatusOK ||
		bytes.Contains(invalid.Body.Bytes(), []byte("ORIGINAL_SENSITIVE_SENTINEL")) {
		t.Fatalf("invalid current purpose retrieved sensitive receipt: status=%d body=%s", invalid.Code, invalid.Body.String())
	}
	if financial := request(map[string]string{"X-Access-Projection": "FINANCIAL"}); financial.Code == http.StatusOK ||
		bytes.Contains(financial.Body.Bytes(), []byte("ORIGINAL_SENSITIVE_SENTINEL")) {
		t.Fatalf("financial-only replay retrieved clinical receipt: status=%d body=%s", financial.Code, financial.Body.String())
	}
	otherPurpose := request(map[string]string{"X-Access-Purpose": "CLAIM_REVIEW"})
	if otherPurpose.Code != first.Code || !bytes.Equal(otherPurpose.Body.Bytes(), first.Body.Bytes()) ||
		otherPurpose.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("valid new purpose changed stored bytes: status=%d body=%s replay=%q", otherPurpose.Code, otherPurpose.Body.String(), otherPurpose.Header().Get("Idempotent-Replayed"))
	}
}

func TestClinicalAuthorityDiagnosisAuthoringReceiptNeedsClinicalButNoSensitiveRead(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Diagnosis decoy B", "PROVIDER")
	p.scopedConsumerActor("diagreceipt", a, b, "health.case.manage")
	clinicalReviewGrant(p, "diagreceipt", "DIAG_RECEIPT_CLINICAL_B", "health.clinical.read", b)
	caseID := seed.newCaseFor(a)
	var encounterID, codeSystemID, sensitiveCodeID uuid.UUID
	seed.scan(&encounterID, `INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at)
		VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z') RETURNING id`,
		p.tenant, uuid.MustParse(caseID))
	seed.scan(&codeSystemID, `INSERT INTO catalog.code_system
		(tenant_id,code,name,version,authority,valid_from)
		VALUES($1,'ICD10','ICD-10','2026','WHO','2026-01-01') RETURNING id`, p.tenant)
	seed.scan(&sensitiveCodeID, `INSERT INTO catalog.code_value
		(tenant_id,code_system_id,code,display,valid_from,attributes)
		VALUES($1,$2,'F32.1','Sensitive diagnosis sentinel','2026-01-01',
		'{"chapter":"V","sensitive":true}'::jsonb) RETURNING id`, p.tenant, codeSystemID)
	path := "/api/v1/encounters/" + encounterID.String() + "/diagnoses"
	body := map[string]any{"items": []any{map[string]any{
		"codeValueId": sensitiveCodeID.String(), "diagnosisType": "PRIMARY",
	}}}
	key := "diagnosis-denied-" + uuid.NewString()
	request := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "diagreceipt", http.MethodPut, path, body,
			map[string]string{"Idempotency-Key": key})
	}
	if denied := request(); denied.Code == http.StatusOK {
		t.Fatalf("B-only clinical grant authored A diagnosis: %s", denied.Body.String())
	}
	count := func() int {
		t.Helper()
		var n int
		if err := p.h.Admin.QueryRow(t.Context(),
			`SELECT count(*) FROM health.diagnosis WHERE tenant_id=$1 AND encounter_id=$2`,
			p.tenant, encounterID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != 0 {
		t.Fatalf("denied diagnosis write created %d rows", n)
	}
	clinicalA := clinicalReviewGrant(p, "diagreceipt", "DIAG_RECEIPT_CLINICAL_A", "health.clinical.read", a)
	key = "diagnosis-authoring-" + uuid.NewString()
	first := request()
	if first.Code != http.StatusOK || !bytes.Contains(first.Body.Bytes(), []byte(`"sensitive":true`)) {
		t.Fatalf("sensitive diagnosis authoring without sensitive-read or purpose failed: status=%d body=%s", first.Code, first.Body.String())
	}
	if n := count(); n != 1 {
		t.Fatalf("diagnosis authoring created %d rows", n)
	}
	replayed := request()
	if replayed.Code != first.Code || !bytes.Equal(replayed.Body.Bytes(), first.Body.Bytes()) ||
		replayed.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("diagnosis authoring replay changed without sensitive-read: status=%d body=%s", replayed.Code, replayed.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, clinicalA)
	if denied := request(); denied.Code == http.StatusOK || bytes.Contains(denied.Body.Bytes(), []byte("Sensitive diagnosis sentinel")) {
		t.Fatalf("revoked A clinical grant replayed authoring receipt: status=%d body=%s", denied.Code, denied.Body.String())
	}
	if n := count(); n != 1 {
		t.Fatalf("diagnosis replay duplicated rows: count=%d", n)
	}
}

func TestClinicalAuthorityMedicalReportMixedProvidersAndReceipt(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Report provider B", "PROVIDER")
	p.scopedConsumerActor("clinicalreport", a, b, "health.medical_report.manage", "health.case.read")
	clinicalReviewGrant(p, "clinicalreport", "REPORT_CLINICAL_B", "health.clinical.read", b)
	create := func(provider uuid.UUID, label string) (int, map[string]any, http.Header) {
		t.Helper()
		return p.request("clinicalreport", http.MethodPost, "/api/v1/medical-reports/", map[string]any{
			"personId": seed.person.String(), "issuingProviderOrganizationId": provider.String(),
			"reportType": "PSYCH_REPORT", "issuedAt": "2026-03-15",
			"validFrom": "2026-03-15", "validTo": "2026-12-31",
			"clinicalSummary": label + "_REPORT_SENTINEL",
		}, map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "report-" + label + "-" + uuid.NewString()})
	}
	status, reportA, _ := create(a, "A")
	if status != http.StatusCreated || reportA["projection"] != "FINANCIAL" ||
		reportA["clinicalSummary"] != nil || reportA["reportType"] != nil {
		t.Fatalf("A report creation leaked B-scoped clinical grant: status=%d body=%v", status, reportA)
	}
	status, reportB, _ := create(b, "B")
	if status != http.StatusCreated || reportB["projection"] != "CLINICAL" ||
		reportB["clinicalSummary"] != "B_REPORT_SENTINEL" || reportB["reportType"] != "PSYCH_REPORT" {
		t.Fatalf("B report creation lost its clinical projection: status=%d body=%v", status, reportB)
	}
	read := func(id string) (int, map[string]any) {
		t.Helper()
		code, body, _ := p.request("clinicalreport", http.MethodGet, "/api/v1/medical-reports/"+id,
			nil, map[string]string{"X-Kapsora-App": "provider"})
		return code, body
	}
	if code, detail := read(reportA["id"].(string)); code != http.StatusOK ||
		detail["projection"] != "FINANCIAL" || detail["clinicalSummary"] != nil {
		t.Fatalf("A report detail leaked: status=%d body=%v", code, detail)
	}
	if code, detail := read(reportB["id"].(string)); code != http.StatusOK ||
		detail["projection"] != "CLINICAL" || detail["clinicalSummary"] != "B_REPORT_SENTINEL" {
		t.Fatalf("B report detail lost clinical summary: status=%d body=%v", code, detail)
	}
	clinicalA := clinicalReviewGrant(p, "clinicalreport", "REPORT_CLINICAL_A", "health.clinical.read", a)
	if code, detail := read(reportA["id"].(string)); code != http.StatusOK ||
		detail["projection"] != "CLINICAL" || detail["clinicalSummary"] != "A_REPORT_SENTINEL" {
		t.Fatalf("restored A report clinical scope not reflected: status=%d body=%v", code, detail)
	}
	receiptBody := map[string]any{
		"personId": seed.person.String(), "issuingProviderOrganizationId": a.String(),
		"reportType": "ONCOLOGY", "issuedAt": "2026-03-15", "validFrom": "2026-03-15",
		"validTo": "2026-12-31", "clinicalSummary": "REPORT_RECEIPT_A_SENTINEL",
	}
	receiptKey := "report-clinical-receipt-" + uuid.NewString()
	receipt := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "clinicalreport", http.MethodPost, "/api/v1/medical-reports/",
			receiptBody, map[string]string{"Idempotency-Key": receiptKey})
	}
	first := receipt()
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte("REPORT_RECEIPT_A_SENTINEL")) {
		t.Fatalf("initial report clinical receipt status=%d body=%s", first.Code, first.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, clinicalA)
	if denied := receipt(); denied.Code == http.StatusCreated || bytes.Contains(denied.Body.Bytes(), []byte("REPORT_RECEIPT_A_SENTINEL")) {
		t.Fatalf("revoked A report clinical grant replayed receipt: status=%d body=%s", denied.Code, denied.Body.String())
	}
	clinicalReviewGrant(p, "clinicalreport", "REPORT_CLINICAL_A_RESTORED", "health.clinical.read", a)
	restored := receipt()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored report receipt changed: status=%d body=%s replay=%q", restored.Code, restored.Body.String(), restored.Header().Get("Idempotent-Replayed"))
	}
}

func TestClinicalAuthoritySensitiveInpatientReceiptKeepsOriginalCase(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Sensitive stay B", "PROVIDER")
	p.scopedConsumerActor("stayreceipt", a, b, "health.case.manage")
	clinicalReviewGrant(p, "stayreceipt", "STAY_CLINICAL_B", "health.clinical.read", b)
	sensitiveB := clinicalReviewGrant(p, "stayreceipt", "STAY_SENSITIVE_B", "health.sensitive.read", b)
	caseID := seed.newCaseFor(b)
	var codeSystem, codeValue, encounter, diagnosis uuid.UUID
	seed.scan(&codeSystem, `INSERT INTO catalog.code_system
		(tenant_id,code,name,version,authority,valid_from)
		VALUES($1,'ICD10','ICD-10','2026','WHO','2026-01-01') RETURNING id`, p.tenant)
	seed.scan(&codeValue, `INSERT INTO catalog.code_value
		(tenant_id,code_system_id,code,display,valid_from)
		VALUES($1,$2,'J06.9','Stay diagnosis sentinel','2026-01-01') RETURNING id`, p.tenant, codeSystem)
	seed.scan(&encounter, `INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at)
		VALUES($1,$2,'INPATIENT','2026-03-15T12:00:00Z') RETURNING id`, p.tenant, uuid.MustParse(caseID))
	seed.scan(&diagnosis, `INSERT INTO health.diagnosis
		(tenant_id,encounter_id,code_system_id,code_value_id,diagnosis_type,sensitive)
		VALUES($1,$2,$3,$4,'PRIMARY',false) RETURNING id`, p.tenant, encounter, codeSystem, codeValue)
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(caseID))
	body := map[string]any{
		"caseId": caseID, "providerOrganizationId": b.String(),
		"admissionAt": "2026-03-15T12:00:00Z", "estimatedDays": 1,
		"admissionDiagnosisId": diagnosis.String(),
	}
	key := "sensitive-stay-" + uuid.NewString()
	request := func(extra map[string]string) *httptest.ResponseRecorder {
		headers := map[string]string{
			"Idempotency-Key": key, "If-Match": `"none"`, "X-Access-Purpose": "TREATMENT",
		}
		for name, value := range extra {
			headers[name] = value
		}
		return clinicalReviewRaw(t, p, "stayreceipt", http.MethodPost, "/api/v1/inpatient-stays/", body, headers)
	}
	first := request(nil)
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte(`"projection":"CLINICAL"`)) ||
		!bytes.Contains(first.Body.Bytes(), []byte(diagnosis.String())) {
		t.Fatalf("initial sensitive stay receipt status=%d body=%s", first.Code, first.Body.String())
	}
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='STANDARD' WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(caseID))
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, sensitiveB)
	if denied := request(nil); denied.Code == http.StatusCreated || bytes.Contains(denied.Body.Bytes(), []byte(diagnosis.String())) {
		t.Fatalf("reclassified sensitive stay receipt leaked without original grant: status=%d body=%s", denied.Code, denied.Body.String())
	}
	clinicalReviewGrant(p, "stayreceipt", "STAY_SENSITIVE_B_RESTORED", "health.sensitive.read", b)
	if missing := request(map[string]string{"X-Access-Purpose": ""}); missing.Code != http.StatusPreconditionRequired {
		t.Fatalf("stay receipt omitted current purpose: status=%d body=%s", missing.Code, missing.Body.String())
	}
	restored := request(map[string]string{"X-Access-Purpose": "MEDICAL_REVIEW"})
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored sensitive stay receipt changed: status=%d body=%s replay=%q", restored.Code, restored.Body.String(), restored.Header().Get("Idempotent-Replayed"))
	}
	var n int
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1 AND case_id=$2`,
		p.tenant, uuid.MustParse(caseID)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("sensitive stay replays changed stay count: %d", n)
	}
}

func TestClinicalAuthorityClaimReceiptScopesOriginalProvider(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	cursors, err := httpx.NewCursorCodec([]byte("clinical-claim-review-cursor-key-32"))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := claimapp.New(claimapp.Deps{Pool: p.h.App, Repo: claimpg.New(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, claims: claims, limiter: ratelimit.NewPostgres(p.h.App)})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Claim receipt B", "PROVIDER")
	p.scopedConsumerActor("claimreceipt", a, b, "claim.create", "claim.read")
	clinicalReviewGrant(p, "claimreceipt", "CLAIM_CLINICAL_B", "health.clinical.read", b)
	var serviceID uuid.UUID
	seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	claimBody := func(provider uuid.UUID, sentinel string) map[string]any {
		return map[string]any{
			"personId": seed.person.String(), "programId": seed.program.String(),
			"enrollmentId": seed.enrollment.String(), "providerOrganizationId": provider.String(),
			"serviceDateFrom": "2026-03-15", "serviceDateTo": "2026-03-15",
			"lines": []any{map[string]any{
				"lineNo": 1, "serviceDefinitionId": serviceID.String(), "unitType": "NIGHT",
				"quantity": "1", "unitAmount": "1", "lineAmount": "1",
				"description": sentinel,
			}},
		}
	}
	create := func(provider uuid.UUID, label string) (int, map[string]any) {
		t.Helper()
		code, result, _ := p.request("claimreceipt", http.MethodPost, "/api/v1/claims/",
			claimBody(provider, label+"_CLAIM_SENTINEL"),
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "claim-" + label + "-" + uuid.NewString()})
		return code, result
	}
	if status, result := create(a, "A"); status != http.StatusCreated || result["projection"] != "FINANCIAL" ||
		bytes.Contains(mustClinicalJSON(t, result), []byte("A_CLAIM_SENTINEL")) {
		t.Fatalf("A claim creation exposed B clinical grant: status=%d body=%v", status, result)
	}
	if status, result := create(b, "B"); status != http.StatusCreated || result["projection"] != "CLINICAL" ||
		!bytes.Contains(mustClinicalJSON(t, result), []byte("B_CLAIM_SENTINEL")) {
		t.Fatalf("B claim creation lost clinical line: status=%d body=%v", status, result)
	}
	clinicalA := clinicalReviewGrant(p, "claimreceipt", "CLAIM_CLINICAL_A", "health.clinical.read", a)
	body := claimBody(a, "CLAIM_RECEIPT_A_SENTINEL")
	key := "claim-clinical-receipt-" + uuid.NewString()
	receipt := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "claimreceipt", http.MethodPost, "/api/v1/claims/", body,
			map[string]string{"Idempotency-Key": key})
	}
	first := receipt()
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte("CLAIM_RECEIPT_A_SENTINEL")) {
		t.Fatalf("initial A claim clinical receipt status=%d body=%s", first.Code, first.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, clinicalA)
	if denied := receipt(); denied.Code == http.StatusCreated || bytes.Contains(denied.Body.Bytes(), []byte("CLAIM_RECEIPT_A_SENTINEL")) {
		t.Fatalf("revoked claim A clinical grant replayed receipt: status=%d body=%s", denied.Code, denied.Body.String())
	}
	clinicalReviewGrant(p, "claimreceipt", "CLAIM_CLINICAL_A_RESTORED", "health.clinical.read", a)
	restored := receipt()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored claim receipt changed: status=%d body=%s replay=%q", restored.Code, restored.Body.String(), restored.Header().Get("Idempotent-Replayed"))
	}
}

func TestClinicalAuthorityInvoiceAllocationReceiptScopesOriginalProvider(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	cursors, err := httpx.NewCursorCodec([]byte("clinical-invoice-review-cursor-32"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, billing: billing, limiter: ratelimit.NewPostgres(p.h.App)})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Invoice receipt B", "PROVIDER")
	p.h.AdminExec(`UPDATE directory.organization org SET tax_number_cipher=decode('00','hex'),
		tax_number_hash=sha256(rel.id::text::bytea) FROM directory.tenant_organization rel
		WHERE rel.tenant_id=$1 AND rel.id IN($2,$3) AND rel.organization_id=org.id`, p.tenant, a, b)
	p.scopedConsumerActor("invoicereceipt", a, b, "invoice.manage", "invoice.read")
	clinicalA := clinicalReviewGrant(p, "invoicereceipt", "INVOICE_CLINICAL_A", "health.clinical.read", a)
	clinicalReviewGrant(p, "invoicereceipt", "INVOICE_CLINICAL_B", "health.clinical.read", b)
	createBody := map[string]any{
		"providerOrganizationId": a.String(), "domainCode": "CARE", "currencyCode": "TRY",
		"invoiceNumber": "CLINICAL-REVIEW-A", "invoiceDate": "2026-03-15",
		"lineExtensionAmount": "1", "taxAmount": "0", "payableAmount": "1",
	}
	status, created, createdHeaders := p.request("invoicereceipt", http.MethodPost, "/api/v1/invoices/",
		createBody, map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "invoice-clinical-create-" + uuid.NewString()})
	if status != http.StatusCreated || created["projection"] != "CLINICAL" {
		t.Fatalf("initial A invoice projection status=%d body=%v", status, created)
	}
	invoiceID := uuid.MustParse(created["id"].(string))
	var serviceID, claimID, versionID, lineID uuid.UUID
	seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	seed.scan(&claimID, `INSERT INTO claim.claim
		(tenant_id,reference,person_id,program_id,enrollment_id,provider_organization_id,
		service_date_from,service_date_to,status)
		VALUES($1,'CLINICAL-INVOICE-CLAIM',$2,$3,$4,$5,'2026-03-15','2026-03-15','APPROVED') RETURNING id`,
		p.tenant, seed.person, seed.program, seed.enrollment, a)
	seed.scan(&versionID, `INSERT INTO claim.claim_version
		(tenant_id,claim_id,version_no,status,submitted_at)
		VALUES($1,$2,1,'SUBMITTED',clock_timestamp()) RETURNING id`, p.tenant, claimID)
	seed.scan(&lineID, `INSERT INTO claim.claim_line
		(tenant_id,version_id,line_no,service_definition_id,unit_type,quantity,line_amount,description)
		VALUES($1,$2,1,$3,'NIGHT',1,1,'INVOICE_A_DESCRIPTION_SENTINEL') RETURNING id`,
		p.tenant, versionID, serviceID)
	p.h.AdminExec(`INSERT INTO claim.line_decision
		(tenant_id,line_id,decided_in_version_no,decision,approved_quantity,approved_amount,
		payer_amount,member_amount,reason_code,stage)
		VALUES($1,$2,1,'APPROVED',1,1,1,0,'CONTRACT_PRICE','AUTO')`, p.tenant, lineID)
	p.h.AdminExec(`INSERT INTO billing.invoice_claim
		(tenant_id,invoice_id,claim_id,claim_version_no,allocated_amount,claim_status_before)
		VALUES($1,$2,$3,1,1,'APPROVED')`, p.tenant, invoiceID, claimID)
	key := "invoice-clinical-patch-" + uuid.NewString()
	receipt := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "invoicereceipt", http.MethodPatch,
			"/api/v1/invoices/"+invoiceID.String(), map[string]any{"payerOrganizationId": nil},
			map[string]string{"Idempotency-Key": key, "If-Match": createdHeaders.Get("ETag"),
				"Content-Type": "application/merge-patch+json", "X-Access-Purpose": "UNRELATED"})
	}
	first := receipt()
	if first.Code != http.StatusOK || !bytes.Contains(first.Body.Bytes(), []byte("INVOICE_A_DESCRIPTION_SENTINEL")) ||
		!bytes.Contains(first.Body.Bytes(), []byte(`"projection":"CLINICAL"`)) {
		t.Fatalf("initial invoice clinical allocation receipt status=%d body=%s", first.Code, first.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, clinicalA)
	if denied := receipt(); denied.Code == http.StatusOK || bytes.Contains(denied.Body.Bytes(), []byte("INVOICE_A_DESCRIPTION_SENTINEL")) {
		t.Fatalf("revoked A clinical grant replayed invoice allocation: status=%d body=%s", denied.Code, denied.Body.String())
	}
	restoredGrant := clinicalReviewGrant(p, "invoicereceipt", "INVOICE_CLINICAL_A_RESTORED", "health.clinical.read", a)
	restored := receipt()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored invoice allocation receipt changed: status=%d body=%s replay=%q", restored.Code, restored.Body.String(), restored.Header().Get("Idempotent-Replayed"))
	}
	var updated, audits int
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM billing.invoice
		WHERE tenant_id=$1 AND id=$2 AND status='DRAFT' AND row_version>1`, p.tenant, invoiceID).Scan(&updated); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND resource_id=$2 AND action_code='invoice.update'`, p.tenant, invoiceID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if updated != 1 || audits != 1 {
		t.Fatalf("invoice replay changed business effects: updated=%d audits=%d", updated, audits)
	}
	// A returned invoice's allocation is copied into a correction. The newly
	// created receipt must protect the copied claim description as well.
	p.h.AdminExec(`UPDATE billing.invoice SET status='RETURNED',submitted_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, p.tenant, invoiceID)
	correctionBody := map[string]any{}
	for field, value := range createBody {
		correctionBody[field] = value
	}
	correctionBody["supersedesInvoiceId"] = invoiceID.String()
	correctionKey := "invoice-clinical-correction-" + uuid.NewString()
	correction := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "invoicereceipt", http.MethodPost, "/api/v1/invoices/",
			correctionBody, map[string]string{"Idempotency-Key": correctionKey, "X-Access-Purpose": "UNRELATED"})
	}
	copyFirst := correction()
	if copyFirst.Code != http.StatusCreated ||
		!bytes.Contains(copyFirst.Body.Bytes(), []byte("INVOICE_A_DESCRIPTION_SENTINEL")) {
		t.Fatalf("correction failed to copy protected allocation: status=%d body=%s", copyFirst.Code, copyFirst.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, restoredGrant)
	if denied := correction(); denied.Code == http.StatusCreated ||
		bytes.Contains(denied.Body.Bytes(), []byte("INVOICE_A_DESCRIPTION_SENTINEL")) {
		t.Fatalf("revoked A clinical grant replayed copied allocation: status=%d body=%s", denied.Code, denied.Body.String())
	}
	clinicalReviewGrant(p, "invoicereceipt", "INVOICE_CLINICAL_A_CORRECTION", "health.clinical.read", a)
	copyRestored := correction()
	if copyRestored.Code != copyFirst.Code || !bytes.Equal(copyRestored.Body.Bytes(), copyFirst.Body.Bytes()) ||
		copyRestored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("correction receipt replay changed: status=%d body=%s replay=%q", copyRestored.Code, copyRestored.Body.String(), copyRestored.Header().Get("Idempotent-Replayed"))
	}
}

func mustClinicalJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func clinicalReviewGrant(p *hf013nPilot, actor, code, permission string, provider uuid.UUID) uuid.UUID {
	p.t.Helper()
	grant := p.grant(p.tenant, p.actors[actor].member, code, []string{permission})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, provider, grant)
	return grant
}

func TestClinicalAuthoritySensitiveGrantsMatchTheSameCase(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Sensitive review B", "PROVIDER")
	p.scopedConsumerActor("clinicalsens", a, b, "health.case.read")
	clinicalA := clinicalReviewGrant(p, "clinicalsens", "CLINICAL_A", "health.clinical.read", a)
	_ = clinicalReviewGrant(p, "clinicalsens", "SENSITIVE_B", "health.sensitive.read", b)
	id := seed.newCaseFor(a)
	p.h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE' WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id))
	p.h.AdminExec(`INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at,notes_clinical)
		VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z','SENSITIVE_A_SENTINEL')`, p.tenant, uuid.MustParse(id))
	path := "/api/v1/health-cases/" + id
	app := "provider"
	read := func(purpose string) (int, map[string]any) {
		t.Helper()
		headers := map[string]string{"X-Kapsora-App": app}
		if purpose != "" {
			headers["X-Access-Purpose"] = purpose
		}
		status, body, _ := p.request("clinicalsens", http.MethodGet, path, nil, headers)
		return status, body
	}
	for _, purpose := range []string{"", "TREATMENT"} {
		status, body := read(purpose)
		if status != http.StatusOK || body["projection"] != "FINANCIAL" {
			t.Fatalf("B sensitive grant exposed A for purpose %q: status=%d body=%v", purpose, status, body)
		}
		encounter := body["encounters"].([]any)[0].(map[string]any)
		if encounter["notesClinical"] != nil {
			t.Fatalf("A sensitive note leaked under B grant: %v", encounter)
		}
	}
	sensitiveA := clinicalReviewGrant(p, "clinicalsens", "SENSITIVE_A", "health.sensitive.read", a)
	if status, body := read(""); status != http.StatusPreconditionRequired || body["code"] != "ACCESS_PURPOSE_REQUIRED" {
		t.Fatalf("aligned sensitive grant did not demand purpose: status=%d body=%v", status, body)
	}
	if status, body := read("TREATMENT"); status != http.StatusOK || body["projection"] != "CLINICAL" ||
		body["encounters"].([]any)[0].(map[string]any)["notesClinical"] != "SENSITIVE_A_SENTINEL" {
		t.Fatalf("aligned sensitive grant did not yield A note: status=%d body=%v", status, body)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, clinicalA)
	if status, body := read("TREATMENT"); status != http.StatusOK || body["projection"] != "FINANCIAL" {
		t.Fatalf("sensitive A without clinical A yielded clinical projection: status=%d body=%v", status, body)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, sensitiveA)
	p.grant(p.tenant, p.actors["clinicalsens"].member, "CLINICAL_TENANT", []string{"health.clinical.read"})
	app = ""
	if status, body := read("TREATMENT"); status != http.StatusOK || body["projection"] != "FINANCIAL" {
		t.Fatalf("tenant clinical plus B sensitive leaked A: status=%d body=%v", status, body)
	}
	clinicalReviewGrant(p, "clinicalsens", "SENSITIVE_A_RESTORED", "health.sensitive.read", a)
	if status, body := read("TREATMENT"); status != http.StatusOK || body["projection"] != "CLINICAL" {
		t.Fatalf("tenant clinical plus A sensitive denied A: status=%d body=%v", status, body)
	}
}

func TestClinicalAuthorityPersonBindingIsExactAndUnambiguous(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Person grant decoy provider", "PROVIDER")
	caseA := seed.newCaseFor(a)
	p.h.AdminExec(`INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at,notes_clinical)
		VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z','PERSON_A_SENTINEL')`, p.tenant, uuid.MustParse(caseA))
	var sponsor, plan, personB, sponsorMemberB, enrollmentB, caseB uuid.UUID
	seed.scan(&sponsor, `SELECT sponsor_tenant_organization_id FROM benefit.program WHERE tenant_id=$1 AND id=$2`, p.tenant, seed.program)
	seed.scan(&plan, `SELECT plan_id FROM benefit.enrollment WHERE tenant_id=$1 AND id=$2`, p.tenant, seed.enrollment)
	seed.scan(&personB, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Second','Member','second member') RETURNING id`, p.tenant)
	seed.scan(&sponsorMemberB, `INSERT INTO party.sponsor_membership
		(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,status,valid_period)
		VALUES($1,$2,$3,'MEMBER','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, personB, sponsor)
	seed.scan(&enrollmentB, `INSERT INTO benefit.enrollment
		(tenant_id,sponsor_membership_id,plan_id,status,valid_period)
		VALUES($1,$2,$3,'ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, sponsorMemberB, plan)
	seed.scan(&caseB, `INSERT INTO health.health_case
		(tenant_id,person_id,program_id,enrollment_id,case_type,provider_organization_id,opened_at)
		VALUES($1,$2,$3,$4,'INPATIENT',$5,'2026-03-15T12:00:00Z') RETURNING id`,
		p.tenant, personB, seed.program, enrollmentB, a)
	p.h.AdminExec(`INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at,notes_clinical)
		VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z','PERSON_B_SENTINEL')`, p.tenant, caseB)
	grantA, _ := p.scopedConsumerActor("clinicalperson", a, b, "health.clinical.read")
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE id=$2`, seed.person, grantA)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE tenant_id=$1 AND tenant_membership_id=$2 AND scope_id=$3`, p.tenant, p.actors["clinicalperson"].member, b)
	// Base case access and clinical visibility are independent: the provider
	// grant opens its cases, while the PERSON grant controls only clinical fields.
	_ = clinicalReviewGrant(p, "clinicalperson", "PERSON_CLINICAL_BASE_A", "health.case.read", a)
	read := func(id string) (int, map[string]any) {
		t.Helper()
		status, body, _ := p.request("clinicalperson", http.MethodGet,
			"/api/v1/health-cases/"+id, nil,
			map[string]string{"X-Kapsora-App": ""})
		return status, body
	}
	if status, body := read(caseA); status != http.StatusOK || body["projection"] != "CLINICAL" ||
		body["encounters"].([]any)[0].(map[string]any)["notesClinical"] != "PERSON_A_SENTINEL" {
		t.Fatalf("valid person A grant did not expose own case: status=%d body=%v", status, body)
	}
	if status, body := read(caseB.String()); status != http.StatusOK || body["projection"] != "FINANCIAL" ||
		body["encounters"].([]any)[0].(map[string]any)["notesClinical"] != nil {
		t.Fatalf("person A clinical grant did not preserve person B's financial projection: status=%d body=%v", status, body)
	}
	// Moving the sole permitted PERSON binding must withdraw A's clinical
	// projection; the database prohibits two PERSON grants per membership.
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, personB, grantA)
	if status, body := read(caseA); status != http.StatusOK || body["projection"] != "FINANCIAL" ||
		body["encounters"].([]any)[0].(map[string]any)["notesClinical"] != nil {
		t.Fatalf("moved person binding did not withdraw clinical A: status=%d body=%v", status, body)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, seed.person, grantA)
	if status, body := read(caseA); status != http.StatusOK || body["projection"] != "CLINICAL" {
		t.Fatalf("restored unambiguous person binding denied A: status=%d body=%v", status, body)
	}
}
