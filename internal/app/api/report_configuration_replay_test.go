package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

func TestReportConfigurationHTTPReplayUsesCurrentAuthority(t *testing.T) {
	for _, kind := range []string{"detail-schema", "requirement", "quantity-profile"} {
		t.Run(kind, func(t *testing.T) {
			p := newHF013nPilot(t)
			var logs bytes.Buffer
			p.logger = slog.New(slog.NewTextHandler(&logs, nil))
			seed := hf013nSeedAdmission(t, p, func() time.Time { return time.Now().UTC() })
			health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(), StayRepo: healthpg.NewStays(), Reports: healthpg.NewReports(), Audit: auditpg.New(), Logger: p.logger,
				AdmissionConfigAuthority: identitypg.NewAdmissionConfigAuthority(p.cfg.Session.IdleTimeout)})
			if err != nil {
				t.Fatal(err)
			}
			p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, health: health, limiter: ratelimit.NewPostgres(p.h.App)})
			for _, actor := range []string{"maker", "checker"} {
				p.grant(p.tenant, p.actors[actor].member, "REPORT_CONFIG_"+strings.ToUpper(actor), []string{"program.manage", "platform.tenant_settings.manage"})
				p.stepUp(actor)
			}
			path := "/api/v1/medical-report-detail-schemas"
			body := map[string]any{"reportType": "TREATMENT", "schemaVersion": "synthetic-v1", "allowedDetailKeys": []string{"attemptCount"}, "allowedServiceDefinitionIds": []string{}, "preparationTypes": []string{"ORIGINAL"}, "sourceRef": "Synthetic configuration evidence", "effectiveFrom": "2026-01-01"}
			if kind == "requirement" || kind == "quantity-profile" {
				var service uuid.UUID
				if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant).Scan(&service); err != nil {
					t.Fatal(err)
				}
				path = "/api/v1/medical-report-requirements"
				body = map[string]any{"programId": seed.program, "serviceDefinitionId": service, "schemaVersion": "synthetic-v1", "required": true, "reportType": "TREATMENT", "sourceRef": "Synthetic configuration evidence", "effectiveFrom": "2026-01-01"}
				if kind == "quantity-profile" {
					path = "/api/v1/stay-quantity-profiles"
					body = map[string]any{"programId": seed.program, "serviceDefinitionId": service, "basis": "INCLUSIVE_CIVIL_DAYS", "tenantZone": "Europe/Istanbul", "sourceReference": "Synthetic quantity policy", "effectiveFrom": "2026-01-01"}
				}
			}
			headers := map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": uuid.NewString()}
			created := documentAuthorityReviewRaw(p, "maker", http.MethodPost, path, body, headers)
			if created.Code != 201 {
				t.Fatalf("create: %d %s logs=%s", created.Code, created.Body.String(), logs.String())
			}
			replay := documentAuthorityReviewRaw(p, "maker", http.MethodPost, path, body, headers)
			if replay.Code != 201 || !bytes.Equal(replay.Body.Bytes(), created.Body.Bytes()) || replay.Header().Get("Idempotent-Replayed") != "true" {
				t.Fatalf("exact replay: %d %s", replay.Code, replay.Body.String())
			}
			id := documentAuthorityReviewJSON(t, created)["id"].(string)
			activation := path + "/" + id + "/activate"
			if kind == "quantity-profile" {
				activation = path + "/" + id + "/publish"
			}
			activationHeaders := map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": uuid.NewString(), "If-Match": created.Header().Get("ETag")}
			active := documentAuthorityReviewRaw(p, "checker", http.MethodPost, activation, nil, activationHeaders)
			if active.Code != 200 {
				t.Fatalf("activate: %d %s logs=%s", active.Code, active.Body.String(), logs.String())
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE tenant_id=$1 AND tenant_membership_id=$2`, p.tenant, p.actors["maker"].member)
			denied := documentAuthorityReviewRaw(p, "maker", http.MethodPost, path, body, headers)
			if denied.Code != 403 || bytes.Contains(denied.Body.Bytes(), []byte(id)) {
				t.Fatalf("revoked replay disclosed saved config: %d %s", denied.Code, denied.Body.String())
			}
		})
	}
}
