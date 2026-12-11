package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

type legalHoldReviewEffects struct {
	holds, placeAudits, releaseAudits, receipts, outbox, scans int
	version                                                    int64
	released                                                   bool
}

func legalHoldReviewEffectsOf(t *testing.T, p *hf013nPilot, holdID uuid.UUID) legalHoldReviewEffects {
	t.Helper()
	var e legalHoldReviewEffects
	err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*), coalesce(max(row_version),0), coalesce(bool_or(released_at IS NOT NULL),false)
		FROM document.legal_hold WHERE tenant_id=$1 AND id=$2`, p.tenant, holdID).Scan(&e.holds, &e.version, &e.released)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		dst *int
		sql string
	}{
		{&e.placeAudits, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='document.legal_hold.place' AND outcome='SUCCESS'`},
		{&e.releaseAudits, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='document.legal_hold.release' AND outcome='SUCCESS'`},
		{&e.receipts, `SELECT count(*) FROM system.idempotency_record WHERE tenant_id=$1 AND command_code IN ('legal_hold.place','legal_hold.release') AND response_status BETWEEN 200 AND 299`},
		{&e.outbox, `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`},
		{&e.scans, `SELECT count(*) FROM document.scan_result WHERE tenant_id=$1`},
	} {
		if err := p.h.Admin.QueryRow(context.Background(), q.sql, p.tenant).Scan(q.dst); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// These requests use real sessions, app-filtered grants, the production router and
// PostgreSQL receipts. Free-text reasons deliberately stay out of failure output.
func legalHoldReviewRaw(p *hf013nPilot, actor, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	p.t.Helper()
	return documentAuthorityReviewRaw(p, actor, http.MethodPost, path, body, headers)
}

func legalHoldReviewPlace(p *hf013nPilot, actor, objectID, key string) *httptest.ResponseRecorder {
	p.t.Helper()
	return legalHoldReviewRaw(p, actor, "/api/v1/legal-holds/", map[string]any{
		"documentId": objectID, "reason": "Authority review reason",
	}, map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": key})
}

func legalHoldReviewRelease(p *hf013nPilot, actor, holdID, etag, key string) *httptest.ResponseRecorder {
	p.t.Helper()
	return legalHoldReviewRaw(p, actor, "/api/v1/legal-holds/"+holdID+"/release", nil,
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": key, "If-Match": etag})
}

func legalHoldReviewReceiptEqual(t *testing.T, label string, got, first *httptest.ResponseRecorder) {
	t.Helper()
	if got.Code != first.Code || !bytes.Equal(got.Body.Bytes(), first.Body.Bytes()) ||
		got.Header().Get("ETag") != first.Header().Get("ETag") ||
		got.Header().Get("Cache-Control") != first.Header().Get("Cache-Control") ||
		got.Header().Get("Idempotent-Replayed") != "true" {
		t.Errorf("%s receipt changed: status=%d replayed=%q", label, got.Code, got.Header().Get("Idempotent-Replayed"))
	}
}

func TestLegalHoldAuthorityReviewAuthenticatedScopeAndReceipts(t *testing.T) {
	p, _ := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Hold review A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Hold review B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "HOLD_REVIEW_SEED_UPLOAD", []string{"document.upload"})
	p.grant(p.tenant, p.actors["maker"].member, "HOLD_REVIEW_SEED_MANAGE", []string{"document.legal_hold.manage"})
	aObject := documentAuthorityReviewCreate(t, p, "maker", a, "hold-review-object-a")
	bObject := documentAuthorityReviewCreate(t, p, "maker", b, "hold-review-object-b")
	grantA, role := p.scopedConsumerActor("holdreview", a, b, "document.legal_hold.manage")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	uploadB := p.grant(p.tenant, p.actors["holdreview"].member, "HOLD_REVIEW_UPLOAD_B", []string{"document.upload", "document.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, b, uploadB)

	firstPlace := legalHoldReviewPlace(p, "holdreview", aObject, "hold-review-place-a")
	if firstPlace.Code != http.StatusCreated {
		t.Fatalf("authorized A placement status=%d", firstPlace.Code)
	}
	placed := documentAuthorityReviewJSON(t, firstPlace)
	holdID, _ := placed["id"].(string)
	if _, err := uuid.Parse(holdID); err != nil {
		t.Fatalf("placement response hold ID invalid: %v", err)
	}
	firstRelease := legalHoldReviewRelease(p, "holdreview", holdID, firstPlace.Header().Get("ETag"), "hold-review-release-a")
	if firstRelease.Code != http.StatusOK {
		t.Fatalf("authorized A release status=%d", firstRelease.Code)
	}
	if got := legalHoldReviewEffectsOf(t, p, uuid.MustParse(holdID)); got.holds != 1 || got.placeAudits != 1 || got.releaseAudits != 1 || got.version != 2 || !got.released {
		t.Fatalf("initial place/release effects: %+v", got)
	}

	t.Run("unrelated permission cannot widen release", func(t *testing.T) {
		seed := legalHoldReviewRaw(p, "maker", "/api/v1/legal-holds/", map[string]any{
			"documentId": bObject, "reason": "Authority review reason",
		}, map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "hold-review-seed-b"})
		if seed.Code != http.StatusCreated {
			t.Fatalf("B hold seed status=%d", seed.Code)
		}
		bID, _ := documentAuthorityReviewJSON(t, seed)["id"].(string)
		response := legalHoldReviewRelease(p, "holdreview", bID, seed.Header().Get("ETag"), "hold-review-denied-release-b")
		if response.Code != http.StatusNotFound {
			t.Errorf("B hold release status=%d want=404", response.Code)
		}
	})
	t.Run("unrelated permission cannot widen place", func(t *testing.T) {
		response := legalHoldReviewPlace(p, "holdreview", bObject, "hold-review-denied-b")
		if response.Code != http.StatusNotFound {
			t.Errorf("B object placement status=%d want=404", response.Code)
		}
	})

	beforeReplay := legalHoldReviewEffectsOf(t, p, uuid.MustParse(holdID))
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	for _, tc := range []struct {
		label string
		call  func() *httptest.ResponseRecorder
		first *httptest.ResponseRecorder
	}{
		{"place", func() *httptest.ResponseRecorder {
			return legalHoldReviewPlace(p, "holdreview", aObject, "hold-review-place-a")
		}, firstPlace},
		{"release", func() *httptest.ResponseRecorder {
			return legalHoldReviewRelease(p, "holdreview", holdID, firstPlace.Header().Get("ETag"), "hold-review-release-a")
		}, firstRelease},
	} {
		t.Run("revoked "+tc.label+" receipt", func(t *testing.T) {
			got := tc.call()
			if got.Code < 400 || bytes.Equal(got.Body.Bytes(), tc.first.Body.Bytes()) || got.Header().Get("Idempotent-Replayed") == "true" {
				t.Errorf("revoked %s receipt exposed success: status=%d replayed=%q", tc.label, got.Code, got.Header().Get("Idempotent-Replayed"))
			}
		})
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grantA)
	legalHoldReviewReceiptEqual(t, "restored place", legalHoldReviewPlace(p, "holdreview", aObject, "hold-review-place-a"), firstPlace)
	legalHoldReviewReceiptEqual(t, "restored release", legalHoldReviewRelease(p, "holdreview", holdID, firstPlace.Header().Get("ETag"), "hold-review-release-a"), firstRelease)
	if afterReplay := legalHoldReviewEffectsOf(t, p, uuid.MustParse(holdID)); afterReplay != beforeReplay {
		t.Errorf("receipt replay changed business effects: before=%+v after=%+v", beforeReplay, afterReplay)
	}

	var count int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.legal_hold WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(holdID)).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("original hold count=%d want=1", count)
	}
	var reasonInAudit int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND action_code IN ('document.legal_hold.place','document.legal_hold.release')
		AND detail_json::text LIKE '%Authority review reason%'`, p.tenant).Scan(&reasonInAudit); err != nil {
		t.Fatal(err)
	}
	if reasonInAudit != 0 {
		t.Errorf("free-text hold reason appeared in business audit details: %d", reasonInAudit)
	}
}

