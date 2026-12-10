package api

import (
	"bytes"
	"context"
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

func TestProvisionSignatureOmittedTimeUsesServerClockAndReplaysOriginal(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return time.Now().UTC() })
	cursors, err := httpx.NewCursorCodec([]byte("provision-signature-clock-cursor-key"))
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
	p.scopedConsumerActor("signatureclockactor", seed.provider, seed.provider, "service_request.read", "document.read")
	clinicalReviewGrant(p, "signatureclockactor", "SIG_CLOCK_GEN", "provision.generate", seed.provider)
	clinicalReviewGrant(p, "signatureclockactor", "SIG_CLOCK_SIGN", "provision.sign", seed.provider)
	clinicalReviewGrant(p, "signatureclockactor", "SIG_CLOCK_CLIN", "health.clinical.read", seed.provider)
	var requestID, authID uuid.UUID
	seed.scan(&requestID, `INSERT INTO service.service_request(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,provider_tenant_organization_id,service_date,channel,status,submitted_at)
	 VALUES($1,'PROVISION-CLOCK','PREAUTHORIZATION',$2,$3,$4,$5,'2026-11-11','PROVIDER_PORTAL','APPROVED',now()) RETURNING id`, p.tenant, seed.person, seed.program, seed.enrollment, seed.provider)
	seed.scan(&authID, `INSERT INTO service.authorization(tenant_id,request_id,authorization_reference,valid_to,idempotency_key)
	 VALUES($1,$2,'AUTH-CLOCK',now()+interval '30 days','provision-clock') RETURNING id`, p.tenant, requestID)
	path := "/api/v1/authorizations/" + authID.String() + "/provisions"
	generated := documentAuthorityReviewRaw(p, "signatureclockactor", http.MethodPost, path, nil,
		map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": `"1"`})
	if generated.Code != http.StatusCreated {
		t.Fatalf("generate: %d %s", generated.Code, generated.Body.String())
	}
	artifact := documentAuthorityReviewJSON(t, generated)
	generatedAt, err := time.Parse(time.RFC3339Nano, artifact["generatedAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	signPath := path + "/1/signatures"
	for _, tc := range []struct {
		name string
		body map[string]any
		code int
	}{
		{"explicit null", map[string]any{"recipientName": "Synthetic", "collectedAt": nil}, http.StatusBadRequest},
		{"future", map[string]any{"recipientName": "Synthetic", "collectedAt": time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)}, http.StatusUnprocessableEntity},
		{"pre-generation", map[string]any{"recipientName": "Synthetic", "collectedAt": generatedAt.Add(-time.Second).Format(time.RFC3339Nano)}, http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := documentAuthorityReviewRaw(p, "signatureclockactor", http.MethodPost, signPath, tc.body,
				map[string]string{"Idempotency-Key": uuid.NewString()})
			if response.Code != tc.code {
				t.Fatalf("unexpected status: %d %s", response.Code, response.Body.String())
			}
		})
	}
	key := uuid.NewString()
	body := map[string]any{"recipientName": "Synthetic Test Recipient"}
	start := time.Now().UTC()
	first := documentAuthorityReviewRaw(p, "signatureclockactor", http.MethodPost, signPath, body,
		map[string]string{"Idempotency-Key": key})
	end := time.Now().UTC()
	if first.Code != http.StatusCreated {
		t.Fatalf("server timestamp: %d %s", first.Code, first.Body.String())
	}
	signature := documentAuthorityReviewJSON(t, first)
	collectedAt, err := time.Parse(time.RFC3339Nano, signature["collectedAt"].(string))
	if err != nil || collectedAt.Before(start) || collectedAt.After(end) {
		t.Fatalf("server stamp outside call: %v %v", collectedAt, err)
	}
	time.Sleep(20 * time.Millisecond)
	replay := documentAuthorityReviewRaw(p, "signatureclockactor", http.MethodPost, signPath, body,
		map[string]string{"Idempotency-Key": key})
	if replay.Code != http.StatusCreated || replay.Header().Get("Idempotent-Replayed") != "true" || !bytes.Equal(first.Body.Bytes(), replay.Body.Bytes()) {
		t.Fatalf("clock changed replay: %d %s", replay.Code, replay.Body.String())
	}
	conflict := documentAuthorityReviewRaw(p, "signatureclockactor", http.MethodPost, signPath,
		map[string]any{"recipientName": "Different"}, map[string]string{"Idempotency-Key": key})
	if conflict.Code != http.StatusConflict {
		t.Fatalf("changed body replay: %d %s", conflict.Code, conflict.Body.String())
	}
	listed := documentAuthorityReviewRaw(p, "signatureclockactor", http.MethodGet, path, nil, nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("list: %d %s", listed.Code, listed.Body.String())
	}
	items := documentAuthorityReviewJSON(t, listed)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["signature"].(map[string]any)["collectedAt"] != signature["collectedAt"] {
		t.Fatalf("stored clock stamp drifted: %s", listed.Body.String())
	}
	var count int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM service.provision_signature WHERE tenant_id=$1`, p.tenant).Scan(&count); err != nil || count != 1 {
		t.Fatalf("signature rows: %d %v", count, err)
	}
}
