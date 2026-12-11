package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

func TestElectronicCapabilityHTTPProfileMappingAndCurrentChecker(t *testing.T) {
	p := newHF013nPilot(t)
	svc, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, billing: svc, limiter: ratelimit.NewPostgres(p.h.App)})
	provider := p.h.CreateTenantOrganization(p.tenant, "Synthetic e-invoice provider", "PROVIDER")
	var profile uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO provider.provider_profile(tenant_id,tenant_organization_id,provider_type,status) VALUES($1,$2,'CLINIC','ACTIVE') RETURNING id`, p.tenant, provider).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{"maker", "checker"} {
		p.grant(p.tenant, p.actors[actor].member, "EINVOICE_"+strings.ToUpper(actor), []string{"provider.manage"})
		p.stepUp(actor)
	}
	path := "/api/v1/providers/" + profile.String() + "/einvoice-capabilities"
	headers := map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": uuid.NewString()}
	body := map[string]any{"effectiveFrom": "2026-01-01", "sourceRef": "Synthetic e-invoice contract"}
	missing := documentAuthorityReviewRaw(p, "maker", http.MethodPost, path, body, headers)
	if missing.Code != 422 {
		t.Fatalf("omitted bool: %d %s", missing.Code, missing.Body.String())
	}
	body["copyOnSubmit"] = true
	headers["Idempotency-Key"] = uuid.NewString()
	created := documentAuthorityReviewRaw(p, "maker", http.MethodPost, path, body, headers)
	if created.Code != 201 {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	v := documentAuthorityReviewJSON(t, created)
	if v["providerOrganizationId"] != provider.String() || v["effectiveFrom"] != "2026-01-01" {
		t.Fatalf("profile/date contract: %v", v)
	}
	activation := path + "/" + v["id"].(string) + "/activate"
	headers["If-Match"] = created.Header().Get("ETag")
	headers["Idempotency-Key"] = uuid.NewString()
	self := documentAuthorityReviewRaw(p, "maker", http.MethodPost, activation, nil, headers)
	if self.Code != 409 {
		t.Fatalf("self activation: %d %s", self.Code, self.Body.String())
	}
	headers["Idempotency-Key"] = uuid.NewString()
	active := documentAuthorityReviewRaw(p, "checker", http.MethodPost, activation, nil, headers)
	if active.Code != 200 || documentAuthorityReviewJSON(t, active)["status"] != "ACTIVE" {
		t.Fatalf("activation: %d %s", active.Code, active.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE tenant_id=$1 AND tenant_membership_id=$2`, p.tenant, p.actors["checker"].member)
	replay := documentAuthorityReviewRaw(p, "checker", http.MethodPost, activation, nil, headers)
	if replay.Code != 403 {
		t.Fatalf("revoked replay: %d %s", replay.Code, replay.Body.String())
	}
}