func TestLegalHoldAuthorityReviewStandardTenantAdminAndTargetPreservation(t *testing.T) {
	p, _ := documentAuthorityReviewPilot(t)
	org := p.h.CreateTenantOrganization(p.tenant, "Hold tenant role", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "HOLD_TENANT_SEED_UPLOAD", []string{"document.upload"})
	objectID := documentAuthorityReviewCreate(t, p, "maker", org, "hold-tenant-object")
	var role uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM iam.role WHERE tenant_id=$1 AND code='TENANT_ADMIN'`, p.tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	var unrelated int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code IN ('document.read','health.clinical.read')`, p.tenant, role).Scan(&unrelated); err != nil {
		t.Fatal(err)
	}
	if unrelated != 0 {
		t.Fatalf("TENANT_ADMIN unexpectedly has read/clinical permissions: %d", unrelated)
	}
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id) VALUES($1,$2,$3)`, p.tenant, p.actors["checker"].member, role)
	// A separate narrow grant cannot veto a valid tenant-wide hold grant.
	narrow := p.grant(p.tenant, p.actors["checker"].member, "HOLD_TENANT_NARROW", []string{"document.legal_hold.manage"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, org, narrow)
	var personA, personB uuid.UUID
	for _, dst := range []*uuid.UUID{&personA, &personB} {
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Hold','Review','hold review') RETURNING id`, p.tenant).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		label string
		body  map[string]any
	}{
		{"object", map[string]any{"documentId": objectID}},
		{"person", map[string]any{"personId": personA.String()}},
		{"aggregate", map[string]any{"aggregateType": "HOLD_REVIEW", "aggregateId": uuid.NewString()}},
		{"all targets", map[string]any{"documentId": documentAuthorityReviewCreate(t, p, "maker", org, "hold-tenant-multi-object"), "personId": personB.String(), "aggregateType": "HOLD_REVIEW", "aggregateId": uuid.NewString()}},
	}
	for i, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			tc.body["reason"] = "Authority review reason"
			first := legalHoldReviewRaw(p, "checker", "/api/v1/legal-holds/", tc.body,
				map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "hold-tenant-form-" + uuid.NewString()})
			if first.Code != http.StatusCreated {
				t.Fatalf("TENANT_ADMIN target form %d placement status=%d", i, first.Code)
			}
			view := documentAuthorityReviewJSON(t, first)
			for _, field := range []string{"documentId", "personId", "aggregateId"} {
				if want, ok := tc.body[field]; ok && view[field] != want {
					t.Errorf("%s target %s=%v want=%v", tc.label, field, view[field], want)
				}
			}
			id, _ := view["id"].(string)
			if _, err := uuid.Parse(id); err != nil {
				t.Fatalf("hold ID invalid: %v", err)
			}
			released := legalHoldReviewRaw(p, "checker", "/api/v1/legal-holds/"+id+"/release", nil,
				map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "hold-tenant-release-" + uuid.NewString(), "If-Match": first.Header().Get("ETag")})
			if released.Code != http.StatusOK {
				t.Errorf("TENANT_ADMIN target form %d release status=%d", i, released.Code)
			}
		})
	}
	denied := legalHoldReviewPlace(p, "ungranted", objectID, "hold-standard-member-denied")
	if denied.Code != http.StatusForbidden {
		t.Errorf("standard ungranted member status=%d want=403", denied.Code)
	}
	var providerRole uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM iam.role WHERE tenant_id=$1 AND code='PROVIDER_BILLING'`, p.tenant).Scan(&providerRole); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type,scope_id) VALUES($1,$2,$3,'ORGANIZATION',$4)`, p.tenant, p.actors["reader"].member, providerRole, org)
	providerDenied := legalHoldReviewPlace(p, "reader", objectID, "hold-standard-provider-denied")
	if providerDenied.Code != http.StatusForbidden {
		t.Errorf("standard provider billing status=%d want=403", providerDenied.Code)
	}
}

