package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestClaimAuthorityTenantBoundaryHidesForeignClaimsAndSources(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	tenant := p.tenant
	p.grant(tenant, p.actors["reader"].member, "CLAIM_TENANT_AUTHORITY", []string{
		"claim.read", "claim.create", "claim.submit", "claim.cancel", "claim.medical.review", "claim.financial.review",
	})
	p.scopedConsumerActor("claimtenantseed", f.a, f.b, "claim.create")
	local := f.create("claimtenantseed", f.a, "LOCAL_TENANT_CLAIM")
	p.tenant = p.other
	claimRouter := p.router
	foreignSeed := hf013nSeedAdmission(t, p, func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) })
	p.router = claimRouter
	foreign := &claimAuthorityFixture{t: t, p: p, seed: foreignSeed, a: foreignSeed.provider, b: p.h.CreateTenantOrganization(p.tenant, "Foreign claim B", "PROVIDER")}
	foreignSeed.scan(&foreign.serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	p.scopedConsumerActor("claimforeignseed", foreign.a, foreign.b, "claim.create")
	foreignID := foreign.create("claimforeignseed", foreign.a, "FOREIGN_TENANT_CLAIM")
	foreignCase := foreignSeed.newCase()
	foreignBefore := foreign.effects()
	p.tenant = tenant
	if foreignSeed.person == f.seed.person || foreignSeed.enrollment == f.seed.enrollment || foreign.a == f.a {
		t.Fatal("foreign tenant fixture reused owned identity")
	}
	status, body, _ := p.request("reader", http.MethodGet, "/api/v1/claims/"+local, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("own tenant control: %d %v", status, body)
	}
	for _, path := range []string{
		"/api/v1/claims/" + foreignID,
		"/api/v1/claims/" + foreignID + "/versions",
		"/api/v1/claims/" + foreignID + "/versions/1",
		"/api/v1/claims/" + foreignID + "/invoice-readiness",
		"/api/v1/claims/" + foreignID + "/adjustments",
		"/api/v1/claims/case-sources/" + foreignCase,
	} {
		status, body, _ := p.request("reader", http.MethodGet, path, nil, nil)
		if status != http.StatusNotFound {
			t.Fatalf("foreign read %s: %d %v", path, status, body)
		}
	}
	for _, query := range []string{"personId=" + foreignSeed.person.String(), "providerOrganizationId=" + foreign.a.String(), "caseId=" + foreignCase} {
		status, body, _ := p.request("reader", http.MethodGet, "/api/v1/claims/?"+query, nil, nil)
		if status != http.StatusOK || len(body["items"].([]any)) != 0 {
			t.Fatalf("foreign list %s: %d %v", query, status, body)
		}
	}
	before := f.effects()
	for _, op := range []string{"submit", "cancel", "approve", "reject", "return"} {
		status, body, _ := p.request("reader", http.MethodPost, "/api/v1/claims/"+foreignID+"/"+op,
			map[string]any{"reasonCode": "DOCUMENT_MISSING"}, map[string]string{"If-Match": `"1"`, "Idempotency-Key": "tenant-claim-" + uuid.NewString()})
		if status != http.StatusNotFound {
			t.Fatalf("foreign command %s: %d %v", op, status, body)
		}
	}
	after := f.effects()
	// Rejected command receipts may be retained; no business effects may change.
	after.receipts = before.receipts
	if after != before {
		t.Fatalf("foreign command changed local effects: before=%+v after=%+v", before, after)
	}
	p.tenant = p.other
	foreignAfter := foreign.effects()
	p.tenant = tenant
	if foreignAfter != foreignBefore {
		t.Fatalf("foreign tenant changed: before=%+v after=%+v", foreignBefore, foreignAfter)
	}
}
