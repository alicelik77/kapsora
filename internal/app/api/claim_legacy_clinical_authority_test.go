package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestClaimLegacyClinicalReceiptKeepsOriginalSensitivity(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("claimsensitive", f.a, f.b, "claim.create")
	clinicalReviewGrant(p, "claimsensitive", "CLAIM_SENSITIVE_CLINICAL_A", "health.clinical.read", f.a)
	clinicalReviewGrant(p, "claimsensitive", "CLAIM_SENSITIVE_A", "health.sensitive.read", f.a)
	caseID := uuid.MustParse(f.seed.newCaseFor(f.a))
	p.h.AdminExec(`UPDATE health.health_case SET case_type='OUTPATIENT',sensitivity='SENSITIVE'
		WHERE tenant_id=$1 AND id=$2`, p.tenant, caseID)
	body := f.body(f.a, "CLAIM_SENSITIVE_A_PRIVATE")
	body["caseId"] = caseID.String()
	key := "claim-sensitive-receipt-" + uuid.NewString()
	replay := func(purpose string) *httptest.ResponseRecorder {
		headers := map[string]string{"Idempotency-Key": key}
		if purpose != "" {
			headers["X-Access-Purpose"] = purpose
		}
		return f.raw("claimsensitive", http.MethodPost, "/api/v1/claims/", body, headers)
	}
	first := replay("TREATMENT")
	if first.Code != http.StatusCreated || !bytes.Contains(first.Body.Bytes(), []byte(`"projection":"CLINICAL"`)) ||
		!bytes.Contains(first.Body.Bytes(), []byte("CLAIM_SENSITIVE_A_PRIVATE")) {
		t.Fatalf("initial sensitive clinical claim: status=%d body=%s", first.Code, first.Body.String())
	}
	baseline := f.effects()
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body-'claim'
        WHERE tenant_id=$1 AND actor_id=$2 AND command_code='claim.create' AND idempotency_key=$3`,
		p.tenant, p.actors["claimsensitive"].id, key)
	legacy := replay("TREATMENT")
	if legacy.Code != first.Code || !bytes.Equal(legacy.Body.Bytes(), first.Body.Bytes()) ||
		legacy.Header().Get("ETag") != first.Header().Get("ETag") || legacy.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("legacy clinical replay changed: %d %s", legacy.Code, legacy.Body.String())
	}
	if missing := replay(""); missing.Code != http.StatusPreconditionRequired || bytes.Contains(missing.Body.Bytes(), []byte("CLAIM_SENSITIVE_A_PRIVATE")) {
		t.Fatalf("legacy clinical bypassed purpose: %d %s", missing.Code, missing.Body.String())
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body-'clinical'
        WHERE tenant_id=$1 AND actor_id=$2 AND command_code='claim.create' AND idempotency_key=$3`,
		p.tenant, p.actors["claimsensitive"].id, key)
	if missing := replay("TREATMENT"); missing.Code != http.StatusForbidden || bytes.Contains(missing.Body.Bytes(), []byte("CLAIM_SENSITIVE_A_PRIVATE")) {
		t.Fatalf("legacy clinical without original sensitivity replayed: %d %s", missing.Code, missing.Body.String())
	}
	if after := f.effects(); after != baseline {
		t.Fatalf("legacy replay effects: before=%+v after=%+v", baseline, after)
	}
}