func legalHoldReviewReceiptMutation(t *testing.T, p *hf013nPilot, actor, command, key string,
	mutate func(map[string]any), replay func() *httptest.ResponseRecorder) {
	t.Helper()
	var original []byte
	err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
		p.tenant, p.actors[actor].id, command, key).Scan(&original)
	if err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(original, &envelope); err != nil {
		t.Fatal(err)
	}
	mutate(envelope)
	changed, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
		string(changed), p.tenant, p.actors[actor].id, command, key)
	t.Cleanup(func() {
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
			WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
			string(original), p.tenant, p.actors[actor].id, command, key)
	})
	got := replay()
	if got.Code < 400 || got.Header().Get("Idempotent-Replayed") == "true" {
		t.Errorf("contradictory stored receipt exposed success: status=%d replayed=%q", got.Code, got.Header().Get("Idempotent-Replayed"))
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code=$4 AND idempotency_key=$5`,
		string(original), p.tenant, p.actors[actor].id, command, key)
}

func legalHoldReviewChangeResponseID(t *testing.T, envelope map[string]any) {
	t.Helper()
	raw, ok := envelope["body"].(string)
	if !ok {
		t.Fatal("receipt lacks encoded response body")
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(decoded, &response); err != nil {
		t.Fatal(err)
	}
	response["id"] = uuid.NewString()
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	envelope["body"] = base64.StdEncoding.EncodeToString(encoded)
}

func TestLegalHoldAuthorityReviewReceiptBindingAndSession(t *testing.T) {
	p, _ := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Hold receipt A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Hold receipt B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "HOLD_RECEIPT_SEED_UPLOAD", []string{"document.upload"})
	objectID := documentAuthorityReviewCreate(t, p, "maker", a, "hold-receipt-object")
	grant, role := p.scopedConsumerActor("holdreceipt", a, b, "document.legal_hold.manage")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	placeKey, releaseKey := "hold-receipt-place", "hold-receipt-release"
	place := func() *httptest.ResponseRecorder { return legalHoldReviewPlace(p, "holdreceipt", objectID, placeKey) }
	firstPlace := place()
	if firstPlace.Code != http.StatusCreated {
		t.Fatalf("initial place status=%d", firstPlace.Code)
	}
	holdID, _ := documentAuthorityReviewJSON(t, firstPlace)["id"].(string)
	release := func() *httptest.ResponseRecorder {
		return legalHoldReviewRelease(p, "holdreceipt", holdID, firstPlace.Header().Get("ETag"), releaseKey)
	}
	firstRelease := release()
	if firstRelease.Code != http.StatusOK {
		t.Fatalf("initial release status=%d", firstRelease.Code)
	}
	before := legalHoldReviewEffectsOf(t, p, uuid.MustParse(holdID))
	legalHoldReviewReceiptEqual(t, "place after release", place(), firstPlace)
	legalHoldReviewReceiptEqual(t, "release after version transition", release(), firstRelease)
	for _, tc := range []struct {
		label, command, key string
		call                func() *httptest.ResponseRecorder
		first               *httptest.ResponseRecorder
	}{
		{"place", "legal_hold.place", placeKey, place, firstPlace},
		{"release", "legal_hold.release", releaseKey, release, firstRelease},
	} {
		var stored []byte
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
			WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
			p.tenant, p.actors["holdreceipt"].id, tc.command, tc.key).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		var envelope map[string]any
		if err := json.Unmarshal(stored, &envelope); err != nil {
			t.Fatal(err)
		}
		if _, introduced := envelope["legalHold"]; introduced {
			t.Errorf("%s fixture unexpectedly has private legal-hold metadata", tc.label)
		}
		legalHoldReviewReceiptEqual(t, "legacy retained-row "+tc.label, tc.call(), tc.first)
	}
	for _, tc := range []struct {
		label, command, key string
		call                func() *httptest.ResponseRecorder
	}{
		{"place", "legal_hold.place", placeKey, place},
		{"release", "legal_hold.release", releaseKey, release},
	} {
		t.Run(tc.label+" response binding", func(t *testing.T) {
			legalHoldReviewReceiptMutation(t, p, "holdreceipt", tc.command, tc.key,
				func(e map[string]any) { legalHoldReviewChangeResponseID(t, e) }, tc.call)
		})
	}
	for _, tc := range []struct {
		label string
		call  func() *httptest.ResponseRecorder
	}{
		{"place", place}, {"release", release},
	} {
		t.Run(tc.label+" revoked session", func(t *testing.T) {
			p.h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NULL`, p.actors["holdreceipt"].id, p.tenant)
			got := tc.call()
			if got.Code != http.StatusUnauthorized || got.Header().Get("Idempotent-Replayed") == "true" {
				t.Errorf("revoked session receipt status=%d want=401 replayed=%q", got.Code, got.Header().Get("Idempotent-Replayed"))
			}
			p.h.AdminExec(`UPDATE iam.session SET revoked_at=NULL WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NOT NULL`, p.actors["holdreceipt"].id, p.tenant)
		})
	}
	for _, tc := range []struct {
		label string
		call  func() *httptest.ResponseRecorder
		first *httptest.ResponseRecorder
	}{
		{"place", place, firstPlace}, {"release", release, firstRelease},
	} {
		legalHoldReviewReceiptEqual(t, "restored session "+tc.label, tc.call(), tc.first)
	}
	// A different app or tenant must not recover the provider receipt.
	for _, tc := range []struct {
		label, path, key string
		body             any
		first            *httptest.ResponseRecorder
		headers          map[string]string
	}{
		{"place backoffice", "/api/v1/legal-holds/", placeKey, map[string]any{"documentId": objectID, "reason": "Authority review reason"}, firstPlace, map[string]string{"X-Kapsora-App": "backoffice"}},
		{"place other tenant", "/api/v1/legal-holds/", placeKey, map[string]any{"documentId": objectID, "reason": "Authority review reason"}, firstPlace, map[string]string{"X-Kapsora-App": "provider", "X-Tenant-ID": p.other.String()}},
		{"release backoffice", "/api/v1/legal-holds/" + holdID + "/release", releaseKey, nil, firstRelease, map[string]string{"X-Kapsora-App": "backoffice", "If-Match": firstPlace.Header().Get("ETag")}},
		{"release other tenant", "/api/v1/legal-holds/" + holdID + "/release", releaseKey, nil, firstRelease, map[string]string{"X-Kapsora-App": "provider", "X-Tenant-ID": p.other.String(), "If-Match": firstPlace.Header().Get("ETag")}},
	} {
		tc.headers["Idempotency-Key"] = tc.key
		got := legalHoldReviewRaw(p, "holdreceipt", tc.path, tc.body, tc.headers)
		if got.Code < 400 || bytes.Equal(got.Body.Bytes(), tc.first.Body.Bytes()) || got.Header().Get("Idempotent-Replayed") == "true" {
			t.Errorf("%s recovered receipt: status=%d replayed=%q", tc.label, got.Code, got.Header().Get("Idempotent-Replayed"))
		}
	}
	// A stale route ID cannot borrow a release receipt even when the key matches.
	wrongRoute := legalHoldReviewRelease(p, "holdreceipt", uuid.NewString(), firstPlace.Header().Get("ETag"), releaseKey)
	if wrongRoute.Code < 400 || wrongRoute.Header().Get("Idempotent-Replayed") == "true" {
		t.Errorf("foreign route borrowed release receipt: status=%d", wrongRoute.Code)
	}
	if after := legalHoldReviewEffectsOf(t, p, uuid.MustParse(holdID)); after != before {
		t.Errorf("receipt probes changed effects: before=%+v after=%+v", before, after)
	}
	_ = grant
}

