package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	authapp "github.com/celikbros/kapsora/internal/authorization/application"
	authpg "github.com/celikbros/kapsora/internal/authorization/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/benefit/ledger"
	docapp "github.com/celikbros/kapsora/internal/document/application"
	docpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// Real sessions, source authorization and document storage exercise the router's
// generation/replay boundary, not only the provision service's fake ports.
func TestProvisionHTTPReceiptRequiresCurrentSourceAndClinicalScope(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return time.Now().UTC() })
	cursors, err := httpx.NewCursorCodec([]byte("provision-http-receipt-cursor-32-key"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ledger.New(ledger.Deps{Pool: p.h.App, Audit: auditpg.New(), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := authapp.New(authapp.Deps{Pool: p.h.App, Repo: authpg.New(), Ledger: entries.Ledger(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	docs, err := docapp.New(docapp.Deps{Pool: p.h.App, Repo: docpg.New(), Store: objectstore.NewMemory(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, authorizations: auth, documents: docs, limiter: ratelimit.NewPostgres(p.h.App)})
	b := p.h.CreateTenantOrganization(p.tenant, "Other provision provider", "PROVIDER")
	p.scopedConsumerActor("provisionactor", seed.provider, b, "service_request.read", "document.read")
	generateGrant := clinicalReviewGrant(p, "provisionactor", "PROVISION_GENERATE_A", "provision.generate", seed.provider)
	clinicalReviewGrant(p, "provisionactor", "PROVISION_GENERATE_B", "provision.generate", b)
	clinicalReviewGrant(p, "provisionactor", "PROVISION_SIGN_A", "provision.sign", seed.provider)
	clinicalGrant := clinicalReviewGrant(p, "provisionactor", "PROVISION_CLINICAL_A", "health.clinical.read", seed.provider)
	clinicalReviewGrant(p, "provisionactor", "PROVISION_CLINICAL_B", "health.clinical.read", b)
	var requestID, authID uuid.UUID
	seed.scan(&requestID, `INSERT INTO service.service_request(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,provider_tenant_organization_id,service_date,channel,status,submitted_at)
	 VALUES($1,'PROVISION-HTTP','PREAUTHORIZATION',$2,$3,$4,$5,'2026-11-11','PROVIDER_PORTAL','APPROVED',now()) RETURNING id`, p.tenant, seed.person, seed.program, seed.enrollment, seed.provider)
	seed.scan(&authID, `INSERT INTO service.authorization(tenant_id,request_id,authorization_reference,valid_to,idempotency_key) VALUES($1,$2,'AUTH-HTTP',now()+interval '30 days','provision-http') RETURNING id`, p.tenant, requestID)
	path := "/api/v1/authorizations/" + authID.String() + "/provisions"
	headers := map[string]string{"Idempotency-Key": "provision-http-" + uuid.NewString(), "If-Match": `"1"`}
	first := documentAuthorityReviewRaw(p, "provisionactor", http.MethodPost, path, nil, headers)
	if first.Code != http.StatusCreated {
		t.Fatalf("generate %d %s", first.Code, first.Body.String())
	}
	body := documentAuthorityReviewJSON(t, first)
	if body["revision"] != float64(1) {
		t.Fatalf("revision: %v", body["revision"])
	}
	download := documentAuthorityReviewRaw(p, "provisionactor", http.MethodGet, path+"/1/download", nil, nil)
	if download.Code != 200 || !bytes.HasPrefix(download.Body.Bytes(), []byte("%PDF")) {
		t.Fatalf("download %d %s", download.Code, download.Body.String())
	}
	digest := sha256.Sum256(download.Body.Bytes())
	if hex.EncodeToString(digest[:]) != body["contentSha256"] {
		t.Fatal("stored PDF differs from artifact hash")
	}
	var classification string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT classification FROM document.object WHERE tenant_id=$1 AND id=$2`, p.tenant, body["documentId"]).Scan(&classification); err != nil {
		t.Fatal(err)
	}
	if classification != "HEALTH" {
		t.Fatalf("classification %s", classification)
	}
	signed := documentAuthorityReviewRaw(p, "provisionactor", http.MethodPost, path+"/1/signatures",
		map[string]any{"recipientName": "Sentetik Teslim Alan", "collectedAt": time.Now().UTC().Format(time.RFC3339Nano)},
		map[string]string{"Idempotency-Key": "provision-sign-" + uuid.NewString()})
	if signed.Code != http.StatusCreated {
		t.Fatalf("record signature: %d %s", signed.Code, signed.Body.String())
	}
	listed := documentAuthorityReviewRaw(p, "provisionactor", http.MethodGet, path, nil, nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("list signed artifact: %d %s", listed.Code, listed.Body.String())
	}
	items := documentAuthorityReviewJSON(t, listed)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["signature"].(map[string]any)["recipientName"] != "Sentetik Teslim Alan" {
		t.Fatalf("list omitted recorded signature: %s", listed.Body.String())
	}
	for _, grant := range []uuid.UUID{generateGrant, clinicalGrant} {
		p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
		denied := documentAuthorityReviewRaw(p, "provisionactor", http.MethodPost, path, nil, headers)
		if denied.Code < 400 || denied.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
			t.Fatalf("revoked receipt disclosed: %d %s", denied.Code, denied.Body.String())
		}
		p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
		restored := documentAuthorityReviewRaw(p, "provisionactor", http.MethodPost, path, nil, headers)
		if restored.Code != first.Code || restored.Header().Get("Idempotent-Replayed") != "true" || !bytes.Equal(first.Body.Bytes(), restored.Body.Bytes()) {
			t.Fatalf("restored receipt changed: %d %s", restored.Code, restored.Body.String())
		}
	}
	var artifacts, documents int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM service.provision_artifact WHERE tenant_id=$1),(SELECT count(*) FROM document.object WHERE tenant_id=$1)`, p.tenant).Scan(&artifacts, &documents); err != nil {
		t.Fatal(err)
	}
	if artifacts != 1 || documents != 1 {
		t.Fatalf("replay duplicated effects: artifacts=%d documents=%d", artifacts, documents)
	}
	stale := documentAuthorityReviewRaw(p, "provisionactor", http.MethodPost, path, nil, map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": `"999"`})
	if stale.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale: %d %s", stale.Code, stale.Body.String())
	}
}
