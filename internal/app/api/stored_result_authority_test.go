package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	billinghttp "github.com/celikbros/kapsora/internal/billing/transport/http"
	healthhttp "github.com/celikbros/kapsora/internal/health/transport/http"
	"github.com/celikbros/kapsora/internal/identity/domain"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// Each probe uses the real cookie/session, CSRF, active-tenant and grant stores.
// A counted endpoint isolates the generic stored-response branch: its handler
// cannot run again when an authorized caller retrieves the historical receipt.
func TestHF013nConsumerStoredResultsRecheckCurrentGrant(t *testing.T) {
	for _, tc := range []struct {
		name, command, permission string
	}{
		{"stay", "inpatient_stay.create", healthhttp.PermissionCaseManage},
		{"batch", "batch.submit", billinghttp.PermissionBatchSubmit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newHF013nPilot(t)
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			cfg := config.Config{}
			cfg.Session.SigningKey = []byte("hf013n-isolated-cookie-signing-key-32")
			cfg.Session.IdleTimeout = 30 * time.Minute
			cfg.Session.AbsoluteLifetime = 24 * time.Hour
			cfg.Session.StepUpWindow = 10 * time.Minute
			ident, err := newIdentity(cfg, p.h.App, logger)
			if err != nil {
				t.Fatal(err)
			}
			mw := identityhttp.NewMiddleware(ident.service, identityhttp.CookieConfig{}, cfg.Session.SigningKey, logger).WithAuthorizer(ident.authz)
			deps := routerDeps{pool: p.h.App, logger: logger, ident: ident}
			grant := p.grant(p.tenant, p.actors["maker"].member, "HFI_REPLAY_"+strings.ToUpper(tc.name), []string{tc.permission})
			var executions int
			var unrelatedExecutions int
			var afterContext func()
			resourceGate := func(http.ResponseWriter, *http.Request) bool { return false }
			makeRouter := func(gated bool) http.Handler {
				router := chi.NewRouter()
				router.Route("/api/v1", func(api chi.Router) {
					api.Use(mw.LoadSession)
					api.Group(func(tenant chi.Router) {
						tenant.Use(mw.RequireCSRF)
						tenant.Use(mw.RequireTenantContext)
						tenant.Use(func(next http.Handler) http.Handler {
							return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
								if afterContext != nil {
									mutate := afterContext
									afterContext = nil
									mutate()
								}
								next.ServeHTTP(w, r)
							})
						})
						wrap := deps.idempotent(tc.command)
						if gated {
							wrap = deps.idempotentWithCurrentPermission(tc.command, tc.permission, mw, resourceGate)
						}
						tenant.With(wrap).Post("/receipt-probe", func(w http.ResponseWriter, _ *http.Request) {
							executions++
							w.Header().Set("Content-Type", "application/json")
							w.WriteHeader(http.StatusCreated)
							_, _ = io.WriteString(w, `{"id":"unchanged"}`)
						})
						tenant.With(deps.idempotent("unrelated.probe")).Post("/unrelated-probe", func(w http.ResponseWriter, _ *http.Request) {
							unrelatedExecutions++
							w.Header().Set("Content-Type", "application/json")
							_, _ = io.WriteString(w, `{"unrelated":true}`)
						})
					})
				})
				return router
			}
			// Store the receipt with the old generic middleware, then prove the new
			// gate can replay it unchanged without a data migration.
			p.router = makeRouter(false)
			key := "hf013n-receipt-" + uuid.NewString()
			headers := map[string]string{"Idempotency-Key": key}
			request := func(body any) (int, map[string]any, http.Header) {
				return p.request("maker", http.MethodPost, "/api/v1/receipt-probe", body, headers)
			}
			rawRequest := func(body any) *httptest.ResponseRecorder {
				payload, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, "/api/v1/receipt-probe", bytes.NewReader(payload))
				req.AddCookie(p.actors["maker"].cookie)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-CSRF-Token", p.actors["maker"].csrf)
				req.Header.Set("X-Tenant-ID", p.tenant.String())
				req.Header.Set("X-Kapsora-App", "backoffice")
				req.Header.Set("Idempotency-Key", key)
				rec := httptest.NewRecorder()
				p.router.ServeHTTP(rec, req)
				return rec
			}
			initial := rawRequest(map[string]any{"value": 1})
			status := initial.Code
			var body map[string]any
			if err := json.Unmarshal(initial.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if status != http.StatusCreated || body["id"] != "unchanged" || executions != 1 {
				t.Fatalf("initial command: status=%d body=%v executions=%d", status, body, executions)
			}
			p.router = makeRouter(true)
			p.h.AdminExec("UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE tenant_id=$1 AND id=$2", p.tenant, grant)
			for _, payload := range []any{map[string]any{"value": 1}, map[string]any{"value": 2}} {
				status, body, _ = request(payload)
				if status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" || executions != 1 {
					t.Fatalf("revoked grant exposed stored outcome: status=%d body=%v executions=%d", status, body, executions)
				}
			}
			restoredGrant := p.grant(p.tenant, p.actors["maker"].member, "HFI_RESTORED_"+strings.ToUpper(tc.name), []string{tc.permission})
			restored := rawRequest(map[string]any{"value": 1})
			if restored.Code != initial.Code || !bytes.Equal(restored.Body.Bytes(), initial.Body.Bytes()) ||
				restored.Header().Get("Content-Type") != initial.Header().Get("Content-Type") ||
				restored.Header().Get(idempotency.ReplayedHeader) != "true" || executions != 1 {
				t.Fatalf("restored historical receipt changed: status=%d body=%q replay=%q executions=%d", restored.Code, restored.Body.String(), restored.Header().Get(idempotency.ReplayedHeader), executions)
			}
			status, body, _ = request(map[string]any{"value": 2})
			if status != http.StatusConflict || body["code"] != "IDEMPOTENCY_KEY_REUSED" || executions != 1 {
				t.Fatalf("authorized changed-body conflict: status=%d body=%v executions=%d", status, body, executions)
			}
			resourceGate = nil
			p.router = makeRouter(true)
			status, body, _ = request(map[string]any{"value": 1})
			if status != http.StatusInternalServerError || body["code"] != "INTERNAL_ERROR" || executions != 1 {
				t.Fatalf("missing resource gate exposed receipt: %d %v executions=%d", status, body, executions)
			}
			resourceGate = func(http.ResponseWriter, *http.Request) bool { return false }
			// A missing identity dependency or a failed authority store cannot
			// release a historical response from an otherwise valid receipt.
			deps.ident = identityDeps{}
			p.router = makeRouter(true)
			status, body, _ = request(map[string]any{"value": 1})
			if status != http.StatusInternalServerError || body["code"] != "INTERNAL_ERROR" || executions != 1 {
				t.Fatalf("missing identity dependencies exposed receipt: %d %v executions=%d", status, body, executions)
			}
			failedPool, err := pgxpool.NewWithConfig(context.Background(), p.h.App.Config())
			if err != nil {
				t.Fatal(err)
			}
			failedIdentity, err := newIdentity(cfg, failedPool, logger)
			if err != nil {
				t.Fatal(err)
			}
			failedPool.Close()
			deps.ident = failedIdentity
			p.router = makeRouter(true)
			status, body, _ = request(map[string]any{"value": 1})
			if status != http.StatusInternalServerError || body["code"] != "INTERNAL_ERROR" || executions != 1 {
				t.Fatalf("closed identity store exposed receipt: %d %v executions=%d", status, body, executions)
			}
			deps.ident = ident
			p.router = makeRouter(true)
			// Revoke after the outer context resolved but before the stored-result
			// callback. The callback must ignore the now-stale permission map.
			afterContext = func() {
				p.h.AdminExec("UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE tenant_id=$1 AND id=$2", p.tenant, restoredGrant)
			}
			status, body, _ = request(map[string]any{"value": 1})
			if status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" || executions != 1 {
				t.Fatalf("mid-request grant revocation: status=%d body=%v executions=%d", status, body, executions)
			}
			p.grant(p.tenant, p.actors["maker"].member, "HFI_AGAIN_"+strings.ToUpper(tc.name), []string{tc.permission})
			afterContext = func() {
				p.h.AdminExec("UPDATE iam.session SET active_tenant_id=$1 WHERE id_hash=$2", p.other, domain.TokenHash(p.actors["maker"].cookie.Value))
			}
			status, body, _ = request(map[string]any{"value": 1})
			if status != http.StatusForbidden || body["code"] != "TENANT_MISMATCH" || executions != 1 {
				t.Fatalf("mid-request tenant switch: status=%d body=%v executions=%d", status, body, executions)
			}
			p.h.AdminExec("UPDATE iam.session SET active_tenant_id=$1 WHERE id_hash=$2", p.tenant, domain.TokenHash(p.actors["maker"].cookie.Value))
			// An existing receipt in progress retains the old 409 for an authorized
			// caller; the same record is hidden after current permission revocation.
			p.h.AdminExec(`UPDATE system.idempotency_record SET status='IN_PROGRESS',completed_at=NULL,response_status=NULL
				WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`, p.tenant, p.actors["maker"].id, tc.command, key)
			status, body, _ = request(map[string]any{"value": 1})
			if status != http.StatusConflict || body["code"] != "IDEMPOTENCY_IN_PROGRESS" || executions != 1 {
				t.Fatalf("authorized in-progress result: status=%d body=%v executions=%d", status, body, executions)
			}
			p.h.AdminExec("UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE tenant_id=$1 AND tenant_membership_id=$2 AND valid_period @> clock_timestamp()", p.tenant, p.actors["maker"].member)
			status, body, _ = request(map[string]any{"value": 1})
			if status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" || executions != 1 {
				t.Fatalf("unauthorized in-progress result: status=%d body=%v executions=%d", status, body, executions)
			}
			// The unrelated generic route retains its original receipt behavior.
			unrelatedHeaders := map[string]string{"Idempotency-Key": "hf013n-unrelated-" + uuid.NewString()}
			firstStatus, firstBody, _ := p.request("maker", http.MethodPost, "/api/v1/unrelated-probe", nil, unrelatedHeaders)
			secondStatus, secondBody, secondHeaders := p.request("maker", http.MethodPost, "/api/v1/unrelated-probe", nil, unrelatedHeaders)
			if firstStatus != http.StatusOK || secondStatus != firstStatus || firstBody["unrelated"] != true || secondBody["unrelated"] != true ||
				secondHeaders.Get(idempotency.ReplayedHeader) != "true" || unrelatedExecutions != 1 {
				t.Fatalf("unrelated generic receipt changed: %d/%d %v/%v count=%d", firstStatus, secondStatus, firstBody, secondBody, unrelatedExecutions)
			}
			afterContext = func() {
				p.h.AdminExec("UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1", domain.TokenHash(p.actors["maker"].cookie.Value))
			}
			status, body, _ = request(map[string]any{"value": 1})
			if status != http.StatusUnauthorized || body["code"] != "UNAUTHENTICATED" || executions != 1 {
				t.Fatalf("mid-request session revocation: status=%d body=%v executions=%d", status, body, executions)
			}
		})
	}
}
