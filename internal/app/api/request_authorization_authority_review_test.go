package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	authorizationpg "github.com/celikbros/kapsora/internal/authorization/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/benefit/ledger"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
	requestapp "github.com/celikbros/kapsora/internal/servicerequest/application"
	requestpg "github.com/celikbros/kapsora/internal/servicerequest/infrastructure/postgres"
)

// This uses PostgreSQL grants, a real session and the production API router.
// The B request is created by an actor independently entitled to create it.
func TestRequestAuthorizationAuthorityReadDoesNotBorrowCreateScope(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	cursors, err := httpx.NewCursorCodec([]byte("request-authority-review-cursor-32"))
	if err != nil {
		t.Fatal(err)
	}
	requests, err := requestapp.New(requestapp.Deps{Pool: p.h.App, Repo: requestpg.New(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger,
		Now: func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, requests: requests, limiter: ratelimit.NewPostgres(p.h.App)})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Request authority B", "PROVIDER")
	p.scopedConsumerActor("requestauthseed", a, b, "service_request.create")
	_, readRole := p.scopedConsumerActor("requestauthread", a, b, "service_request.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, readRole, b)
	clinicalReviewGrant(p, "requestauthread", "REQUEST_AUTH_CREATE_B", "service_request.create", b)
	var serviceID uuid.UUID
	seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	createBody := map[string]any{
		"requestType": "DIRECT_SERVICE", "personId": seed.person.String(),
		"programId": seed.program.String(), "enrollmentId": seed.enrollment.String(),
		"providerOrganizationId": b.String(), "serviceDate": "2026-03-15", "channel": "BACKOFFICE",
		"items": []any{map[string]any{"serviceDefinitionId": serviceID.String(),
			"requestedQuantity": "1", "unitType": "NIGHT"}},
	}
	created, body, _ := p.request("requestauthseed", http.MethodPost, "/api/v1/service-requests",
		createBody, map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "request-auth-red-" + uuid.NewString()})
	if created != http.StatusCreated {
		t.Fatalf("seed B request: status=%d body=%v", created, body)
	}
	id := hf013nID(t, body, "id")
	var versions, events, receipts int
	countEffects := func() [3]int {
		t.Helper()
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM service.service_request_version WHERE tenant_id=$1 AND service_request_id=$2`, p.tenant, id).Scan(&versions); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM workflow.status_event WHERE tenant_id=$1 AND aggregate_type='SERVICE_REQUEST' AND aggregate_id=$2`, p.tenant, id).Scan(&events); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.idempotency_record WHERE tenant_id=$1 AND command_code='service_request.create'`, p.tenant).Scan(&receipts); err != nil {
			t.Fatal(err)
		}
		return [3]int{versions, events, receipts}
	}
	before := countEffects()
	status, result, _ := p.request("requestauthread", http.MethodGet,
		"/api/v1/service-requests/"+id.String(), nil, map[string]string{"X-Kapsora-App": "provider"})
	after := countEffects()
	if after != before {
		t.Fatalf("request read changed effects: before=%v after=%v", before, after)
	}
	if status != http.StatusNotFound {
		encoded, _ := json.Marshal(result)
		t.Fatalf("read(A) plus unrelated create(B) disclosed B request: status=%d effects=%v body=%s", status, after, strings.ReplaceAll(string(encoded), seed.person.String(), "<person>"))
	}
}

func TestRequestAuthorizationAuthoritySevenRequestReceipts(t *testing.T) {
	for _, tc := range []struct {
		name, code, permission, state, suffix string
		body                                  any
		want                                  int
	}{
		{"create", "service_request.create", "service_request.create", "new", "", nil, http.StatusCreated},
		{"submit", "service_request.submit", "service_request.submit", "draft", "/submit", nil, http.StatusOK},
		{"return", "service_request.return", "service_request.review", "submitted", "/return", map[string]any{"reasonCode": "MISSING_DETAIL", "reasonText": "Receipt review"}, http.StatusOK},
		{"reject", "service_request.reject", "service_request.review", "submitted", "/reject", map[string]any{"reasonCode": "NOT_COVERED"}, http.StatusOK},
		{"approve", "service_request.approve", "service_request.review", "submitted", "/approve", map[string]any{"reasonCode": "COVERED"}, http.StatusOK},
		{"partial", "service_request.partially_approve", "service_request.review", "submitted", "/partially-approve", map[string]any{"reasonCode": "LIMIT", "items": []any{map[string]any{"lineNo": 1, "status": "REJECTED"}}}, http.StatusOK},
		{"cancel", "service_request.cancel", "service_request.cancel", "draft", "/cancel", map[string]any{"reasonCode": "MEMBER_WITHDREW"}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newHF013nPilot(t)
			clock := func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }
			seed := hf013nSeedAdmission(t, p, clock)
			cursors, err := httpx.NewCursorCodec([]byte("request-authority-review-cursor-32"))
			if err != nil {
				t.Fatal(err)
			}
			requests, err := requestapp.New(requestapp.Deps{Pool: p.h.App, Repo: requestpg.New(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
			if err != nil {
				t.Fatal(err)
			}
			p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, requests: requests, limiter: ratelimit.NewPostgres(p.h.App)})
			a := seed.provider
			b := p.h.CreateTenantOrganization(p.tenant, "Receipt unrelated B", "PROVIDER")
			p.scopedConsumerActor("requestreceiptseed", a, b, "service_request.create", "service_request.submit")
			p.scopedConsumerActor("requestreceiptactor", a, b, "service_request.read")
			originalGrant := clinicalReviewGrant(p, "requestreceiptactor", "REQUEST_RECEIPT_"+strings.ToUpper(tc.name), tc.permission, a)
			currentBGrant := clinicalReviewGrant(p, "requestreceiptactor", "REQUEST_RECEIPT_B_"+strings.ToUpper(tc.name), tc.permission, b)
			var serviceID uuid.UUID
			seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
			createBody := map[string]any{"requestType": "DIRECT_SERVICE", "personId": seed.person.String(),
				"programId": seed.program.String(), "enrollmentId": seed.enrollment.String(),
				"providerOrganizationId": a.String(), "serviceDate": "2026-03-15", "channel": "BACKOFFICE",
				"items": []any{map[string]any{"serviceDefinitionId": serviceID.String(), "requestedQuantity": "1", "unitType": "NIGHT"}}}
			var id uuid.UUID
			etag := ""
			if tc.state != "new" {
				status, body, headers := p.request("requestreceiptseed", http.MethodPost, "/api/v1/service-requests", createBody,
					map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "request-receipt-seed-" + uuid.NewString()})
				if status != http.StatusCreated {
					t.Fatalf("seed draft: %d %v", status, body)
				}
				id, etag = hf013nID(t, body, "id"), headers.Get("ETag")
			}
			if tc.state == "submitted" {
				status, body, headers := p.request("requestreceiptseed", http.MethodPost,
					"/api/v1/service-requests/"+id.String()+"/submit", nil,
					map[string]string{"X-Kapsora-App": "provider", "If-Match": etag, "Idempotency-Key": "request-receipt-seed-submit-" + uuid.NewString()})
				if status != http.StatusOK {
					t.Fatalf("seed submitted: %d %v", status, body)
				}
				etag = headers.Get("ETag")
			}
			path := "/api/v1/service-requests"
			body := tc.body
			if tc.state == "new" {
				body = createBody
			} else {
				path += "/" + id.String() + tc.suffix
			}
			key := "request-receipt-" + tc.name + "-" + uuid.NewString()
			headers := map[string]string{"Idempotency-Key": key}
			if etag != "" {
				headers["If-Match"] = etag
			}
			call := func() *httptest.ResponseRecorder {
				return clinicalReviewRaw(t, p, "requestreceiptactor", http.MethodPost, path, body, headers)
			}
			first := call()
			if first.Code != tc.want {
				t.Fatalf("first %s receipt status=%d body=%s", tc.code, first.Code, first.Body.String())
			}
			baseline := requestAuthorizationReviewEffects(t, p)
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, originalGrant)
			denied := call()
			if denied.Code < 400 || denied.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
				t.Fatalf("revoked %s disclosed receipt: status=%d body=%s", tc.code, denied.Code, denied.Body.String())
			}
			if got := requestAuthorizationReviewEffects(t, p); got != baseline {
				t.Fatalf("revoked %s changed effects: %v -> %v", tc.code, baseline, got)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, originalGrant)
			restored := call()
			if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) || restored.Header().Get("ETag") != first.Header().Get("ETag") || restored.Header().Get("Idempotent-Replayed") != "true" {
				t.Fatalf("restored %s altered receipt: status=%d body=%s", tc.code, restored.Code, restored.Body.String())
			}
			if got := requestAuthorizationReviewEffects(t, p); got != baseline {
				t.Fatalf("restored %s changed effects: %v -> %v", tc.code, baseline, got)
			}
			if tc.name == "return" {
				movedStatus, moved, _ := p.request("requestreceiptseed", http.MethodPatch,
					"/api/v1/service-requests/"+id.String(), map[string]any{"providerOrganizationId": b.String()},
					map[string]string{"X-Kapsora-App": "provider", "Content-Type": "application/merge-patch+json", "If-Match": first.Header().Get("ETag")})
				if movedStatus != http.StatusOK || moved["providerOrganizationId"] != b.String() {
					t.Fatalf("returned draft transfer A to B: status=%d body=%v", movedStatus, moved)
				}
				transferEffects := requestAuthorizationReviewEffects(t, p)
				for _, grant := range []uuid.UUID{currentBGrant, originalGrant} {
					p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
					blocked := call()
					if blocked.Code < 400 || blocked.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(blocked.Body.Bytes(), first.Body.Bytes()) {
						t.Fatalf("one-sided A/B transfer disclosed original return receipt: status=%d", blocked.Code)
					}
					if got := requestAuthorizationReviewEffects(t, p); got != transferEffects {
						t.Fatalf("one-sided transfer replay changed effects: %v -> %v", transferEffects, got)
					}
					p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
				}
				both := call()
				if both.Code != first.Code || !bytes.Equal(both.Body.Bytes(), first.Body.Bytes()) ||
					both.Header().Get("ETag") != first.Header().Get("ETag") || both.Header().Get("Idempotent-Replayed") != "true" {
					t.Fatalf("A+B transfer changed original return receipt: status=%d", both.Code)
				}
				if got := requestAuthorizationReviewEffects(t, p); got != transferEffects {
					t.Fatalf("A+B transfer replay changed effects: %v -> %v", transferEffects, got)
				}
			}
			if tc.name == "create" {
				claimLock, err := p.h.Admin.Begin(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = claimLock.Rollback(context.Background()) }()
				if _, err := claimLock.Exec(context.Background(), `DELETE FROM system.idempotency_record
					WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
					p.tenant, p.actors["requestreceiptactor"].id, tc.code, key); err != nil {
					t.Fatal(err)
				}
				blocked := make(chan *httptest.ResponseRecorder, 1)
				go func() { blocked <- call() }()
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
						t.Fatalf("request receipt completed before PostgreSQL lock release: status=%d", early.Code)
					default:
					}
					time.Sleep(20 * time.Millisecond)
				}
				if !waiting {
					t.Fatal("request receipt never reached observable PostgreSQL lock wait")
				}
				p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, originalGrant)
				if err := claimLock.Rollback(context.Background()); err != nil {
					t.Fatal(err)
				}
				select {
				case afterWait := <-blocked:
					if afterWait.Code < 400 || afterWait.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(afterWait.Body.Bytes(), first.Body.Bytes()) {
						t.Fatalf("revoked A escaped request receipt lock wait: status=%d", afterWait.Code)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("request replay did not complete after PostgreSQL lock release")
				}
				if got := requestAuthorizationReviewEffects(t, p); got != baseline {
					t.Fatalf("lock-wait replay changed effects: %v -> %v", baseline, got)
				}
				p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, originalGrant)
				afterRestore := call()
				if afterRestore.Code != first.Code || !bytes.Equal(afterRestore.Body.Bytes(), first.Body.Bytes()) ||
					afterRestore.Header().Get("ETag") != first.Header().Get("ETag") || afterRestore.Header().Get("Idempotent-Replayed") != "true" {
					t.Fatalf("restored request lock-wait receipt changed: status=%d", afterRestore.Code)
				}
				if got := requestAuthorizationReviewEffects(t, p); got != baseline {
					t.Fatalf("restored lock-wait replay changed effects: %v -> %v", baseline, got)
				}
				var originalEnvelope string
				if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body::text
					FROM system.idempotency_record WHERE tenant_id=$1 AND actor_id=$2
					AND command_code=$3 AND idempotency_key=$4`, p.tenant,
					p.actors["requestreceiptactor"].id, tc.code, key).Scan(&originalEnvelope); err != nil {
					t.Fatal(err)
				}
				for _, mutation := range []struct{ field, value string }{
					{"version", `99`}, {"kind", `"FULFILMENT"`},
					{"resourceId", `"` + uuid.NewString() + `"`},
					{"sourceRequestId", `"` + uuid.NewString() + `"`},
					{"personId", `"` + uuid.NewString() + `"`},
					{"providerKnown", `false`},
					{"providerOrganizationId", `"` + b.String() + `"`},
					{"authorizationId", `"` + uuid.NewString() + `"`},
				} {
					p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=
						jsonb_set(response_body,ARRAY['requestAuthorization',$4],$5::jsonb)
						WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$6`,
						p.tenant, p.actors["requestreceiptactor"].id, tc.code,
						mutation.field, mutation.value, key)
					blocked := call()
					if blocked.Code < 400 || blocked.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(blocked.Body.Bytes(), first.Body.Bytes()) {
						t.Fatalf("tampered request receipt %s disclosed stored success: status=%d", mutation.field, blocked.Code)
					}
					p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
						WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$5`,
						p.tenant, p.actors["requestreceiptactor"].id, tc.code, originalEnvelope, key)
				}
				p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body-'requestAuthorization'
					WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
					p.tenant, p.actors["requestreceiptactor"].id, tc.code, key)
				legacy := call()
				if legacy.Code < 400 || legacy.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(legacy.Body.Bytes(), first.Body.Bytes()) {
					t.Fatalf("legacy request receipt without original provider disclosed stored success: status=%d", legacy.Code)
				}
				p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
					WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$5`,
					p.tenant, p.actors["requestreceiptactor"].id, tc.code, originalEnvelope, key)
				if got := requestAuthorizationReviewEffects(t, p); got != baseline {
					t.Fatalf("request receipt tampering changed effects: %v -> %v", baseline, got)
				}
				p.h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp()
					WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NULL`,
					p.actors["requestreceiptactor"].id, p.tenant)
				noSession := call()
				if noSession.Code != http.StatusUnauthorized || noSession.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(noSession.Body.Bytes(), first.Body.Bytes()) {
					t.Fatalf("revoked session disclosed request receipt: status=%d", noSession.Code)
				}
				if got := requestAuthorizationReviewEffects(t, p); got != baseline {
					t.Fatalf("revoked session changed request effects: %v -> %v", baseline, got)
				}
				p.h.AdminExec(`UPDATE iam.session SET revoked_at=NULL
					WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NOT NULL`,
					p.actors["requestreceiptactor"].id, p.tenant)
				restoredSession := call()
				if restoredSession.Code != first.Code || !bytes.Equal(restoredSession.Body.Bytes(), first.Body.Bytes()) ||
					restoredSession.Header().Get("ETag") != first.Header().Get("ETag") || restoredSession.Header().Get("Idempotent-Replayed") != "true" {
					t.Fatalf("restored session changed request receipt: status=%d", restoredSession.Code)
				}
			}
		})
	}
}

func requestAuthorizationReviewEffects(t *testing.T, p *hf013nPilot) [13]int64 {
	t.Helper()
	queries := [13]string{
		`SELECT count(*) FROM service.service_request WHERE tenant_id=$1`,
		`SELECT count(*) FROM service.service_request_version WHERE tenant_id=$1`,
		`SELECT count(*) FROM service.service_request_item WHERE tenant_id=$1`,
		`SELECT count(*) FROM workflow.status_event WHERE tenant_id=$1`,
		`SELECT count(*) FROM service.authorization WHERE tenant_id=$1`,
		`SELECT count(*) FROM service.authorization_item WHERE tenant_id=$1`,
		`SELECT count(*) FROM service.fulfilment WHERE tenant_id=$1`,
		`SELECT count(*) FROM service.voucher WHERE tenant_id=$1`,
		`SELECT count(*) FROM benefit.entitlement_reservation WHERE tenant_id=$1`,
		`SELECT count(*) FROM benefit.entitlement_ledger WHERE tenant_id=$1`,
		`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`,
		`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND event_category='BUSINESS'`,
		`SELECT count(*) FROM system.idempotency_record WHERE tenant_id=$1 AND response_status BETWEEN 200 AND 299`,
	}
	var out [13]int64
	for i, query := range queries {
		if err := p.h.Admin.QueryRow(context.Background(), query, p.tenant).Scan(&out[i]); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestRequestAuthorizationAuthoritySevenAuthorizationReceipts(t *testing.T) {
	for _, tc := range []struct {
		name, code, permission string
		want                   int
	}{
		{"authorization-create", "authorization.create", "authorization.manage", http.StatusCreated},
		{"authorization-extend", "authorization.extend", "authorization.manage", http.StatusOK},
		{"authorization-cancel", "authorization.cancel", "authorization.manage", http.StatusOK},
		{"fulfilment-create", "fulfilment.create", "fulfilment.record", http.StatusCreated},
		{"fulfilment-complete", "fulfilment.complete", "fulfilment.record", http.StatusOK},
		{"fulfilment-cancel", "fulfilment.cancel", "fulfilment.record", http.StatusOK},
		{"voucher-redeem", "voucher.redeem", "voucher.redeem", http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newHF013nPilot(t)
			clock := func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }
			seed := hf013nSeedAdmission(t, p, clock)
			cursors, err := httpx.NewCursorCodec([]byte("request-authority-review-cursor-32"))
			if err != nil {
				t.Fatal(err)
			}
			requests, err := requestapp.New(requestapp.Deps{Pool: p.h.App, Repo: requestpg.New(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
			if err != nil {
				t.Fatal(err)
			}
			entitlements, err := ledger.New(ledger.Deps{Pool: p.h.App, Audit: auditpg.New(), Logger: p.logger})
			if err != nil {
				t.Fatal(err)
			}
			authorizations, err := authorizationapp.New(authorizationapp.Deps{Pool: p.h.App, Repo: authorizationpg.New(), Ledger: entitlements.Ledger(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
			if err != nil {
				t.Fatal(err)
			}
			p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident,
				requests: requests, authorizations: authorizations, limiter: ratelimit.NewPostgres(p.h.App)})
			a := seed.provider
			b := p.h.CreateTenantOrganization(p.tenant, "Authorization receipt unrelated B", "PROVIDER")
			p.scopedConsumerActor("authorizationreceiptseed", a, b,
				"service_request.create", "service_request.submit", "service_request.review",
				"authorization.manage", "fulfilment.record", "voucher.redeem")
			p.scopedConsumerActor("authorizationreceiptactor", a, b, "service_request.read")
			originalGrant := clinicalReviewGrant(p, "authorizationreceiptactor", "AUTH_RECEIPT_"+strings.ToUpper(strings.ReplaceAll(tc.name, "-", "_")), tc.permission, a)
			clinicalReviewGrant(p, "authorizationreceiptactor", "AUTH_RECEIPT_B_"+strings.ToUpper(strings.ReplaceAll(tc.name, "-", "_")), tc.permission, b)
			var serviceID uuid.UUID
			seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
			status, requestBody, requestHeaders := p.request("authorizationreceiptseed", http.MethodPost,
				"/api/v1/service-requests", map[string]any{"requestType": "DIRECT_SERVICE", "personId": seed.person.String(),
					"programId": seed.program.String(), "enrollmentId": seed.enrollment.String(),
					"providerOrganizationId": a.String(), "serviceDate": "2026-03-15", "channel": "BACKOFFICE",
					"items": []any{map[string]any{"serviceDefinitionId": serviceID.String(), "requestedQuantity": "1", "unitType": "NIGHT"}}},
				map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "auth-receipt-source-" + uuid.NewString()})
			if status != http.StatusCreated {
				t.Fatalf("seed request=%d %v", status, requestBody)
			}
			requestID := hf013nID(t, requestBody, "id")
			requestPath := "/api/v1/service-requests/" + requestID.String()
			status, requestBody, requestHeaders = p.request("authorizationreceiptseed", http.MethodPost, requestPath+"/submit", nil,
				map[string]string{"X-Kapsora-App": "provider", "If-Match": requestHeaders.Get("ETag"), "Idempotency-Key": "auth-receipt-submit-" + uuid.NewString()})
			if status != http.StatusOK {
				t.Fatalf("seed submit=%d %v", status, requestBody)
			}
			status, requestBody, _ = p.request("authorizationreceiptseed", http.MethodPost, requestPath+"/approve",
				map[string]any{"reasonCode": "COVERED"}, map[string]string{"X-Kapsora-App": "provider",
					"If-Match": requestHeaders.Get("ETag"), "Idempotency-Key": "auth-receipt-approve-" + uuid.NewString()})
			if status != http.StatusOK {
				t.Fatalf("seed approve=%d %v", status, requestBody)
			}
			authBody := map[string]any{"requestId": requestID.String(), "validTo": "2026-03-17T12:00:00Z"}
			path := "/api/v1/authorizations"
			body := any(authBody)
			etag := ""
			var authorizationID, authorizationItemID, fulfilmentID uuid.UUID
			if tc.name != "authorization-create" {
				status, auth, headers := p.request("authorizationreceiptseed", http.MethodPost, path, authBody,
					map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "auth-receipt-seed-auth-" + uuid.NewString()})
				if status != http.StatusCreated {
					t.Fatalf("seed authorization=%d %v", status, auth)
				}
				authorizationID, etag = hf013nID(t, auth, "id"), headers.Get("ETag")
				items, _ := auth["items"].([]any)
				if len(items) != 1 {
					t.Fatalf("seed auth items=%v", auth["items"])
				}
				authorizationItemID = hf013nID(t, items[0].(map[string]any), "id")
			}
			if tc.name == "authorization-extend" {
				path += "/" + authorizationID.String() + "/extend"
				body = map[string]any{"validTo": "2026-03-19T12:00:00Z", "reasonCode": "TEST"}
			} else if tc.name == "authorization-cancel" {
				path += "/" + authorizationID.String() + "/cancel"
				body = map[string]any{"reasonCode": "MEMBER_WITHDREW"}
			} else if strings.HasPrefix(tc.name, "fulfilment-") {
				path = "/api/v1/fulfilments"
				body = map[string]any{"authorizationId": authorizationID.String(), "performedAt": "2026-03-15T12:00:00Z",
					"items": []any{map[string]any{"authorizationItemId": authorizationItemID.String(), "actualQuantity": "1"}}}
				etag = ""
				if tc.name != "fulfilment-create" {
					status, fulfil, headers := p.request("authorizationreceiptseed", http.MethodPost, path, body,
						map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "auth-receipt-seed-fulfil-" + uuid.NewString()})
					if status != http.StatusCreated {
						t.Fatalf("seed fulfilment=%d %v", status, fulfil)
					}
					fulfilmentID, etag = hf013nID(t, fulfil, "id"), headers.Get("ETag")
					path += "/" + fulfilmentID.String()
					body = nil
					if tc.name == "fulfilment-complete" {
						path += "/complete"
					} else {
						path += "/cancel"
						body = map[string]any{"reasonCode": "MEMBER_WITHDREW"}
					}
				}
			} else if tc.name == "voucher-redeem" {
				status, issued, _ := p.request("authorizationreceiptseed", http.MethodPost,
					"/api/v1/authorizations/"+authorizationID.String()+"/vouchers", nil,
					map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "ignored-" + uuid.NewString()})
				if status != http.StatusCreated {
					t.Fatalf("seed voucher issue status=%d", status)
				}
				token, _ := issued["token"].(string)
				if token == "" {
					t.Fatal("voucher issue omitted token")
				}
				path = "/api/v1/vouchers:redeem"
				body = map[string]any{"token": token, "performedAt": "2026-03-15T12:00:00Z",
					"items": []any{map[string]any{"authorizationItemId": authorizationItemID.String(), "actualQuantity": "1"}}}
				etag = ""
			}
			key := "authorization-receipt-" + tc.name + "-" + uuid.NewString()
			headers := map[string]string{"Idempotency-Key": key}
			if etag != "" {
				headers["If-Match"] = etag
			}
			call := func() *httptest.ResponseRecorder {
				return clinicalReviewRaw(t, p, "authorizationreceiptactor", http.MethodPost, path, body, headers)
			}
			first := call()
			if first.Code != tc.want {
				t.Fatalf("first %s receipt status=%d body=%s", tc.code, first.Code, first.Body.String())
			}
			baseline := requestAuthorizationReviewEffects(t, p)
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, originalGrant)
			denied := call()
			if denied.Code < 400 || denied.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) {
				t.Fatalf("revoked %s disclosed stored receipt: status=%d", tc.code, denied.Code)
			}
			if got := requestAuthorizationReviewEffects(t, p); got != baseline {
				t.Fatalf("revoked %s changed effects: %v -> %v", tc.code, baseline, got)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, originalGrant)
			restored := call()
			if restored.Code != first.Code || !bytes.Equal(restored.Body.Bytes(), first.Body.Bytes()) || restored.Header().Get("ETag") != first.Header().Get("ETag") || restored.Header().Get("Idempotent-Replayed") != "true" {
				t.Fatalf("restored %s altered receipt: status=%d", tc.code, restored.Code)
			}
			if got := requestAuthorizationReviewEffects(t, p); got != baseline {
				t.Fatalf("restored %s changed effects: %v -> %v", tc.code, baseline, got)
			}
			if tc.name == "authorization-create" || tc.name == "fulfilment-create" || tc.name == "voucher-redeem" {
				var originalEnvelope string
				if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body::text
					FROM system.idempotency_record WHERE tenant_id=$1 AND actor_id=$2
					AND command_code=$3 AND idempotency_key=$4`, p.tenant,
					p.actors["authorizationreceiptactor"].id, tc.code, key).Scan(&originalEnvelope); err != nil {
					t.Fatal(err)
				}
				mutations := []struct{ field, value string }{
					{"version", `99`}, {"kind", `"REQUEST"`},
					{"resourceId", `"` + uuid.NewString() + `"`},
					{"sourceRequestId", `"` + uuid.NewString() + `"`},
					{"personId", `"` + uuid.NewString() + `"`},
					{"providerOrganizationId", `"` + b.String() + `"`},
					{"authorizationId", `"` + uuid.NewString() + `"`},
				}
				if tc.name != "authorization-create" {
					mutations = append(mutations, struct{ field, value string }{"fulfilmentId", `"` + uuid.NewString() + `"`})
				}
				if tc.name == "voucher-redeem" {
					mutations = append(mutations, struct{ field, value string }{"voucherId", `"` + uuid.NewString() + `"`})
				}
				for _, mutation := range mutations {
					p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=
						jsonb_set(response_body,ARRAY['requestAuthorization',$4],$5::jsonb)
						WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$6`,
						p.tenant, p.actors["authorizationreceiptactor"].id, tc.code, mutation.field, mutation.value, key)
					blocked := call()
					if blocked.Code < 400 || blocked.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(blocked.Body.Bytes(), first.Body.Bytes()) {
						t.Fatalf("tampered %s receipt %s disclosed stored success: status=%d", tc.code, mutation.field, blocked.Code)
					}
					p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
						WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$5`,
						p.tenant, p.actors["authorizationreceiptactor"].id, tc.code, originalEnvelope, key)
				}
				linkField := "requestId"
				if tc.name != "authorization-create" {
					linkField = "authorizationId"
				}
				alteredEnvelope := requestAuthorizationMutateStoredBody(t, originalEnvelope, linkField, uuid.NewString())
				p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
					WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$5`,
					p.tenant, p.actors["authorizationreceiptactor"].id, tc.code, alteredEnvelope, key)
				linkTampered := call()
				if linkTampered.Code < 400 || linkTampered.Header().Get("Idempotent-Replayed") == "true" {
					t.Fatalf("tampered %s response parent link replayed: status=%d", tc.code, linkTampered.Code)
				}
				p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
					WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$5`,
					p.tenant, p.actors["authorizationreceiptactor"].id, tc.code, originalEnvelope, key)
				p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=response_body-'requestAuthorization'
					WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
					p.tenant, p.actors["authorizationreceiptactor"].id, tc.code, key)
				legacy := call()
				if tc.name == "voucher-redeem" {
					if legacy.Code < 400 || legacy.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(legacy.Body.Bytes(), first.Body.Bytes()) {
						t.Fatalf("legacy redemption without voucher link disclosed success: status=%d", legacy.Code)
					}
				} else if legacy.Code != first.Code || !bytes.Equal(legacy.Body.Bytes(), first.Body.Bytes()) || legacy.Header().Get("ETag") != first.Header().Get("ETag") || legacy.Header().Get("Idempotent-Replayed") != "true" {
					t.Fatalf("valid immutable-link legacy %s receipt was lost: status=%d", tc.code, legacy.Code)
				}
				p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
					WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$5`,
					p.tenant, p.actors["authorizationreceiptactor"].id, tc.code, originalEnvelope, key)
				if got := requestAuthorizationReviewEffects(t, p); got != baseline {
					t.Fatalf("%s metadata/legacy probes changed effects: %v -> %v", tc.code, baseline, got)
				}
			}
		})
	}
}

func requestAuthorizationMutateStoredBody(t *testing.T, envelopeText, field, value string) string {
	t.Helper()
	var envelope map[string]any
	if err := json.Unmarshal([]byte(envelopeText), &envelope); err != nil {
		t.Fatal(err)
	}
	encoded, ok := envelope["body"].(string)
	if !ok {
		t.Fatal("stored success lacks encoded response body")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	response[field] = value
	changed, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	envelope["body"] = base64.StdEncoding.EncodeToString(changed)
	out, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// Every read is checked against its declared operation and the persisted
// request's provider, including reads reached through an authorization child.
func TestRequestAuthorizationAuthorityEightReadRoutes(t *testing.T) {
	p := newHF013nPilot(t)
	clock := func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }
	seed := hf013nSeedAdmission(t, p, clock)
	cursors, err := httpx.NewCursorCodec([]byte("request-authority-review-cursor-32"))
	if err != nil {
		t.Fatal(err)
	}
	requests, err := requestapp.New(requestapp.Deps{Pool: p.h.App, Repo: requestpg.New(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	entitlements, err := ledger.New(ledger.Deps{Pool: p.h.App, Audit: auditpg.New(), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	authorizations, err := authorizationapp.New(authorizationapp.Deps{Pool: p.h.App,
		Repo: authorizationpg.New(), Ledger: entitlements.Ledger(), Audit: auditpg.New(),
		Cursors: cursors, Logger: p.logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, requests: requests, authorizations: authorizations,
		limiter: ratelimit.NewPostgres(p.h.App)})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Request read matrix B", "PROVIDER")
	p.scopedConsumerActor("requestmatrixseed", a, b, "service_request.create", "service_request.submit")
	_, requestRole := p.scopedConsumerActor("requestmatrixreader", a, b, "service_request.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, requestRole, b)
	clinicalReviewGrant(p, "requestmatrixreader", "REQUEST_MATRIX_CREATE_B", "service_request.create", b)
	_, createRole := p.scopedConsumerActor("requestmatrixwriter", a, b, "service_request.create", "service_request.submit", "service_request.review", "service_request.cancel")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, createRole, b)
	clinicalReviewGrant(p, "requestmatrixwriter", "REQUEST_MATRIX_READ_B", "service_request.read", b)
	_, authRole := p.scopedConsumerActor("authmatrixreader", a, b, "authorization.manage")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, authRole, b)
	clinicalReviewGrant(p, "authmatrixreader", "AUTH_MATRIX_REDEEM_B", "voucher.redeem", b)
	var serviceID uuid.UUID
	seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	create := func(provider uuid.UUID, label string) uuid.UUID {
		t.Helper()
		status, body, _ := p.request("requestmatrixseed", http.MethodPost, "/api/v1/service-requests",
			map[string]any{"requestType": "DIRECT_SERVICE", "personId": seed.person.String(),
				"programId": seed.program.String(), "enrollmentId": seed.enrollment.String(),
				"providerOrganizationId": provider.String(), "serviceDate": "2026-03-15", "channel": "BACKOFFICE",
				"items": []any{map[string]any{"serviceDefinitionId": serviceID.String(), "requestedQuantity": "1", "unitType": "NIGHT"}}},
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "request-matrix-" + label + "-" + uuid.NewString()})
		if status != http.StatusCreated {
			t.Fatalf("create %s=%d %v", label, status, body)
		}
		return hf013nID(t, body, "id")
	}
	requestA := create(a, "A")
	requestB := create(b, "B")
	requestPathB := "/api/v1/service-requests/" + requestB.String()
	itemsBody := map[string]any{"items": []any{map[string]any{"serviceDefinitionId": serviceID.String(),
		"requestedQuantity": "1", "unitType": "NIGHT"}}}
	for _, tc := range []struct {
		actor, method, path string
		body                any
		headers             map[string]string
		want                int
	}{
		{"requestmatrixwriter", http.MethodPost, "/api/v1/service-requests", map[string]any{
			"requestType": "DIRECT_SERVICE", "personId": seed.person.String(), "programId": seed.program.String(),
			"enrollmentId": seed.enrollment.String(), "providerOrganizationId": b.String(),
			"serviceDate": "2026-03-15", "channel": "BACKOFFICE", "items": itemsBody["items"]},
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "request-matrix-denied-" + uuid.NewString()}, http.StatusForbidden},
		{"requestmatrixwriter", http.MethodPatch, requestPathB, map[string]any{"serviceDate": "2026-03-16"},
			map[string]string{"X-Kapsora-App": "provider", "Content-Type": "application/merge-patch+json", "If-Match": `"1"`}, http.StatusNotFound},
		{"requestmatrixwriter", http.MethodPut, requestPathB + "/items", itemsBody,
			map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`}, http.StatusNotFound},
		{"requestmatrixwriter", http.MethodPost, requestPathB + "/submit", nil,
			map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "request-matrix-submit-" + uuid.NewString()}, http.StatusNotFound},
	} {
		status, body, _ := p.request(tc.actor, tc.method, tc.path, tc.body, tc.headers)
		if status != tc.want {
			t.Errorf("%s %s borrowed B read: status=%d want=%d body=%v", tc.method, tc.path, status, tc.want, body)
		}
	}
	statusSubmitted, submitted, _ := p.request("requestmatrixseed", http.MethodPost, requestPathB+"/submit", nil,
		map[string]string{"X-Kapsora-App": "provider", "If-Match": `"1"`, "Idempotency-Key": "request-matrix-seed-submit-" + uuid.NewString()})
	if statusSubmitted != http.StatusOK {
		t.Fatalf("submit B for review states=%d %v", statusSubmitted, submitted)
	}
	for _, suffix := range []string{"return", "reject", "approve", "partially-approve"} {
		body := map[string]any{"reasonCode": "REVIEWED"}
		if suffix == "partially-approve" {
			body = map[string]any{"reasonCode": "LIMIT", "items": []any{map[string]any{"lineNo": 1, "status": "REJECTED"}}}
		}
		status, body, _ := p.request("requestmatrixwriter", http.MethodPost, requestPathB+"/"+suffix,
			body, map[string]string{"X-Kapsora-App": "provider",
				"If-Match": `"2"`, "Idempotency-Key": "request-matrix-review-" + suffix + "-" + uuid.NewString()})
		if status != http.StatusNotFound {
			t.Errorf("review %s borrowed B read: status=%d body=%v", suffix, status, body)
		}
	}
	statusCancel, cancelled, _ := p.request("requestmatrixwriter", http.MethodPost, requestPathB+"/cancel",
		map[string]any{"reasonCode": "MEMBER_WITHDREW"}, map[string]string{"X-Kapsora-App": "provider",
			"If-Match": `"2"`, "Idempotency-Key": "request-matrix-cancel-" + uuid.NewString()})
	if statusCancel != http.StatusNotFound {
		t.Errorf("cancel borrowed B read: status=%d body=%v", statusCancel, cancelled)
	}
	seedChild := func(requestID uuid.UUID, suffix string) (uuid.UUID, uuid.UUID) {
		t.Helper()
		var authorizationID, fulfilmentID uuid.UUID
		seed.scan(&authorizationID, `INSERT INTO service.authorization
			(tenant_id,request_id,authorization_reference,valid_from,valid_to,idempotency_key)
			VALUES($1,$2,$3,'2026-03-15T00:00:00Z','2027-01-01T00:00:00Z',$4) RETURNING id`,
			p.tenant, requestID, "AUTH-MATRIX-"+suffix+"-"+uuid.NewString()[:8], "matrix-"+uuid.NewString())
		seed.scan(&fulfilmentID, `INSERT INTO service.fulfilment
			(tenant_id,fulfilment_reference,authorization_id,performed_at)
			VALUES($1,$2,$3,'2026-03-15T12:00:00Z') RETURNING id`,
			p.tenant, "FUL-MATRIX-"+suffix+"-"+uuid.NewString()[:8], authorizationID)
		return authorizationID, fulfilmentID
	}
	authA, fulfilA := seedChild(requestA, "A")
	authB, fulfilB := seedChild(requestB, "B")
	for _, tc := range []struct {
		actor, path string
		private     uuid.UUID
	}{
		{"requestmatrixreader", "/api/v1/service-requests/" + requestB.String(), requestB},
		{"requestmatrixreader", "/api/v1/service-requests/" + requestB.String() + "/versions", requestB},
		{"requestmatrixreader", "/api/v1/service-requests/" + requestB.String() + "/versions/1", requestB},
		{"authmatrixreader", "/api/v1/authorizations/" + authB.String(), authB},
		{"authmatrixreader", "/api/v1/fulfilments/" + fulfilB.String(), fulfilB},
	} {
		status, body, _ := p.request(tc.actor, http.MethodGet, tc.path, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusNotFound {
			t.Errorf("%s read foreign child %s: status=%d body=%v", tc.actor, tc.path, status, body)
		}
	}
	for _, tc := range []struct {
		actor, path      string
		allowed, private uuid.UUID
	}{
		{"requestmatrixreader", "/api/v1/service-requests?limit=1", requestA, requestB},
		{"authmatrixreader", "/api/v1/authorizations?limit=1", authA, authB},
		{"authmatrixreader", "/api/v1/fulfilments?limit=1", fulfilA, fulfilB},
	} {
		status, body, _ := p.request(tc.actor, http.MethodGet, tc.path, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		encoded, _ := json.Marshal(body)
		if status != http.StatusOK || !strings.Contains(string(encoded), tc.allowed.String()) || strings.Contains(string(encoded), tc.private.String()) {
			t.Errorf("%s list scope/pagination %s: status=%d body=%s", tc.actor, tc.path, status, encoded)
		}
	}
	// A valid TENANT grant for the same read alternative remains tenant-wide
	// even when the actor also has a narrow organization grant.
	tenantGrant := p.grant(p.tenant, p.actors["authmatrixreader"].member,
		"AUTH_MATRIX_TENANT_MANAGE", []string{"authorization.manage"})
	// Provider-app sessions retain their provider boundary even with a TENANT
	// permission; AppAny exercises the tenant-wide grant itself.
	statusProvider, providerBody, _ := p.request("authmatrixreader", http.MethodGet,
		"/api/v1/authorizations/"+authB.String(), nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if statusProvider != http.StatusNotFound {
		t.Errorf("provider app widened by TENANT grant: status=%d body=%v", statusProvider, providerBody)
	}
	statusTenant, tenantBody, _ := p.request("authmatrixreader", http.MethodGet,
		"/api/v1/authorizations/"+authB.String(), nil,
		map[string]string{"X-Kapsora-App": ""})
	if statusTenant != http.StatusOK || tenantBody["id"] != authB.String() {
		t.Errorf("same-permission TENANT grant did not cover B: status=%d body=%v", statusTenant, tenantBody)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, tenantGrant)
	statusNarrow, narrowBody, _ := p.request("authmatrixreader", http.MethodGet,
		"/api/v1/authorizations/"+authB.String(), nil,
		map[string]string{"X-Kapsora-App": ""})
	if statusNarrow != http.StatusNotFound {
		t.Errorf("expired TENANT grant retained B access: status=%d body=%v", statusNarrow, narrowBody)
	}
}

func TestRequestAuthorizationAuthorityEightChildWritesAndVoucherPrivacy(t *testing.T) {
	p := newHF013nPilot(t)
	clock := func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }
	seed := hf013nSeedAdmission(t, p, clock)
	cursors, err := httpx.NewCursorCodec([]byte("request-authority-review-cursor-32"))
	if err != nil {
		t.Fatal(err)
	}
	requests, err := requestapp.New(requestapp.Deps{Pool: p.h.App, Repo: requestpg.New(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	entitlements, err := ledger.New(ledger.Deps{Pool: p.h.App, Audit: auditpg.New(), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	authorizations, err := authorizationapp.New(authorizationapp.Deps{Pool: p.h.App, Repo: authorizationpg.New(), Ledger: entitlements.Ledger(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident,
		requests: requests, authorizations: authorizations, limiter: ratelimit.NewPostgres(p.h.App)})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Authorization write private B", "PROVIDER")
	p.scopedConsumerActor("childwriteseed", a, b, "service_request.create", "service_request.submit",
		"service_request.review", "authorization.manage", "fulfilment.record", "voucher.redeem")
	_, role := p.scopedConsumerActor("childwriteactor", a, b,
		"authorization.manage", "fulfilment.record", "voucher.redeem")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	clinicalReviewGrant(p, "childwriteactor", "CHILD_WRITE_READ_B", "service_request.read", b)
	var serviceID uuid.UUID
	seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	status, body, headers := p.request("childwriteseed", http.MethodPost, "/api/v1/service-requests",
		map[string]any{"requestType": "DIRECT_SERVICE", "personId": seed.person.String(), "programId": seed.program.String(),
			"enrollmentId": seed.enrollment.String(), "providerOrganizationId": b.String(),
			"serviceDate": "2026-03-15", "channel": "BACKOFFICE",
			"items": []any{map[string]any{"serviceDefinitionId": serviceID.String(), "requestedQuantity": "2", "unitType": "NIGHT"}}},
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "child-write-request-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("seed B request=%d %v", status, body)
	}
	requestID := hf013nID(t, body, "id")
	requestPath := "/api/v1/service-requests/" + requestID.String()
	status, body, headers = p.request("childwriteseed", http.MethodPost, requestPath+"/submit", nil,
		map[string]string{"X-Kapsora-App": "provider", "If-Match": headers.Get("ETag"), "Idempotency-Key": "child-write-submit-" + uuid.NewString()})
	if status != http.StatusOK {
		t.Fatalf("seed B submit=%d %v", status, body)
	}
	status, body, _ = p.request("childwriteseed", http.MethodPost, requestPath+"/approve", map[string]any{"reasonCode": "COVERED"},
		map[string]string{"X-Kapsora-App": "provider", "If-Match": headers.Get("ETag"), "Idempotency-Key": "child-write-approve-" + uuid.NewString()})
	if status != http.StatusOK {
		t.Fatalf("seed B approve=%d %v", status, body)
	}
	authBody := map[string]any{"requestId": requestID.String(), "validTo": "2026-03-17T12:00:00Z"}
	status, body, authHeaders := p.request("childwriteseed", http.MethodPost, "/api/v1/authorizations", authBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "child-write-auth-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("seed B authorization=%d %v", status, body)
	}
	authID := hf013nID(t, body, "id")
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("seed B auth items=%v", body["items"])
	}
	itemID := hf013nID(t, items[0].(map[string]any), "id")
	fulBody := map[string]any{"authorizationId": authID.String(), "performedAt": "2026-03-15T12:00:00Z",
		"items": []any{map[string]any{"authorizationItemId": itemID.String(), "actualQuantity": "1"}}}
	status, body, fulHeaders := p.request("childwriteseed", http.MethodPost, "/api/v1/fulfilments", fulBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "child-write-ful-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("seed B fulfilment=%d %v", status, body)
	}
	fulID := hf013nID(t, body, "id")
	beforeIssue := requestAuthorizationReviewEffects(t, p)
	status, issued, _ := p.request("childwriteseed", http.MethodPost, "/api/v1/authorizations/"+authID.String()+"/vouchers", nil,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "issue-must-not-cache-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("seed B issue=%d", status)
	}
	token, _ := issued["token"].(string)
	if token == "" {
		t.Fatal("seed B issue omitted token")
	}
	if afterIssue := requestAuthorizationReviewEffects(t, p); afterIssue[12] != beforeIssue[12] {
		t.Fatalf("voucher issuance wrote a successful receipt: before=%d after=%d", beforeIssue[12], afterIssue[12])
	}
	var plaintextRecords int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.idempotency_record WHERE tenant_id=$1 AND response_body::text LIKE '%'||$2||'%'`, p.tenant, token).Scan(&plaintextRecords); err != nil {
		t.Fatal(err)
	}
	if plaintextRecords != 0 {
		t.Fatal("voucher plaintext persisted in a successful receipt")
	}
	baseline := requestAuthorizationReviewEffects(t, p)
	for _, tc := range []struct {
		method, path string
		body         any
		match        string
	}{
		{http.MethodPost, "/api/v1/authorizations", authBody, ""},
		{http.MethodPost, "/api/v1/authorizations/" + authID.String() + "/extend", map[string]any{"validTo": "2026-03-19T12:00:00Z", "reasonCode": "TEST"}, authHeaders.Get("ETag")},
		{http.MethodPost, "/api/v1/authorizations/" + authID.String() + "/cancel", map[string]any{"reasonCode": "MEMBER_WITHDREW"}, authHeaders.Get("ETag")},
		{http.MethodPost, "/api/v1/authorizations/" + authID.String() + "/vouchers", nil, ""},
		{http.MethodPost, "/api/v1/fulfilments", fulBody, ""},
		{http.MethodPost, "/api/v1/fulfilments/" + fulID.String() + "/complete", nil, fulHeaders.Get("ETag")},
		{http.MethodPost, "/api/v1/fulfilments/" + fulID.String() + "/cancel", map[string]any{"reasonCode": "MEMBER_WITHDREW"}, fulHeaders.Get("ETag")},
	} {
		h := map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "child-write-denied-" + uuid.NewString()}
		if tc.match != "" {
			h["If-Match"] = tc.match
		}
		got, result, _ := p.request("childwriteactor", tc.method, tc.path, tc.body, h)
		if got != http.StatusNotFound {
			t.Errorf("foreign B write %s: status=%d body=%v", tc.path, got, result)
		}
	}
	redeem := func(candidate string) (int, string) {
		t.Helper()
		got, result, _ := p.request("childwriteactor", http.MethodPost, "/api/v1/vouchers:redeem",
			map[string]any{"token": candidate, "performedAt": "2026-03-15T12:00:00Z",
				"items": []any{map[string]any{"authorizationItemId": itemID.String(), "actualQuantity": "1"}}},
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "child-write-redeem-" + uuid.NewString()})
		code, _ := result["code"].(string)
		return got, code
	}
	realStatus, realCode := redeem(token)
	unknownStatus, unknownCode := redeem(uuid.NewString())
	if realStatus != unknownStatus || realCode != unknownCode || realStatus != http.StatusNotFound {
		t.Errorf("foreign real voucher distinguishable from unknown: real=%d/%s unknown=%d/%s", realStatus, realCode, unknownStatus, unknownCode)
	}
	if after := requestAuthorizationReviewEffects(t, p); after != baseline {
		t.Fatalf("foreign child writes changed effects: %v -> %v", baseline, after)
	}
}

// A PERSON(P) request-read grant and an authorization-manage(A) grant are
// independent read alternatives. Neither may be combined into unrestricted B/Q.
func TestRequestAuthorizationAuthorityMixedPersonAndOrganizationAlternatives(t *testing.T) {
	p := newHF013nPilot(t)
	clock := func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }
	seed := hf013nSeedAdmission(t, p, clock)
	cursors, err := httpx.NewCursorCodec([]byte("request-authority-review-cursor-32"))
	if err != nil {
		t.Fatal(err)
	}
	requests, err := requestapp.New(requestapp.Deps{Pool: p.h.App, Repo: requestpg.New(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	entitlements, err := ledger.New(ledger.Deps{Pool: p.h.App, Audit: auditpg.New(), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	authorizations, err := authorizationapp.New(authorizationapp.Deps{Pool: p.h.App, Repo: authorizationpg.New(), Ledger: entitlements.Ledger(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, requests: requests, authorizations: authorizations, limiter: ratelimit.NewPostgres(p.h.App)})
	a := seed.provider
	b := p.h.CreateTenantOrganization(p.tenant, "Mixed reader B", "PROVIDER")
	p.scopedConsumerActor("mixedseed", a, b, "service_request.create", "service_request.submit", "service_request.review", "authorization.manage")
	personGrant, readRole := p.scopedConsumerActor("mixedreader", a, b, "service_request.read")
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PERSON',scope_id=$1 WHERE id=$2`, seed.person, personGrant)
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, readRole, b)
	clinicalReviewGrant(p, "mixedreader", "MIXED_MANAGE_A", "authorization.manage", a)
	var sponsor, plan, definition, personQ, sponsorMemberQ, enrollmentQ, accountQ, serviceID uuid.UUID
	seed.scan(&sponsor, `SELECT sponsor_tenant_organization_id FROM benefit.program WHERE tenant_id=$1 AND id=$2`, p.tenant, seed.program)
	seed.scan(&plan, `SELECT plan_id FROM benefit.enrollment WHERE tenant_id=$1 AND id=$2`, p.tenant, seed.enrollment)
	seed.scan(&definition, `SELECT d.id FROM benefit.entitlement_definition d JOIN benefit.plan_version v ON v.tenant_id=d.tenant_id AND v.id=d.plan_version_id WHERE d.tenant_id=$1 AND v.plan_id=$2 AND d.code='INPATIENT_DAY'`, p.tenant, plan)
	seed.scan(&serviceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	seed.scan(&personQ, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Mixed','Q','mixed q') RETURNING id`, p.tenant)
	seed.scan(&sponsorMemberQ, `INSERT INTO party.sponsor_membership(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,status,valid_period) VALUES($1,$2,$3,'MEMBER','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, personQ, sponsor)
	seed.scan(&enrollmentQ, `INSERT INTO benefit.enrollment(tenant_id,sponsor_membership_id,plan_id,status,valid_period) VALUES($1,$2,$3,'ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, sponsorMemberQ, plan)
	seed.scan(&accountQ, `INSERT INTO benefit.entitlement_account(tenant_id,enrollment_id,entitlement_definition_id,benefit_period,total_granted,available_quantity) VALUES($1,$2,$3,daterange('2026-01-01','2027-01-01','[)'),60,60) RETURNING id`, p.tenant, enrollmentQ, definition)
	p.h.AdminExec(`INSERT INTO benefit.entitlement_ledger(tenant_id,entitlement_account_id,movement_type,effective_at,delta_total,delta_available,reference_type,reference_id,idempotency_key) VALUES($1,$2,'GRANT',clock_timestamp(),60,60,'ENROLLMENT',$3,$4)`, p.tenant, accountQ, enrollmentQ, "mixed-q-"+uuid.NewString())
	create := func(person, enrollment, provider uuid.UUID) (uuid.UUID, uuid.UUID) {
		t.Helper()
		status, body, headers := p.request("mixedseed", http.MethodPost, "/api/v1/service-requests",
			map[string]any{"requestType": "DIRECT_SERVICE", "personId": person.String(), "programId": seed.program.String(), "enrollmentId": enrollment.String(),
				"providerOrganizationId": provider.String(), "serviceDate": "2026-03-15", "channel": "BACKOFFICE",
				"items": []any{map[string]any{"serviceDefinitionId": serviceID.String(), "requestedQuantity": "1", "unitType": "NIGHT"}}},
			map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "mixed-create-" + uuid.NewString()})
		if status != http.StatusCreated {
			t.Fatalf("mixed create=%d %v", status, body)
		}
		requestID := hf013nID(t, body, "id")
		path := "/api/v1/service-requests/" + requestID.String()
		status, body, headers = p.request("mixedseed", http.MethodPost, path+"/submit", nil, map[string]string{"X-Kapsora-App": "provider", "If-Match": headers.Get("ETag"), "Idempotency-Key": "mixed-submit-" + uuid.NewString()})
		if status != http.StatusOK {
			t.Fatalf("mixed submit=%d %v", status, body)
		}
		status, body, _ = p.request("mixedseed", http.MethodPost, path+"/approve", map[string]any{"reasonCode": "COVERED"}, map[string]string{"X-Kapsora-App": "provider", "If-Match": headers.Get("ETag"), "Idempotency-Key": "mixed-approve-" + uuid.NewString()})
		if status != http.StatusOK {
			t.Fatalf("mixed approve=%d %v", status, body)
		}
		status, body, _ = p.request("mixedseed", http.MethodPost, "/api/v1/authorizations", map[string]any{"requestId": requestID.String(), "validTo": "2026-03-17T12:00:00Z"}, map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "mixed-auth-" + uuid.NewString()})
		if status != http.StatusCreated {
			t.Fatalf("mixed authorization=%d %v", status, body)
		}
		return requestID, hf013nID(t, body, "id")
	}
	requestPA, authPA := create(seed.person, seed.enrollment, a)
	requestPB, authPB := create(seed.person, seed.enrollment, b)
	requestQA, authQA := create(personQ, enrollmentQ, a)
	requestQB, authQB := create(personQ, enrollmentQ, b)
	_ = requestPA
	_ = authPA
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v1/service-requests/" + requestPB.String(), http.StatusOK},
		{"/api/v1/service-requests/" + requestQA.String(), http.StatusNotFound},
		{"/api/v1/service-requests/" + requestQB.String(), http.StatusNotFound},
		{"/api/v1/authorizations/" + authPB.String(), http.StatusOK},
		{"/api/v1/authorizations/" + authQA.String(), http.StatusOK},
		{"/api/v1/authorizations/" + authQB.String(), http.StatusNotFound},
	} {
		status, body, _ := p.request("mixedreader", http.MethodGet, tc.path, nil, map[string]string{"X-Kapsora-App": ""})
		if status != tc.want {
			t.Errorf("mixed PERSON(P)+manage(A) %s: status=%d want=%d body=%v", tc.path, status, tc.want, body)
		}
	}
	status, page, _ := p.request("mixedreader", http.MethodGet, "/api/v1/authorizations?limit=10", nil, map[string]string{"X-Kapsora-App": ""})
	encoded, _ := json.Marshal(page)
	if status != http.StatusOK || !bytes.Contains(encoded, []byte(authPB.String())) || !bytes.Contains(encoded, []byte(authQA.String())) || bytes.Contains(encoded, []byte(authQB.String())) {
		t.Errorf("mixed authorization alternatives widened/narrowed list: status=%d body=%s", status, encoded)
	}
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v1/service-requests/" + requestPB.String(), http.StatusOK},
		{"/api/v1/authorizations/" + authPB.String(), http.StatusOK},
		{"/api/v1/service-requests/" + requestQA.String(), http.StatusNotFound},
		{"/api/v1/authorizations/" + authQA.String(), http.StatusNotFound},
	} {
		status, body, _ := p.request("mixedreader", http.MethodGet, tc.path, nil, map[string]string{"X-Kapsora-App": "member"})
		if status != tc.want {
			t.Errorf("member app person cap %s: status=%d want=%d body=%v", tc.path, status, tc.want, body)
		}
	}
}

func TestRequestAuthorizationAuthoritySecondTenantSourceAndChildren(t *testing.T) {
	p := newHF013nPilot(t)
	clock := func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }
	primary := p.tenant
	primarySeed := hf013nSeedAdmission(t, p, clock)
	p.tenant = p.other
	otherSeed := hf013nSeedAdmission(t, p, clock)
	p.tenant = primary
	cursors, err := httpx.NewCursorCodec([]byte("request-authority-review-cursor-32"))
	if err != nil {
		t.Fatal(err)
	}
	requests, err := requestapp.New(requestapp.Deps{Pool: p.h.App, Repo: requestpg.New(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	entitlements, err := ledger.New(ledger.Deps{Pool: p.h.App, Audit: auditpg.New(), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	authorizations, err := authorizationapp.New(authorizationapp.Deps{Pool: p.h.App, Repo: authorizationpg.New(), Ledger: entitlements.Ledger(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, requests: requests, authorizations: authorizations, limiter: ratelimit.NewPostgres(p.h.App)})
	p.grant(p.other, p.actors["otherReader"].member, "OTHER_REQUEST_AUTHORITY", []string{
		"service_request.create", "service_request.submit", "service_request.review", "service_request.read", "authorization.manage", "fulfilment.record"})
	var foreignServiceID uuid.UUID
	otherSeed.scan(&foreignServiceID, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.other)
	p.tenant = p.other
	status, body, headers := p.request("otherReader", http.MethodPost, "/api/v1/service-requests",
		map[string]any{"requestType": "DIRECT_SERVICE", "personId": otherSeed.person.String(), "programId": otherSeed.program.String(),
			"enrollmentId": otherSeed.enrollment.String(), "providerOrganizationId": otherSeed.provider.String(),
			"serviceDate": "2026-03-15", "channel": "BACKOFFICE",
			"items": []any{map[string]any{"serviceDefinitionId": foreignServiceID.String(), "requestedQuantity": "1", "unitType": "NIGHT"}}},
		map[string]string{"Idempotency-Key": "foreign-request-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("foreign tenant request=%d %v", status, body)
	}
	foreignRequest := hf013nID(t, body, "id")
	requestPath := "/api/v1/service-requests/" + foreignRequest.String()
	status, body, headers = p.request("otherReader", http.MethodPost, requestPath+"/submit", nil,
		map[string]string{"If-Match": headers.Get("ETag"), "Idempotency-Key": "foreign-submit-" + uuid.NewString()})
	if status != http.StatusOK {
		t.Fatalf("foreign tenant submit=%d %v", status, body)
	}
	status, body, _ = p.request("otherReader", http.MethodPost, requestPath+"/approve", map[string]any{"reasonCode": "COVERED"},
		map[string]string{"If-Match": headers.Get("ETag"), "Idempotency-Key": "foreign-approve-" + uuid.NewString()})
	if status != http.StatusOK {
		t.Fatalf("foreign tenant approve=%d %v", status, body)
	}
	authBody := map[string]any{"requestId": foreignRequest.String(), "validTo": "2026-03-17T12:00:00Z"}
	status, body, _ = p.request("otherReader", http.MethodPost, "/api/v1/authorizations", authBody,
		map[string]string{"Idempotency-Key": "foreign-auth-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("foreign tenant authorization=%d %v", status, body)
	}
	foreignAuth := hf013nID(t, body, "id")
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("foreign tenant authorization items=%v", body["items"])
	}
	foreignItem := hf013nID(t, items[0].(map[string]any), "id")
	status, body, _ = p.request("otherReader", http.MethodPost, "/api/v1/fulfilments",
		map[string]any{"authorizationId": foreignAuth.String(), "performedAt": "2026-03-15T12:00:00Z",
			"items": []any{map[string]any{"authorizationItemId": foreignItem.String(), "actualQuantity": "1"}}},
		map[string]string{"Idempotency-Key": "foreign-fulfil-" + uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("foreign tenant fulfilment=%d %v", status, body)
	}
	foreignFul := hf013nID(t, body, "id")
	p.tenant = primary
	probeProvider := p.h.CreateTenantOrganization(primary, "Primary tenant second provider", "PROVIDER")
	p.scopedConsumerActor("tenantprobe", primarySeed.provider, probeProvider,
		"service_request.read", "authorization.manage", "fulfilment.record")
	for _, path := range []string{requestPath, "/api/v1/authorizations/" + foreignAuth.String(),
		"/api/v1/fulfilments/" + foreignFul.String()} {
		got, result, _ := p.request("tenantprobe", http.MethodGet, path, nil, map[string]string{"X-Kapsora-App": "provider"})
		if got != http.StatusNotFound {
			t.Errorf("first tenant disclosed foreign %s: status=%d body=%v", path, got, result)
		}
	}
	baseline := requestAuthorizationReviewEffects(t, p)
	got, result, _ := p.request("tenantprobe", http.MethodPost, "/api/v1/authorizations", authBody,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "foreign-source-denied-" + uuid.NewString()})
	if got != http.StatusNotFound {
		t.Errorf("first tenant selected foreign request: status=%d body=%v", got, result)
	}
	if after := requestAuthorizationReviewEffects(t, p); after != baseline {
		t.Fatalf("foreign source denial changed first tenant effects: %v -> %v", baseline, after)
	}
}
