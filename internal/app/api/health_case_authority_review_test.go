package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Authenticated provider grants must keep the scope of health.case.read
// separate from clinical or other permissions on the same session.
func TestHealthCaseAuthorityReadUsesReadGrant(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Case read decoy B", "PROVIDER")
	_, role := p.scopedConsumerActor("casereadscope", a, b, "health.case.read")
	caseA := seed.newCaseFor(a)
	caseB := seed.newCaseFor(b)
	headers := map[string]string{"X-Kapsora-App": "provider"}
	if status, body, _ := p.request("casereadscope", http.MethodGet,
		"/api/v1/health-cases/"+caseB, nil, headers); status != http.StatusOK {
		t.Fatalf("two same-permission organizations did not include B: status=%d body=%v", status, body)
	}
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["casereadscope"].member, role, b)
	clinicalB := p.grant(p.tenant, p.actors["casereadscope"].member,
		"CASE_READ_UNRELATED_CLINICAL_B", []string{"health.clinical.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		b, clinicalB)
	for _, tc := range []struct {
		id   string
		want int
	}{
		{caseA, http.StatusOK},
		{caseB, http.StatusNotFound},
	} {
		status, body, _ := p.request("casereadscope", http.MethodGet,
			"/api/v1/health-cases/"+tc.id, nil, headers)
		if status != tc.want {
			t.Fatalf("case %s status=%d want=%d body=%v", tc.id, status, tc.want, body)
		}
	}
}

type healthCaseReviewReceipt struct {
	name, command, method, path string
	body                        any
	headers                     map[string]string
	first                       *httptest.ResponseRecorder
}

func healthCaseReviewEffects(t *testing.T, p *hf013nPilot) [7]int64 {
	t.Helper()
	var out [7]int64
	queries := []string{
		`SELECT count(*) FROM health.health_case WHERE tenant_id=$1`,
		`SELECT count(*) FROM health.encounter WHERE tenant_id=$1`,
		`SELECT count(*) FROM health.diagnosis WHERE tenant_id=$1`,
		`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code IN
			('health_case.create','health_case.close','health_encounter.create',
			 'health_encounter.end','health_diagnosis.put')`,
		`SELECT count(*) FROM audit.access_event WHERE tenant_id=$1`,
		`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`,
		`SELECT count(*) FROM system.idempotency_record WHERE tenant_id=$1`,
	}
	for i, q := range queries {
		if err := p.h.Admin.QueryRow(context.Background(), q, p.tenant).Scan(&out[i]); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// Every stored successful command remains bound to the original case provider.
// A valid manage(B) permission cannot replay A, even for a legacy FINANCIAL
// receipt; restoring the same A grant returns the original bytes and ETag.
func TestHealthCaseAuthorityFiveStoredReceiptsRecheckManageScope(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a, b := seed.provider, p.h.CreateTenantOrganization(p.tenant, "Case receipt B", "PROVIDER")
	manageA, _ := p.scopedConsumerActor("casereceipt", a, b, "health.case.manage")
	clinicalReviewGrant(p, "casereceipt", "CASE_RECEIPT_UNRELATED_READ_B", "health.case.read", b)
	var receipts []healthCaseReviewReceipt
	perform := func(name, command, method, path string, body any, headers map[string]string, want int) map[string]any {
		t.Helper()
		if headers == nil {
			headers = map[string]string{}
		}
		headers["Idempotency-Key"] = "case-receipt-" + name + "-" + uuid.NewString()
		first := clinicalReviewRaw(t, p, "casereceipt", method, path, body, headers)
		if first.Code != want {
			t.Fatalf("first %s status=%d want=%d body=%s", name, first.Code, want, first.Body.String())
		}
		var parsed map[string]any
		if err := json.Unmarshal(first.Body.Bytes(), &parsed); err != nil {
			t.Fatalf("first %s JSON: %v", name, err)
		}
		receipts = append(receipts, healthCaseReviewReceipt{name, command, method, path, body, headers, first})
		return parsed
	}
	create := perform("create", "health_case.create", http.MethodPost,
		"/api/v1/health-cases/", map[string]any{
			"personId": seed.person.String(), "programId": seed.program.String(),
			"enrollmentId": seed.enrollment.String(), "providerOrganizationId": a.String(),
			"caseType": "INPATIENT", "openedAt": "2026-03-15T12:00:00Z",
		}, nil, http.StatusCreated)
	if create["projection"] != "FINANCIAL" {
		t.Fatalf("manage-only case create lost financial projection: %v", create)
	}
	caseID, _ := create["id"].(string)
	if _, err := uuid.Parse(caseID); err != nil {
		t.Fatalf("invalid created case ID %q: %v", caseID, err)
	}
	// Old financial receipts lack clinical envelope metadata. Recovery must use
	// the immutable case row rather than the request's replaceable provider.
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body - 'clinical'
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='health_case.create' AND idempotency_key=$3`,
		p.tenant, p.actors["casereceipt"].id, receipts[0].headers["Idempotency-Key"])
	clinicalReviewGrant(p, "casereceipt", "CASE_RECEIPT_CLINICAL_A", "health.clinical.read", a)
	encounter := perform("encounter-create", "health_encounter.create", http.MethodPost,
		"/api/v1/health-cases/"+caseID+"/encounters", map[string]any{
			"encounterType": "OUTPATIENT", "startedAt": "2026-03-15T12:00:00Z",
			"notesClinical": "CASE_RECEIPT_NOTE_A",
		}, nil, http.StatusCreated)
	encounterID, _ := encounter["id"].(string)
	var codeSystem, code uuid.UUID
	seed.scan(&codeSystem, `INSERT INTO catalog.code_system
		(tenant_id,code,name,version,authority,valid_from)
		VALUES($1,'ICD10','ICD-10','2026','WHO','2026-01-01') RETURNING id`, p.tenant)
	seed.scan(&code, `INSERT INTO catalog.code_value
		(tenant_id,code_system_id,code,display,valid_from,attributes)
		VALUES($1,$2,'Z00.0','Case receipt diagnosis','2026-01-01','{}'::jsonb) RETURNING id`,
		p.tenant, codeSystem)
	perform("diagnosis-put", "health_diagnosis.put", http.MethodPut,
		"/api/v1/encounters/"+encounterID+"/diagnoses", map[string]any{
			"items": []any{map[string]any{"codeValueId": code.String(), "diagnosisType": "PRIMARY"}},
		}, nil, http.StatusOK)
	var encounterVersion, caseVersion int64
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT row_version FROM health.encounter WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(encounterID)).Scan(&encounterVersion); err != nil {
		t.Fatal(err)
	}
	perform("encounter-end", "health_encounter.end", http.MethodPost,
		"/api/v1/encounters/"+encounterID+"/end", map[string]any{
			"endedAt": "2026-03-15T13:00:00Z",
		}, map[string]string{"If-Match": fmt.Sprintf(`"%d"`, encounterVersion)}, http.StatusOK)
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT row_version FROM health.health_case WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(caseID)).Scan(&caseVersion); err != nil {
		t.Fatal(err)
	}
	perform("close", "health_case.close", http.MethodPost,
		"/api/v1/health-cases/"+caseID+"/close", nil,
		map[string]string{"If-Match": fmt.Sprintf(`"%d"`, caseVersion)}, http.StatusOK)
	if len(receipts) != 5 {
		t.Fatalf("captured %d receipts, want five", len(receipts))
	}
	replay := func(receipt healthCaseReviewReceipt) *httptest.ResponseRecorder {
		t.Helper()
		return clinicalReviewRaw(t, p, "casereceipt", receipt.method, receipt.path,
			receipt.body, receipt.headers)
	}
	baseline := healthCaseReviewEffects(t, p)
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, manageA)
	for _, receipt := range receipts {
		denied := replay(receipt)
		if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), receipt.first.Body.Bytes()) ||
			bytes.Contains(denied.Body.Bytes(), []byte("CASE_RECEIPT_NOTE_A")) {
			t.Fatalf("%s replay escaped revoked manage(A): status=%d body=%s", receipt.name, denied.Code, denied.Body.String())
		}
		if got := healthCaseReviewEffects(t, p); got != baseline {
			t.Fatalf("denied %s replay changed business effects %v -> %v", receipt.name, baseline, got)
		}
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, manageA)
	for _, receipt := range receipts {
		restored := replay(receipt)
		if restored.Code != receipt.first.Code || !bytes.Equal(restored.Body.Bytes(), receipt.first.Body.Bytes()) ||
			restored.Header().Get("ETag") != receipt.first.Header().Get("ETag") ||
			restored.Header().Get("Idempotent-Replayed") != "true" {
			t.Fatalf("%s restored replay differs: status=%d body=%s ETag=%q replay=%q", receipt.name,
				restored.Code, restored.Body.String(), restored.Header().Get("ETag"), restored.Header().Get("Idempotent-Replayed"))
		}
		if got := healthCaseReviewEffects(t, p); got != baseline {
			t.Fatalf("restored %s replay changed effects %v -> %v", receipt.name, baseline, got)
		}
	}
}

// The replay gate must refresh manage(A) after the idempotency claim lock.
// Checking only before waiting would return the stored financial case body.
func TestHealthCaseAuthorityReceiptRechecksManageAfterPostgresWait(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a, b := seed.provider, p.h.CreateTenantOrganization(p.tenant, "Case wait B", "PROVIDER")
	manageA, _ := p.scopedConsumerActor("casewait", a, b, "health.case.manage")
	clinicalReviewGrant(p, "casewait", "CASE_WAIT_READ_B", "health.case.read", b)
	key := "case-manage-wait-" + uuid.NewString()
	body := map[string]any{
		"personId": seed.person.String(), "programId": seed.program.String(),
		"enrollmentId": seed.enrollment.String(), "providerOrganizationId": a.String(),
		"caseType": "INPATIENT", "openedAt": "2026-03-15T12:00:00Z",
	}
	request := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "casewait", http.MethodPost,
			"/api/v1/health-cases/", body, map[string]string{"Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte(`"projection":"FINANCIAL"`)) {
		t.Fatalf("initial financial receipt status=%d body=%s", first.Code, first.Body.String())
	}
	baseline := healthCaseReviewEffects(t, p)
	claimLock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = claimLock.Rollback(context.Background()) }()
	if _, err := claimLock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='health_case.create' AND idempotency_key=$3`,
		p.tenant, p.actors["casewait"].id, key); err != nil {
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
			t.Fatalf("replay completed before PostgreSQL claim lock released: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("replay never reached observable PostgreSQL idempotency lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, manageA)
	if err := claimLock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case afterWait := <-blocked:
		if afterWait.Code != http.StatusForbidden || bytes.Equal(afterWait.Body.Bytes(), first.Body.Bytes()) {
			t.Fatalf("revoked manage(A) replay escaped lock wait: status=%d body=%s", afterWait.Code, afterWait.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("replay did not finish after PostgreSQL lock release")
	}
	if got := healthCaseReviewEffects(t, p); got != baseline {
		t.Fatalf("denied lock-wait replay changed business effects %v -> %v", baseline, got)
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, manageA)
	restored := request()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("ETag") != first.Header().Get("ETag") ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored wait receipt differs: status=%d body=%s ETag=%q replay=%q", restored.Code,
			restored.Body.String(), restored.Header().Get("ETag"), restored.Header().Get("Idempotent-Replayed"))
	}
	if got := healthCaseReviewEffects(t, p); got != baseline {
		t.Fatalf("restored lock-wait replay changed business effects %v -> %v", baseline, got)
	}
}

// AppAny may combine a real TENANT base grant with unrelated organization and
// PERSON grants. The tenant grant wins for the selected permission; a provider
// app cannot borrow it, and PERSON/zero-organization grants alone confer no
// case-provider boundary.
func TestHealthCaseAuthorityTenantAndAppScopeProvenance(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a, b := seed.provider, p.h.CreateTenantOrganization(p.tenant, "Case tenant B", "PROVIDER")
	p.scopedConsumerActor("casetenantapp", a, b, "health.clinical.read")
	actor := p.actors["casetenantapp"]
	tenantGrant := p.grant(p.tenant, actor.member, "CASE_TENANT_BASE",
		[]string{"health.case.read", "health.case.manage"})
	personGrant := p.grant(p.tenant, actor.member, "CASE_PERSON_BASE",
		[]string{"health.case.read", "health.case.manage"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE id=$2`,
		seed.person, personGrant)
	zeroGrant := p.grant(p.tenant, actor.member, "CASE_ZERO_ORG_BASE",
		[]string{"health.case.read", "health.case.manage"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		uuid.Nil, zeroGrant)
	caseA, caseB := seed.newCaseFor(a), seed.newCaseFor(b)
	var nilCase uuid.UUID
	seed.scan(&nilCase, `INSERT INTO health.health_case
		(tenant_id,person_id,program_id,enrollment_id,case_type,opened_at)
		VALUES($1,$2,$3,$4,'INPATIENT',$5) RETURNING id`,
		p.tenant, seed.person, seed.program, seed.enrollment, seed.clock())
	anyApp := map[string]string{"X-Kapsora-App": ""}
	for _, id := range []string{caseA, caseB, nilCase.String()} {
		status, body, _ := p.request("casetenantapp", http.MethodGet,
			"/api/v1/health-cases/"+id, nil, anyApp)
		if status != http.StatusOK {
			t.Fatalf("valid tenant read lost %s to unrelated narrower scopes: status=%d body=%v", id, status, body)
		}
	}
	status, page, _ := p.request("casetenantapp", http.MethodGet,
		"/api/v1/health-cases/?limit=10", nil, anyApp)
	if status != http.StatusOK || len(page["items"].([]any)) != 3 {
		t.Fatalf("valid tenant list missed provider/nil cases: status=%d body=%v", status, page)
	}
	createBody := map[string]any{
		"personId": seed.person.String(), "programId": seed.program.String(),
		"enrollmentId": seed.enrollment.String(), "caseType": "INPATIENT",
		"openedAt": "2026-03-15T12:00:00Z",
	}
	status, created, _ := p.request("casetenantapp", http.MethodPost,
		"/api/v1/health-cases/", createBody, map[string]string{
			"X-Kapsora-App": "", "Idempotency-Key": "case-tenant-nil-" + uuid.NewString(),
		})
	if status != http.StatusCreated || created["providerOrganizationId"] != nil {
		t.Fatalf("valid tenant manage could not create nil-provider case: status=%d body=%v", status, created)
	}
	for _, tc := range []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodGet, "/api/v1/health-cases/" + caseA, nil, http.StatusNotFound},
		{http.MethodPost, "/api/v1/health-cases/", createBody, http.StatusForbidden},
	} {
		status, body, _ := p.request("casetenantapp", tc.method, tc.path, tc.body,
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "case-cross-app-" + uuid.NewString()})
		if status != tc.want {
			t.Fatalf("provider app borrowed backoffice tenant grant: %s %s status=%d body=%v", tc.method, tc.path, status, body)
		}
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, tenantGrant)
	for _, id := range []string{caseA, caseB, nilCase.String()} {
		status, body, _ := p.request("casetenantapp", http.MethodGet,
			"/api/v1/health-cases/"+id, nil, anyApp)
		if status != http.StatusNotFound {
			t.Fatalf("PERSON/zero-org scope read %s: status=%d body=%v", id, status, body)
		}
	}
	status, body, _ := p.request("casetenantapp", http.MethodPost,
		"/api/v1/health-cases/", createBody, map[string]string{
			"X-Kapsora-App": "", "Idempotency-Key": "case-person-only-" + uuid.NewString(),
		})
	if status != http.StatusForbidden {
		t.Fatalf("PERSON/zero-org scope created nil-provider case: status=%d body=%v", status, body)
	}
	p.h.AdminExec(`UPDATE iam.access_grant
		SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, zeroGrant)
	status, body, _ = p.request("casetenantapp", http.MethodGet,
		"/api/v1/health-cases/"+caseA, nil, map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusForbidden {
		t.Fatalf("provider app borrowed tenant/PERSON case permission after zero-grant removal: status=%d body=%v", status, body)
	}
}

func TestHealthCaseAuthorityReceiptRejectsMismatchedStoredResource(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a, b := seed.provider, p.h.CreateTenantOrganization(p.tenant, "Receipt tamper B", "PROVIDER")
	p.scopedConsumerActor("casetamper", a, b, "health.case.manage")
	caseB := seed.newCaseFor(b)
	body := map[string]any{
		"personId": seed.person.String(), "programId": seed.program.String(),
		"enrollmentId": seed.enrollment.String(), "providerOrganizationId": a.String(),
		"caseType": "INPATIENT", "openedAt": "2026-03-15T12:00:00Z",
	}
	key := "case-tamper-" + uuid.NewString()
	replay := func() *httptest.ResponseRecorder {
		return clinicalReviewRaw(t, p, "casetamper", http.MethodPost,
			"/api/v1/health-cases/", body, map[string]string{"Idempotency-Key": key})
	}
	first := replay()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial receipt status=%d body=%s", first.Code, first.Body.String())
	}
	var original []byte
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='health_case.create' AND idempotency_key=$3`,
		p.tenant, p.actors["casetamper"].id, key).Scan(&original); err != nil {
		t.Fatal(err)
	}
	baseline := healthCaseReviewEffects(t, p)
	tamper := func(change func(map[string]any)) {
		t.Helper()
		var envelope map[string]any
		if err := json.Unmarshal(original, &envelope); err != nil {
			t.Fatal(err)
		}
		change(envelope)
		encoded, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
			WHERE tenant_id=$2 AND actor_id=$3 AND command_code='health_case.create' AND idempotency_key=$4`,
			string(encoded), p.tenant, p.actors["casetamper"].id, key)
		denied := replay()
		if denied.Code != http.StatusForbidden || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
			t.Fatalf("mismatched stored receipt returned protected bytes: status=%d body=%s", denied.Code, denied.Body.String())
		}
		if got := healthCaseReviewEffects(t, p); got != baseline {
			t.Fatalf("mismatched receipt changed business effects %v -> %v", baseline, got)
		}
	}
	tamper(func(envelope map[string]any) {
		envelope["clinical"].(map[string]any)["providerOrganizationId"] = b.String()
	})
	tamper(func(envelope map[string]any) {
		envelope["clinical"].(map[string]any)["personId"] = uuid.NewString()
	})
	tamper(func(envelope map[string]any) {
		encoded := envelope["body"].(string)
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		var response map[string]any
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatal(err)
		}
		response["providerOrganizationId"] = b.String()
		rewritten, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		envelope["body"] = base64.StdEncoding.EncodeToString(rewritten)
	})
	tamper(func(envelope map[string]any) {
		encoded := envelope["body"].(string)
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		var response map[string]any
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatal(err)
		}
		response["id"] = caseB
		rewritten, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		envelope["body"] = base64.StdEncoding.EncodeToString(rewritten)
	})
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code='health_case.create' AND idempotency_key=$4`,
		string(original), p.tenant, p.actors["casetamper"].id, key)
	restored := replay()
	if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) ||
		restored.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored untampered receipt changed: status=%d body=%s", restored.Code, restored.Body.String())
	}
}

// The case boundary must be applied before paging and before child lookup. A clinical
// grant for B must not disclose even the existence of B's encounter or diagnoses.
func TestHealthCaseAuthorityReadFamilyAndPaging(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a, b := seed.provider, p.h.CreateTenantOrganization(p.tenant, "Case read B", "PROVIDER")
	p.scopedConsumerActor("casereadfamily", a, b, "health.case.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND scope_type='ORGANIZATION' AND scope_id=$3`, p.tenant, p.actors["casereadfamily"].member, b)
	clinicalReviewGrant(p, "casereadfamily", "CASE_READ_CLINICAL_B", "health.clinical.read", b)
	clinicalReviewGrant(p, "casereadfamily", "CASE_READ_CLINICAL_A", "health.clinical.read", a)
	caseA1 := seed.newCaseFor(a)
	caseB := seed.newCaseFor(b)
	caseA2 := seed.newCaseFor(a)
	var nilCase, encounterA, encounterB uuid.UUID
	seed.scan(&nilCase, `INSERT INTO health.health_case
		(tenant_id,person_id,program_id,enrollment_id,case_type,opened_at)
		VALUES($1,$2,$3,$4,'INPATIENT',$5) RETURNING id`,
		p.tenant, seed.person, seed.program, seed.enrollment, seed.clock())
	for _, tc := range []struct {
		dst    *uuid.UUID
		caseID string
		note   string
	}{
		{&encounterA, caseA1, "CASE_A_NOTE"}, {&encounterB, caseB, "CASE_B_NOTE"},
	} {
		seed.scan(tc.dst, `INSERT INTO health.encounter
			(tenant_id,case_id,encounter_type,started_at,notes_clinical)
			VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z',$3) RETURNING id`,
			p.tenant, uuid.MustParse(tc.caseID), tc.note)
	}
	var codeSystem, code uuid.UUID
	seed.scan(&codeSystem, `INSERT INTO catalog.code_system
		(tenant_id,code,name,version,authority,valid_from)
		VALUES($1,'ICD10','ICD-10','2026','WHO','2026-01-01') RETURNING id`, p.tenant)
	seed.scan(&code, `INSERT INTO catalog.code_value
		(tenant_id,code_system_id,code,display,valid_from,attributes)
		VALUES($1,$2,'Z00.0','B diagnosis hidden','2026-01-01','{}'::jsonb) RETURNING id`,
		p.tenant, codeSystem)
	p.h.AdminExec(`INSERT INTO health.diagnosis
		(tenant_id,encounter_id,code_system_id,code_value_id,diagnosis_type,recorded_at)
		VALUES($1,$2,$3,$4,'PRIMARY',clock_timestamp())`, p.tenant, encounterB, codeSystem, code)
	headers := map[string]string{"X-Kapsora-App": "provider"}
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v1/health-cases/" + caseA1, http.StatusOK},
		{"/api/v1/health-cases/" + caseB, http.StatusNotFound},
		{"/api/v1/health-cases/" + nilCase.String(), http.StatusNotFound},
		{"/api/v1/encounters/" + encounterA.String(), http.StatusOK},
		{"/api/v1/encounters/" + encounterB.String(), http.StatusNotFound},
		{"/api/v1/encounters/" + encounterA.String() + "/diagnoses", http.StatusOK},
		{"/api/v1/encounters/" + encounterB.String() + "/diagnoses", http.StatusNotFound},
	} {
		status, body, _ := p.request("casereadfamily", http.MethodGet, tc.path, nil, headers)
		if status != tc.want {
			t.Fatalf("GET %s status=%d want=%d body=%v", tc.path, status, tc.want, body)
		}
	}
	seen := map[string]bool{}
	path := "/api/v1/health-cases/?limit=1"
	for page := 0; page < 4 && path != ""; page++ {
		status, body, _ := p.request("casereadfamily", http.MethodGet, path, nil, headers)
		if status != http.StatusOK {
			t.Fatalf("list page %d status=%d body=%v", page, status, body)
		}
		items, ok := body["items"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("list page %d items=%v", page, body["items"])
		}
		id := items[0].(map[string]any)["id"].(string)
		if id == caseB || id == nilCase.String() || seen[id] {
			t.Fatalf("unauthorized or repeated list row %s", id)
		}
		seen[id] = true
		path = ""
		if cursor, _ := body["nextCursor"].(string); cursor != "" {
			path = "/api/v1/health-cases/?limit=1&cursor=" + cursor
		}
	}
	if !seen[caseA1] || !seen[caseA2] || len(seen) != 2 {
		t.Fatalf("authorized pages=%v want both A cases", seen)
	}
	for _, filter := range []string{
		"providerOrganizationId=" + b.String(), "personId=" + seed.person.String() + "&providerOrganizationId=" + b.String(),
	} {
		status, body, _ := p.request("casereadfamily", http.MethodGet,
			"/api/v1/health-cases/?limit=10&"+filter, nil, headers)
		if status != http.StatusOK || len(body["items"].([]any)) != 0 {
			t.Fatalf("foreign list filter %s widened scope: status=%d body=%v", filter, status, body)
		}
	}
}