func legalHoldReviewBlockedReplay(t *testing.T, p *hf013nPilot, actor, command, key string,
	call func() *httptest.ResponseRecorder, revoke func()) *httptest.ResponseRecorder {
	t.Helper()
	lock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code=$3 AND idempotency_key=$4`,
		p.tenant, p.actors[actor].id, command, key); err != nil {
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
			t.Fatalf("%s replay escaped PostgreSQL lock: status=%d", command, early.Code)
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatalf("%s replay never reached PostgreSQL lock wait", command)
	}
	revoke()
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-blocked:
		return got
	case <-time.After(5 * time.Second):
		t.Fatalf("%s replay did not finish after lock release", command)
	}
	return nil
}

func TestLegalHoldAuthorityReviewBothReceiptsRefreshAfterLockWait(t *testing.T) {
	p, _ := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Hold wait A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Hold wait B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "HOLD_WAIT_SEED_UPLOAD", []string{"document.upload"})
	objectID := documentAuthorityReviewCreate(t, p, "maker", a, "hold-wait-object")
	grant, role := p.scopedConsumerActor("holdwait", a, b, "document.legal_hold.manage")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	placeKey, releaseKey := "hold-wait-place-key", "hold-wait-release-key"
	place := func() *httptest.ResponseRecorder { return legalHoldReviewPlace(p, "holdwait", objectID, placeKey) }
	firstPlace := place()
	if firstPlace.Code != http.StatusCreated {
		t.Fatalf("initial place status=%d", firstPlace.Code)
	}
	id, _ := documentAuthorityReviewJSON(t, firstPlace)["id"].(string)
	release := func() *httptest.ResponseRecorder {
		return legalHoldReviewRelease(p, "holdwait", id, firstPlace.Header().Get("ETag"), releaseKey)
	}
	firstRelease := release()
	if firstRelease.Code != http.StatusOK {
		t.Fatalf("initial release status=%d", firstRelease.Code)
	}
	before := legalHoldReviewEffectsOf(t, p, uuid.MustParse(id))
	for _, tc := range []struct {
		label, command, key string
		call                func() *httptest.ResponseRecorder
	}{
		{"place grant", "legal_hold.place", placeKey, place},
		{"release grant", "legal_hold.release", releaseKey, release},
	} {
		t.Run(tc.label, func(t *testing.T) {
			got := legalHoldReviewBlockedReplay(t, p, "holdwait", tc.command, tc.key, tc.call, func() {
				p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
			})
			if got.Code < 400 || got.Header().Get("Idempotent-Replayed") == "true" {
				t.Errorf("revoked %s escaped lock wait: status=%d replayed=%q", tc.command, got.Code, got.Header().Get("Idempotent-Replayed"))
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
		})
	}
	for _, tc := range []struct {
		label, command, key string
		call                func() *httptest.ResponseRecorder
	}{
		{"place session", "legal_hold.place", placeKey, place},
		{"release session", "legal_hold.release", releaseKey, release},
	} {
		t.Run(tc.label, func(t *testing.T) {
			got := legalHoldReviewBlockedReplay(t, p, "holdwait", tc.command, tc.key, tc.call, func() {
				p.h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NULL`, p.actors["holdwait"].id, p.tenant)
			})
			if got.Code != http.StatusUnauthorized || got.Header().Get("Idempotent-Replayed") == "true" {
				t.Errorf("revoked session %s escaped lock wait: status=%d replayed=%q", tc.command, got.Code, got.Header().Get("Idempotent-Replayed"))
			}
			p.h.AdminExec(`UPDATE iam.session SET revoked_at=NULL WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NOT NULL`, p.actors["holdwait"].id, p.tenant)
		})
	}
	legalHoldReviewReceiptEqual(t, "restored place after waits", place(), firstPlace)
	legalHoldReviewReceiptEqual(t, "restored release after waits", release(), firstRelease)
	if after := legalHoldReviewEffectsOf(t, p, uuid.MustParse(id)); after != before {
		t.Errorf("lock-wait replay changed effects: before=%+v after=%+v", before, after)
	}
}