// Read(B) and clinical(B) do not extend manage(A) to B. Each denied command
// leaves business rows, versions, audit and outbox unchanged.
func TestHealthCaseAuthorityFreshManageFamily(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a, b := seed.provider, p.h.CreateTenantOrganization(p.tenant, "Case manage B", "PROVIDER")
	_, role := p.scopedConsumerActor("casemanagefamily", a, b, "health.case.manage")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_type='ORGANIZATION' AND scope_id=$4`,
		p.tenant, p.actors["casemanagefamily"].member, role, b)
	clinicalReviewGrant(p, "casemanagefamily", "CASE_MANAGE_CLINICAL_A", "health.clinical.read", a)
	clinicalReviewGrant(p, "casemanagefamily", "CASE_MANAGE_CLINICAL_B", "health.clinical.read", b)
	clinicalReviewGrant(p, "casemanagefamily", "CASE_MANAGE_READ_B", "health.case.read", b)
	caseB := seed.newCaseFor(b)
	var encounterB uuid.UUID
	seed.scan(&encounterB, `INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at)
		VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z') RETURNING id`,
		p.tenant, uuid.MustParse(caseB))
	var codeSystem, code uuid.UUID
	seed.scan(&codeSystem, `INSERT INTO catalog.code_system
		(tenant_id,code,name,version,authority,valid_from)
		VALUES($1,'ICD10','ICD-10','2026','WHO','2026-01-01') RETURNING id`, p.tenant)
	seed.scan(&code, `INSERT INTO catalog.code_value
		(tenant_id,code_system_id,code,display,valid_from,attributes)
		VALUES($1,$2,'Z00.0','Case diagnosis','2026-01-01','{}'::jsonb) RETURNING id`,
		p.tenant, codeSystem)
	caseBody := func(provider *uuid.UUID) map[string]any {
		t.Helper()
		body := map[string]any{
			"personId": seed.person.String(), "programId": seed.program.String(),
			"enrollmentId": seed.enrollment.String(), "caseType": "INPATIENT",
			"openedAt": "2026-03-15T12:00:00Z",
		}
		if provider != nil {
			body["providerOrganizationId"] = provider.String()
		}
		return body
	}
	state := func() [6]int64 {
		t.Helper()
		var out [6]int64
		queries := []string{
			`SELECT count(*) FROM health.health_case WHERE tenant_id=$1`,
			`SELECT count(*) FROM health.encounter WHERE tenant_id=$1`,
			`SELECT count(*) FROM health.diagnosis WHERE tenant_id=$1`,
			`SELECT row_version FROM health.health_case WHERE tenant_id=$1 AND id=$2`,
			`SELECT count(*) FROM audit.event WHERE tenant_id=$1`,
			`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`,
		}
		for i, q := range queries {
			args := []any{p.tenant}
			if i == 3 {
				args = append(args, uuid.MustParse(caseB))
			}
			if err := p.h.Admin.QueryRow(context.Background(), q, args...).Scan(&out[i]); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	headers := map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`}
	before := state()
	for i, tc := range []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodPost, "/api/v1/health-cases/", caseBody(&b), http.StatusForbidden},
		{http.MethodPost, "/api/v1/health-cases/", caseBody(nil), http.StatusForbidden},
		{http.MethodPost, "/api/v1/health-cases/" + caseB + "/close", nil, http.StatusNotFound},
		{http.MethodPost, "/api/v1/health-cases/" + caseB + "/encounters", map[string]any{
			"encounterType": "OUTPATIENT", "startedAt": "2026-03-15T12:00:00Z",
		}, http.StatusNotFound},
		{http.MethodPost, "/api/v1/encounters/" + encounterB.String() + "/end", map[string]any{
			"endedAt": "2026-03-15T13:00:00Z",
		}, http.StatusNotFound},
		{http.MethodPut, "/api/v1/encounters/" + encounterB.String() + "/diagnoses", map[string]any{
			"items": []any{map[string]any{"codeValueId": code.String(), "diagnosisType": "PRIMARY"}},
		}, http.StatusNotFound},
	} {
		headers["Idempotency-Key"] = fmt.Sprintf("case-manage-denied-%d-%s", i, uuid.NewString())
		status, body, _ := p.request("casemanagefamily", tc.method, tc.path, tc.body, headers)
		if status != tc.want {
			t.Fatalf("%s %s status=%d want=%d body=%v", tc.method, tc.path, status, tc.want, body)
		}
		if after := state(); after != before {
			t.Fatalf("denied %s %s changed state %v -> %v", tc.method, tc.path, before, after)
		}
	}
	status, body, _ := p.request("casemanagefamily", http.MethodPost,
		"/api/v1/health-cases/", caseBody(&a), map[string]string{
			"X-Kapsora-App": "provider", "Idempotency-Key": "case-manage-own-" + uuid.NewString(),
		})
	if status != http.StatusCreated || body["projection"] != "CLINICAL" {
		t.Fatalf("own-provider manage create status=%d body=%v", status, body)
	}
}

// A and B have different persons and enrollments. A second tenant has its own
// full case ancestry, so these requests exercise real authenticated tenant
// isolation rather than a fabricated orphan ID.
func TestHealthCaseAuthorityAuthenticatedTenantAndPersonBoundary(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	a, b := seed.provider, p.h.CreateTenantOrganization(p.tenant, "Distinct-person B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "CASE_TENANT_ISOLATION_A",
		[]string{"health.case.read", "health.case.manage", "health.clinical.read"})
	p.grant(p.other, p.actors["otherReader"].member, "CASE_TENANT_ISOLATION_OTHER",
		[]string{"health.case.read", "health.case.manage", "health.clinical.read"})
	var sponsorA, planA uuid.UUID
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT sponsor_tenant_organization_id
		FROM benefit.program WHERE tenant_id=$1 AND id=$2`, p.tenant, seed.program).Scan(&sponsorA); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT id FROM benefit.plan
		WHERE tenant_id=$1 AND program_id=$2`, p.tenant, seed.program).Scan(&planA); err != nil {
		t.Fatal(err)
	}
	var personB, membershipB, enrollmentB uuid.UUID
	seed.scan(&personB, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Second','Member','second member') RETURNING id`, p.tenant)
	seed.scan(&membershipB, `INSERT INTO party.sponsor_membership
		(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,status,valid_period)
		VALUES($1,$2,$3,'MEMBER','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`,
		p.tenant, personB, sponsorA)
	seed.scan(&enrollmentB, `INSERT INTO benefit.enrollment
		(tenant_id,sponsor_membership_id,plan_id,status,valid_period)
		VALUES($1,$2,$3,'ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`,
		p.tenant, membershipB, planA)
	caseA := seed.newCaseFor(a)
	var caseB uuid.UUID
	seed.scan(&caseB, `INSERT INTO health.health_case
		(tenant_id,person_id,program_id,enrollment_id,case_type,provider_organization_id,opened_at)
		VALUES($1,$2,$3,$4,'INPATIENT',$5,$6) RETURNING id`,
		p.tenant, personB, seed.program, enrollmentB, b, seed.clock())
	if personB == seed.person || enrollmentB == seed.enrollment {
		t.Fatal("provider B did not receive distinct person and enrollment")
	}
	otherSponsor := p.h.CreateTenantOrganization(p.other, "Other case sponsor", "SPONSOR")
	otherPayer := p.h.CreateTenantOrganization(p.other, "Other case payer", "PAYER")
	otherProvider := p.h.CreateTenantOrganization(p.other, "Other case provider", "PROVIDER")
	p.h.AdminExec(`INSERT INTO party.membership_type(tenant_id,code,display_name)
		VALUES($1,'MEMBER','Member') ON CONFLICT DO NOTHING`, p.other)
	p.h.AdminExec(`INSERT INTO benefit.program_type(tenant_id,code,display_name)
		VALUES($1,'BENEFIT','Benefit') ON CONFLICT DO NOTHING`, p.other)
	var otherPerson, otherMembership, otherProgram, otherPlan, otherEnrollment uuid.UUID
	seed.scan(&otherPerson, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Other','Tenant','other tenant') RETURNING id`, p.other)
	seed.scan(&otherMembership, `INSERT INTO party.sponsor_membership
		(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,status,valid_period)
		VALUES($1,$2,$3,'MEMBER','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`,
		p.other, otherPerson, otherSponsor)
	seed.scan(&otherProgram, `INSERT INTO benefit.program
		(tenant_id,sponsor_tenant_organization_id,payer_tenant_organization_id,
		 code,name,program_type,status,valid_period)
		VALUES($1,$2,$3,'FOREIGN','Foreign','BENEFIT','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`,
		p.other, otherSponsor, otherPayer)
	seed.scan(&otherPlan, `INSERT INTO benefit.plan(tenant_id,program_id,code,name,status)
		VALUES($1,$2,'FOREIGN','Foreign','ACTIVE') RETURNING id`, p.other, otherProgram)
	seed.scan(&otherEnrollment, `INSERT INTO benefit.enrollment
		(tenant_id,sponsor_membership_id,plan_id,status,valid_period)
		VALUES($1,$2,$3,'ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`,
		p.other, otherMembership, otherPlan)
	var foreignCase, foreignEncounter uuid.UUID
	seed.scan(&foreignCase, `INSERT INTO health.health_case
		(tenant_id,person_id,program_id,enrollment_id,case_type,provider_organization_id,opened_at)
		VALUES($1,$2,$3,$4,'INPATIENT',$5,'2026-03-15T12:00:00Z') RETURNING id`,
		p.other, otherPerson, otherProgram, otherEnrollment, otherProvider)
	seed.scan(&foreignEncounter, `INSERT INTO health.encounter
		(tenant_id,case_id,encounter_type,started_at,notes_clinical)
		VALUES($1,$2,'OUTPATIENT','2026-03-15T12:00:00Z','FOREIGN_CASE_NOTE') RETURNING id`,
		p.other, foreignCase)
	var foreignCodeSystem, foreignCode uuid.UUID
	seed.scan(&foreignCodeSystem, `INSERT INTO catalog.code_system
		(tenant_id,code,name,version,authority,valid_from)
		VALUES($1,'ICD10','ICD-10','2026','WHO','2026-01-01') RETURNING id`, p.other)
	seed.scan(&foreignCode, `INSERT INTO catalog.code_value
		(tenant_id,code_system_id,code,display,valid_from,attributes)
		VALUES($1,$2,'Z99.9','FOREIGN_CASE_DIAGNOSIS','2026-01-01','{}'::jsonb) RETURNING id`,
		p.other, foreignCodeSystem)
	p.h.AdminExec(`INSERT INTO health.diagnosis
		(tenant_id,encounter_id,code_system_id,code_value_id,diagnosis_type)
		VALUES($1,$2,$3,$4,'PRIMARY')`, p.other, foreignEncounter, foreignCodeSystem, foreignCode)
	localHeaders := map[string]string{"X-Kapsora-App": "backoffice"}
	otherHeaders := map[string]string{"X-Kapsora-App": "backoffice", "X-Tenant-ID": p.other.String()}
	for _, id := range []string{caseA, caseB.String()} {
		status, body, _ := p.request("maker", http.MethodGet, "/api/v1/health-cases/"+id, nil, localHeaders)
		if status != http.StatusOK {
			t.Fatalf("own tenant lost case %s: status=%d body=%v", id, status, body)
		}
	}
	if status, body, _ := p.request("otherReader", http.MethodGet,
		"/api/v1/health-cases/"+foreignCase.String(), nil, otherHeaders); status != http.StatusOK {
		t.Fatalf("other tenant case fixture inaccessible: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("otherReader", http.MethodGet,
		"/api/v1/health-cases/"+caseA, nil, otherHeaders); status != http.StatusNotFound {
		t.Fatalf("other tenant read own-tenant case: status=%d body=%v", status, body)
	}
	for _, path := range []string{
		"/api/v1/health-cases/" + foreignCase.String(),
		"/api/v1/encounters/" + foreignEncounter.String(),
		"/api/v1/encounters/" + foreignEncounter.String() + "/diagnoses",
	} {
		status, body, _ := p.request("maker", http.MethodGet, path, nil, localHeaders)
		if status != http.StatusNotFound || bytes.Contains([]byte(fmt.Sprint(body)), []byte("FOREIGN_CASE_NOTE")) ||
			bytes.Contains([]byte(fmt.Sprint(body)), []byte("FOREIGN_CASE_DIAGNOSIS")) {
			t.Fatalf("cross-tenant GET %s status=%d body=%v", path, status, body)
		}
	}
	status, page, _ := p.request("maker", http.MethodGet,
		"/api/v1/health-cases/?limit=10", nil, localHeaders)
	if status != http.StatusOK || len(page["items"].([]any)) != 2 {
		t.Fatalf("own-tenant list contained foreign case or missed own cases: status=%d body=%v", status, page)
	}
	status, page, _ = p.request("maker", http.MethodGet,
		"/api/v1/health-cases/?providerOrganizationId="+otherProvider.String(), nil, localHeaders)
	if status != http.StatusOK || len(page["items"].([]any)) != 0 {
		t.Fatalf("foreign provider filter widened own list: status=%d body=%v", status, page)
	}
	baseline := healthCaseReviewEffects(t, p)
	readForeign := func() [5]int64 {
		t.Helper()
		var out [5]int64
		for i, q := range []string{
			`SELECT row_version FROM health.health_case WHERE tenant_id=$1 AND id=$2`,
			`SELECT row_version FROM health.encounter WHERE tenant_id=$1 AND id=$2`,
			`SELECT count(*) FROM health.health_case WHERE tenant_id=$1`,
			`SELECT count(*) FROM health.encounter WHERE tenant_id=$1`,
			`SELECT count(*) FROM health.diagnosis WHERE tenant_id=$1`,
		} {
			args := []any{p.other}
			switch i {
			case 0:
				args = append(args, foreignCase)
			case 1:
				args = append(args, foreignEncounter)
			}
			if err := p.h.Admin.QueryRow(t.Context(), q, args...).Scan(&out[i]); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	foreignBefore := readForeign()
	unchanged := func() bool {
		current := healthCaseReviewEffects(t, p)
		// Fresh rejected commands may retain their unsuccessful idempotency
		// response. Business rows, business audit, clinical access and outbox
		// must stay unchanged in both tenants.
		current[6] = baseline[6]
		return current == baseline && readForeign() == foreignBefore
	}
	for i, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/v1/health-cases/" + foreignCase.String() + "/close", nil},
		{http.MethodPost, "/api/v1/health-cases/" + foreignCase.String() + "/encounters",
			map[string]any{"encounterType": "OUTPATIENT", "startedAt": "2026-03-15T12:00:00Z"}},
		{http.MethodPost, "/api/v1/encounters/" + foreignEncounter.String() + "/end",
			map[string]any{"endedAt": "2026-03-15T13:00:00Z"}},
		{http.MethodPut, "/api/v1/encounters/" + foreignEncounter.String() + "/diagnoses",
			map[string]any{"items": []any{}}},
	} {
		status, body, _ := p.request("maker", tc.method, tc.path, tc.body,
			map[string]string{"X-Kapsora-App": "backoffice", "If-Match": `"1"`,
				"Idempotency-Key": fmt.Sprintf("case-foreign-denied-%d-%s", i, uuid.NewString())})
		if status != http.StatusNotFound {
			t.Fatalf("cross-tenant %s %s status=%d body=%v", tc.method, tc.path, status, body)
		}
		if !unchanged() {
			t.Fatalf("cross-tenant %s %s changed own or foreign effects", tc.method, tc.path)
		}
	}
	status, body, _ := p.request("maker", http.MethodPost, "/api/v1/health-cases/",
		map[string]any{
			"personId": seed.person.String(), "programId": seed.program.String(),
			"enrollmentId": otherEnrollment.String(), "providerOrganizationId": a.String(),
			"caseType": "INPATIENT", "openedAt": "2026-03-15T12:00:00Z",
		}, map[string]string{"X-Kapsora-App": "backoffice",
			"Idempotency-Key": "case-foreign-enrollment-" + uuid.NewString()})
	if status != http.StatusUnprocessableEntity || body["code"] != "HEALTH_CASE_ENROLLMENT_MISMATCH" {
		t.Fatalf("foreign enrollment create status=%d body=%v", status, body)
	}
	if !unchanged() {
		t.Fatal("foreign enrollment create changed own or foreign effects")
	}
}