func TestLegalHoldAuthorityReviewScopeAlternativesAndHiddenReleasedHold(t *testing.T) {
	p, _ := documentAuthorityReviewPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Hold scope A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Hold scope B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "HOLD_SCOPE_SEED_UPLOAD", []string{"document.upload"})
	p.grant(p.tenant, p.actors["maker"].member, "HOLD_SCOPE_SEED_MANAGE", []string{"document.legal_hold.manage"})
	objectA := documentAuthorityReviewCreate(t, p, "maker", a, "hold-scope-object-a")
	objectB := documentAuthorityReviewCreate(t, p, "maker", b, "hold-scope-object-b")
	status, tenantBody, _ := p.request("maker", http.MethodPost, "/api/v1/documents/", map[string]any{
		"originalFilename": "tenant.pdf", "contentType": "application/pdf", "byteSize": 6,
	}, map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "hold-scope-tenant-object"})
	if status != http.StatusCreated {
		t.Fatalf("tenant-owned object seed status=%d", status)
	}
	tenantObject := tenantBody["document"].(map[string]any)["id"].(string)
	grantA, role := p.scopedConsumerActor("holdscope", a, b, "document.legal_hold.manage")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, b)
	bad := p.grant(p.tenant, p.actors["holdscope"].member, "HOLD_SCOPE_UNSUPPORTED", []string{"document.legal_hold.manage"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PROGRAM',scope_id=$1 WHERE id=$2`, uuid.New(), bad)
	first := legalHoldReviewPlace(p, "holdscope", objectA, "hold-scope-valid-with-unsupported")
	if first.Code != http.StatusCreated {
		t.Fatalf("valid A plus unsupported provenance status=%d", first.Code)
	}
	id, _ := documentAuthorityReviewJSON(t, first)["id"].(string)
	released := legalHoldReviewRelease(p, "holdscope", id, first.Header().Get("ETag"), "hold-scope-release-a")
	if released.Code != http.StatusOK {
		t.Fatalf("valid A release status=%d", released.Code)
	}
	for _, tc := range []struct{ label, actor, app string }{
		{"ambiguous app", "holdscope", ""},
		{"member app", "holdscope", "member"},
		{"actorless", "", "provider"},
	} {
		got := legalHoldReviewRaw(p, tc.actor, "/api/v1/legal-holds/", map[string]any{"documentId": objectA, "reason": "Authority review reason"},
			map[string]string{"X-Kapsora-App": tc.app, "Idempotency-Key": "hold-scope-unsupported-" + tc.label})
		if got.Code < 400 {
			t.Errorf("%s acquired hold authority: status=%d", tc.label, got.Code)
		}
	}
	before := legalHoldReviewEffectsOf(t, p, uuid.MustParse(id))
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, uuid.Nil, grantA)
	zero := legalHoldReviewPlace(p, "holdscope", objectA, "hold-scope-zero-denied")
	if zero.Code < 400 {
		t.Errorf("zero organization provenance placed hold: status=%d", zero.Code)
	}
	var correctlyLabeled, mislabeled int
	for _, q := range []struct {
		dst        *int
		permission string
	}{
		{&correctlyLabeled, "document.legal_hold.manage"},
		{&mislabeled, "document.upload"},
	} {
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
			WHERE tenant_id=$1 AND actor_id=$2 AND action_code='authorization.denied'
			AND detail_json->>'permission'=$3`, p.tenant, p.actors["holdscope"].id, q.permission).Scan(q.dst); err != nil {
			t.Fatal(err)
		}
	}
	if correctlyLabeled == 0 || mislabeled != 0 {
		t.Errorf("legal-hold provenance denial audit labels: manage=%d upload=%d", correctlyLabeled, mislabeled)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, a, grantA)
	p.restoreScopedGrant(p.actors["holdscope"].member, role, a)
	tenantHold := legalHoldReviewPlace(p, "holdscope", tenantObject, "hold-scope-tenant-owned")
	if tenantHold.Code != http.StatusCreated {
		t.Errorf("valid organization denied tenant-owned object: status=%d", tenantHold.Code)
	}
	foreign := legalHoldReviewPlace(p, "holdscope", objectB, "hold-scope-foreign-object")
	if foreign.Code != http.StatusNotFound {
		t.Errorf("foreign organization placement status=%d want=404", foreign.Code)
	}
	unknown := legalHoldReviewPlace(p, "holdscope", uuid.NewString(), "hold-scope-unknown-object")
	if unknown.Code != http.StatusNotFound {
		t.Errorf("unknown object placement status=%d want=404", unknown.Code)
	}
	seedB := legalHoldReviewRaw(p, "maker", "/api/v1/legal-holds/", map[string]any{"documentId": objectB, "reason": "Authority review reason"},
		map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "hold-scope-seed-b"})
	if seedB.Code != http.StatusCreated {
		t.Fatalf("B hold seed status=%d", seedB.Code)
	}
	idB, _ := documentAuthorityReviewJSON(t, seedB)["id"].(string)
	seedBRelease := legalHoldReviewRaw(p, "maker", "/api/v1/legal-holds/"+idB+"/release", nil,
		map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "hold-scope-seed-b-release", "If-Match": seedB.Header().Get("ETag")})
	if seedBRelease.Code != http.StatusOK {
		t.Fatalf("B hold release seed status=%d", seedBRelease.Code)
	}
	hidden := legalHoldReviewRelease(p, "holdscope", idB, "\"1\"", "hold-scope-hidden-released")
	missing := legalHoldReviewRelease(p, "holdscope", uuid.NewString(), "\"1\"", "hold-scope-missing-release")
	if hidden.Code != http.StatusNotFound || missing.Code != http.StatusNotFound ||
		bytes.Contains(hidden.Body.Bytes(), []byte("ETAG_MISMATCH")) ||
		bytes.Contains(hidden.Body.Bytes(), []byte("LEGAL_HOLD_ALREADY_RELEASED")) {
		t.Errorf("released out-of-scope hold disclosed status or version: hidden=%d missing=%d", hidden.Code, missing.Code)
	}
	if after := legalHoldReviewEffectsOf(t, p, uuid.MustParse(id)); after.holds != before.holds || after.version != before.version || after.released != before.released {
		t.Errorf("scope probes changed A hold: before=%+v after=%+v", before, after)
	}
}
