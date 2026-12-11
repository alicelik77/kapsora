package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/crypto/localkey"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

func memberDocumentReviewPerson(t *testing.T, p *hf013nPilot, actor string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	person := memberDocumentReviewNewPerson(t, p)
	return person, memberDocumentReviewGrantExisting(t, p, actor, person)
}

func memberDocumentReviewNewPerson(t *testing.T, p *hf013nPilot) uuid.UUID {
	t.Helper()
	var person uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO party.person
		(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Document','Member','document member') RETURNING id`, p.tenant).Scan(&person); err != nil {
		t.Fatal(err)
	}
	return person
}

func memberDocumentReviewGrantExisting(t *testing.T, p *hf013nPilot, actor string, person uuid.UUID) uuid.UUID {
	t.Helper()
	var grant uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.access_grant
		(tenant_id,tenant_membership_id,role_id,scope_type,scope_id)
		SELECT $1,$2,id,'PERSON',$3 FROM iam.role WHERE tenant_id=$1 AND code='MEMBER' RETURNING id`,
		p.tenant, p.actors[actor].member, person).Scan(&grant); err != nil {
		t.Fatal(err)
	}
	return grant
}

func memberDocumentReviewReserve(t *testing.T, p *hf013nPilot, actor, key string) string {
	t.Helper()
	status, body, _ := p.request(actor, http.MethodPost, "/api/v1/documents/",
		map[string]any{"originalFilename": "private.pdf", "contentType": "application/pdf", "byteSize": 6,
			"classification": "PERSONAL"},
		map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": key})
	if status != http.StatusCreated {
		t.Fatalf("%s reserve: status=%d body=%v", actor, status, body)
	}
	doc, ok := body["document"].(map[string]any)
	if !ok {
		t.Fatalf("%s reserve omitted document: %v", actor, body)
	}
	id, ok := doc["id"].(string)
	if !ok {
		t.Fatalf("%s reserve omitted ID: %v", actor, doc)
	}
	return id
}

type memberDocumentReviewEffects struct {
	objects, versions, links, outbox, successAudits int
	rowVersion                                      int64
}

func memberDocumentReviewSnapshot(t *testing.T, p *hf013nPilot, id uuid.UUID) memberDocumentReviewEffects {
	t.Helper()
	var got memberDocumentReviewEffects
	for _, item := range []struct {
		query string
		count *int
	}{
		{`SELECT count(*) FROM document.object WHERE tenant_id=$1`, &got.objects},
		{`SELECT count(*) FROM document.version WHERE tenant_id=$1`, &got.versions},
		{`SELECT count(*) FROM document.link WHERE tenant_id=$1`, &got.links},
		{`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`, &got.outbox},
		{`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND outcome='SUCCESS' AND action_code LIKE 'document.%'`, &got.successAudits},
	} {
		if err := p.h.Admin.QueryRow(context.Background(), item.query, p.tenant).Scan(item.count); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM document.object
		WHERE tenant_id=$1 AND id=$2`, p.tenant, id).Scan(&got.rowVersion); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestMemberDocumentOwnershipReviewForeignPendingObject(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	personA, _ := memberDocumentReviewPerson(t, p, "reader")
	personB, _ := memberDocumentReviewPerson(t, p, "ungranted")
	if personA == personB {
		t.Fatal("fixture persons must be distinct")
	}
	idA := memberDocumentReviewReserve(t, p, "reader", "member-document-review-a")
	idB := memberDocumentReviewReserve(t, p, "ungranted", "member-document-review-b")
	provider := p.h.CreateTenantOrganization(p.tenant, "Member upload provider", "PROVIDER")
	var invalidCodes []any
	for _, owner := range []uuid.UUID{provider, uuid.New()} {
		before := memberDocumentReviewSnapshot(t, p, uuid.MustParse(idA))
		beforeSign := store.presignPut
		status, denied, _ := p.request("reader", http.MethodPost, "/api/v1/documents/",
			map[string]any{"originalFilename": "claimed.pdf", "contentType": "application/pdf",
				"byteSize": 6, "classification": "PERSONAL", "ownerOrganizationId": owner.String()},
			map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "member-document-owner-org-" + uuid.NewString()})
		if status != http.StatusUnprocessableEntity || store.presignPut != beforeSign {
			t.Fatalf("member selected organization %s: status=%d body=%v signs=%d",
				owner, status, denied, store.presignPut-beforeSign)
		}
		invalidCodes = append(invalidCodes, denied["code"])
		if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(idA)); after != before {
			t.Fatalf("member owner-organization request mutated object: before=%+v after=%+v", before, after)
		}
	}
	if invalidCodes[0] != invalidCodes[1] {
		t.Fatalf("member owner-organization validation probed existence: codes=%v", invalidCodes)
	}
	member := map[string]string{"X-Kapsora-App": "member"}
	if status, body, _ := p.request("reader", http.MethodGet, "/api/v1/documents/"+idA, nil, member); status != http.StatusOK || body["id"] != idA {
		t.Fatalf("A cannot read own pending document: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("reader", http.MethodGet, "/api/v1/documents/"+idB, nil, member); status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
		t.Fatalf("A read B's pending document: status=%d body=%v", status, body)
	}
	beforeSign := store.presignGet
	status, body, _ := p.request("reader", http.MethodPost, "/api/v1/documents/"+idB+"/download", nil, member)
	assertDocumentDownloadRefused(t, "A downloaded B's document", store, beforeSign, status, body, http.StatusNotFound)
	assertDocumentBytesRefused(t, "A streamed B's document", p, "reader", idB, member, nil, http.StatusNotFound)
	if t.Failed() {
		t.FailNow()
	}
	if status, body, _ := p.request("reader", http.MethodPost, "/api/v1/documents/"+idB+"/complete",
		map[string]any{"sha256": "e7a1ab2253a8b7df4e69e741c12518ce1043a5198df8b90275bda58ba7c6a5a0", "byteSize": 6},
		map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "member-document-review-foreign-complete"}); status != http.StatusNotFound {
		t.Fatalf("A completed B's document: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("reader", http.MethodPost, "/api/v1/documents/"+idB+"/links",
		map[string]any{"aggregateType": "SERVICE_REQUEST", "aggregateId": uuid.NewString(), "documentTypeCode": "RECEIPT"},
		map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "member-document-review-foreign-link"}); status != http.StatusNotFound {
		t.Fatalf("A linked B's document: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("reader", http.MethodGet, "/api/v1/documents/?limit=10", nil, member); status != http.StatusOK {
		t.Fatalf("A list: status=%d body=%v", status, body)
	} else {
		items, ok := body["items"].([]any)
		if !ok {
			t.Fatalf("A list omitted items: %v", body)
		}
		seenOwn := false
		for _, raw := range items {
			id := raw.(map[string]any)["id"]
			if id == idB {
				t.Fatalf("A list disclosed B's document: %v", body)
			}
			if id == idA {
				seenOwn = true
			}
		}
		if !seenOwn {
			t.Fatalf("A list omitted own document: %v", body)
		}
	}
}

func TestMemberDocumentOwnershipReviewCreateReceiptBindsStoredPerson(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	personA, grant := memberDocumentReviewPerson(t, p, "reader")
	personB := memberDocumentReviewNewPerson(t, p)
	key := "member-document-receipt-" + uuid.NewString()
	createBody := map[string]any{"originalFilename": "private.pdf", "contentType": "application/pdf",
		"byteSize": 6, "classification": "PERSONAL"}
	create := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "reader", http.MethodPost, "/api/v1/documents/", createBody,
			map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": key})
	}
	first := create()
	if first.Code != http.StatusCreated {
		t.Fatalf("member create: status=%d body=%s", first.Code, first.Body.String())
	}
	id := documentAuthorityReviewJSON(t, first)["document"].(map[string]any)["id"].(string)
	beforeEffects := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id))
	var storedOwner uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT owner_person_id FROM document.object
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id)).Scan(&storedOwner); err != nil {
		t.Fatal(err)
	}
	if storedOwner != personA {
		t.Fatalf("stored owner=%s want=%s", storedOwner, personA)
	}
	var original []byte
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.upload_create' AND idempotency_key=$3`,
		p.tenant, p.actors["reader"].id, key).Scan(&original); err != nil {
		t.Fatal(err)
	}
	assertDenied := func(label string) {
		t.Helper()
		before := store.presignPut
		got := create()
		if got.Code != http.StatusForbidden && got.Code != http.StatusNotFound {
			t.Fatalf("%s receipt status=%d body=%s", label, got.Code, got.Body.String())
		}
		if got.Header().Get("Idempotent-Replayed") == "true" || bytes.Equal(got.Body.Bytes(), first.Body.Bytes()) || store.presignPut != before {
			t.Fatalf("%s receipt disclosed success or signed PUT: status=%d signs=%d body=%s",
				label, got.Code, store.presignPut-before, got.Body.String())
		}
		if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != beforeEffects {
			t.Fatalf("%s receipt changed business effects: before=%+v after=%+v", label, beforeEffects, after)
		}
	}
	assertExact := func(label string) {
		t.Helper()
		before := store.presignPut
		got := create()
		if got.Code != first.Code || !bytes.Equal(got.Body.Bytes(), first.Body.Bytes()) ||
			got.Header().Get("Idempotent-Replayed") != "true" ||
			got.Header().Get("Content-Type") != first.Header().Get("Content-Type") ||
			got.Header().Get("Cache-Control") != first.Header().Get("Cache-Control") ||
			store.presignPut != before {
			t.Fatalf("%s receipt changed: status=%d signs=%d body=%s", label, got.Code,
				store.presignPut-before, got.Body.String())
		}
		if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != beforeEffects {
			t.Fatalf("%s receipt changed business effects: before=%+v after=%+v", label, beforeEffects, after)
		}
	}
	assertExact("unchanged")
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, personB, grant)
	assertDenied("rebound person")
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, personA, grant)
	assertExact("restored person")
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	assertDenied("expired grant")
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
	assertExact("restored grant")
	p.h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp()
		WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NULL`, p.actors["reader"].id, p.tenant)
	beforeSign := store.presignPut
	revoked := create()
	if revoked.Code != http.StatusUnauthorized || revoked.Header().Get("Idempotent-Replayed") == "true" ||
		store.presignPut != beforeSign {
		t.Fatalf("revoked session recovered create receipt: status=%d signs=%d body=%s",
			revoked.Code, store.presignPut-beforeSign, revoked.Body.String())
	}
	if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != beforeEffects {
		t.Fatalf("revoked session changed effects: before=%+v after=%+v", beforeEffects, after)
	}
	p.h.AdminExec(`UPDATE iam.session SET revoked_at=NULL
		WHERE actor_id=$1 AND active_tenant_id=$2 AND revoked_at IS NOT NULL`, p.actors["reader"].id, p.tenant)
	assertExact("restored session")
	mutate := func(label string, edit func(map[string]any)) {
		t.Helper()
		var envelope map[string]any
		if err := json.Unmarshal(original, &envelope); err != nil {
			t.Fatal(err)
		}
		edit(envelope)
		encoded, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
			WHERE tenant_id=$2 AND actor_id=$3 AND command_code='document.upload_create' AND idempotency_key=$4`,
			string(encoded), p.tenant, p.actors["reader"].id, key)
		assertDenied(label)
		p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
			WHERE tenant_id=$2 AND actor_id=$3 AND command_code='document.upload_create' AND idempotency_key=$4`,
			string(original), p.tenant, p.actors["reader"].id, key)
	}
	mutate("missing proof", func(e map[string]any) { delete(e, "document") })
	mutate("wrong stored person proof", func(e map[string]any) {
		e["document"].(map[string]any)["ownerPersonId"] = personB.String()
	})
	mutate("forged response ID", func(e map[string]any) {
		raw, err := base64.StdEncoding.DecodeString(e["body"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		body["document"].(map[string]any)["id"] = uuid.NewString()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		e["body"] = base64.StdEncoding.EncodeToString(encoded)
	})
	mutate("foreign canonical in response", func(e map[string]any) {
		raw, err := base64.StdEncoding.DecodeString(e["body"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		body["document"].(map[string]any)["duplicateOfDocumentId"] = uuid.NewString()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		e["body"] = base64.StdEncoding.EncodeToString(encoded)
	})
	assertExact("restored payload")
}

func TestMemberDocumentOwnershipReviewCreateReceiptRefreshesAfterLockWait(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	_, grant := memberDocumentReviewPerson(t, p, "reader")
	key := "member-document-lock-" + uuid.NewString()
	body := map[string]any{"originalFilename": "wait.pdf", "contentType": "application/pdf",
		"byteSize": 6, "classification": "PERSONAL"}
	request := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "reader", http.MethodPost, "/api/v1/documents/", body,
			map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": key})
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", first.Code, first.Body.String())
	}
	id := uuid.MustParse(documentAuthorityReviewJSON(t, first)["document"].(map[string]any)["id"].(string))
	beforeEffects := memberDocumentReviewSnapshot(t, p, id)
	beforeSign := store.presignPut
	lock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	var blockerPID int
	if err := lock.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&blockerPID); err != nil {
		t.Fatal(err)
	}
	result, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.upload_create' AND idempotency_key=$3`,
		p.tenant, p.actors["reader"].id, key)
	if err != nil || result.RowsAffected() != 1 {
		t.Fatalf("lock receipt rows=%d err=%v", result.RowsAffected(), err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- request() }()
	waiting := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT EXISTS(
			SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>$1
			AND $1=ANY(pg_blocking_pids(pid)))`, blockerPID).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case early := <-done:
			t.Fatalf("replay escaped lock: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("member receipt never waited on PostgreSQL lock")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case after := <-done:
		if after.Code != http.StatusForbidden && after.Code != http.StatusNotFound {
			t.Fatalf("revoked receipt after lock: status=%d body=%s", after.Code, after.Body.String())
		}
		if after.Header().Get("Idempotent-Replayed") == "true" || store.presignPut != beforeSign {
			t.Fatalf("revoked receipt replayed/signed after lock: status=%d signs=%d", after.Code, store.presignPut-beforeSign)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receipt did not finish after lock release")
	}
	if after := memberDocumentReviewSnapshot(t, p, id); after != beforeEffects {
		t.Fatalf("revoked lock-wait receipt changed effects: before=%+v after=%+v", beforeEffects, after)
	}
}

func TestMemberDocumentOwnershipReviewCompleteReceiptBindsStoredPerson(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	personA, grant := memberDocumentReviewPerson(t, p, "reader")
	personB := memberDocumentReviewNewPerson(t, p)
	id := memberDocumentReviewReserve(t, p, "reader", "member-document-complete-create")
	var key string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id)).Scan(&key); err != nil {
		t.Fatal(err)
	}
	store.Put("quarantine", key, []byte("review"))
	digest := sha256.Sum256([]byte("review"))
	body := map[string]any{"sha256": hex.EncodeToString(digest[:]), "byteSize": 6}
	complete := func() *httptest.ResponseRecorder {
		return documentAuthorityReviewRaw(p, "reader", http.MethodPost,
			"/api/v1/documents/"+id+"/complete", body,
			map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "member-document-complete-receipt"})
	}
	first := complete()
	if first.Code != http.StatusOK {
		t.Fatalf("complete status=%d body=%s", first.Code, first.Body.String())
	}
	before := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id))
	if replay := complete(); replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("complete receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	deny := func(label string) {
		t.Helper()
		beforeProbe := store.exists
		got := complete()
		if got.Code != http.StatusForbidden && got.Code != http.StatusNotFound {
			t.Fatalf("%s complete receipt status=%d body=%s", label, got.Code, got.Body.String())
		}
		if got.Header().Get("Idempotent-Replayed") == "true" || store.exists != beforeProbe {
			t.Fatalf("%s complete receipt replayed/probed storage: status=%d probes=%d", label, got.Code, store.exists-beforeProbe)
		}
		if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != before {
			t.Fatalf("%s complete receipt changed effects: before=%+v after=%+v", label, before, after)
		}
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, personB, grant)
	deny("rebound person")
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, personA, grant)
	var original []byte
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.upload_complete'
		AND idempotency_key='member-document-complete-receipt'`, p.tenant, p.actors["reader"].id).Scan(&original); err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(original, &envelope); err != nil {
		t.Fatal(err)
	}
	envelope["document"].(map[string]any)["ownerPersonId"] = personB.String()
	forged, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code='document.upload_complete'
		AND idempotency_key='member-document-complete-receipt'`, string(forged), p.tenant, p.actors["reader"].id)
	deny("forged person proof")
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code='document.upload_complete'
		AND idempotency_key='member-document-complete-receipt'`, string(original), p.tenant, p.actors["reader"].id)
	if replay := complete(); replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored complete receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != before {
		t.Fatalf("complete replays changed effects: before=%+v after=%+v", before, after)
	}
}

func TestMemberDocumentOwnershipReviewListPagesBeforeProjection(t *testing.T) {
	p, _ := documentAuthorityReviewPilot(t)
	memberDocumentReviewPerson(t, p, "reader")
	memberDocumentReviewPerson(t, p, "ungranted")
	wanted := map[string]bool{}
	for i := 0; i < 4; i++ {
		wanted[memberDocumentReviewReserve(t, p, "reader", "member-document-page-a-"+uuid.NewString())] = false
		memberDocumentReviewReserve(t, p, "ungranted", "member-document-page-b-"+uuid.NewString())
	}
	// Equal timestamps exercise the (created_at,id) keyset tie break while
	// foreign rows sit between the member's visible rows.
	p.h.AdminExec(`UPDATE document.object SET created_at='2026-01-01 00:00:00+00'
		WHERE tenant_id=$1`, p.tenant)
	cursor := ""
	for page := 0; page < 5; page++ {
		path := "/api/v1/documents/?limit=1"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		status, body, _ := p.request("reader", http.MethodGet, path, nil,
			map[string]string{"X-Kapsora-App": "member"})
		if status != http.StatusOK {
			t.Fatalf("page %d status=%d body=%v", page, status, body)
		}
		items, ok := body["items"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("page %d underfilled despite visible rows: %v", page, body)
		}
		id := items[0].(map[string]any)["id"].(string)
		seen, expected := wanted[id]
		if !expected || seen {
			t.Fatalf("page %d foreign/duplicate document %s: %v", page, id, body)
		}
		wanted[id] = true
		next, _ := body["nextCursor"].(string)
		if page < 3 && (next == "" || next == cursor) {
			t.Fatalf("page %d cursor stopped before remaining owned rows: %v", page, body)
		}
		if page == 3 {
			if next != "" {
				t.Fatalf("page 4 has foreign-only continuation: %v", body)
			}
			break
		}
		cursor = next
	}
	for id, seen := range wanted {
		if !seen {
			t.Fatalf("owned document %s absent from pages", id)
		}
	}
}

func TestMemberDocumentOwnershipReviewObjectStateAndUnboundMatrix(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	personA, grant := memberDocumentReviewPerson(t, p, "reader")
	personB, _ := memberDocumentReviewPerson(t, p, "ungranted")
	org := p.h.CreateTenantOrganization(p.tenant, "Document owner provider", "PROVIDER")
	insert := func(tenant uuid.UUID, person, organization *uuid.UUID, state string, purged bool) string {
		t.Helper()
		var id uuid.UUID
		var purgedAt any
		if purged {
			purgedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
			(tenant_id,owner_person_id,owner_tenant_organization_id,object_key,
			 original_filename,content_type,scan_status,byte_size,sha256,bucket,purged_at)
			VALUES($1,$2,$3,$4,'private.pdf','application/pdf',$5,
			 CASE WHEN $5 IN ('CLEAN','INFECTED') THEN 6 ELSE NULL END,
			 CASE WHEN $5 IN ('CLEAN','INFECTED') THEN sha256($4::text::bytea) ELSE NULL END,
			 CASE WHEN $5='CLEAN' THEN 'secure' ELSE 'quarantine' END,$6) RETURNING id`,
			tenant, person, organization, "member-review/"+uuid.NewString(), state, purgedAt).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id.String()
	}
	owned := []string{}
	for _, state := range []string{"PENDING", "SCANNING", "CLEAN", "FAILED", "INFECTED"} {
		owned = append(owned, insert(p.tenant, &personA, nil, state, false))
	}
	owned = append(owned, insert(p.tenant, &personA, nil, "CLEAN", true))
	foreign := []string{
		insert(p.tenant, &personB, nil, "PENDING", false),
		insert(p.tenant, nil, nil, "PENDING", false),
		insert(p.tenant, nil, &org, "PENDING", false),
		insert(p.other, nil, nil, "PENDING", false),
	}
	member := map[string]string{"X-Kapsora-App": "member"}
	for _, id := range owned {
		status, body, _ := p.request("reader", http.MethodGet, "/api/v1/documents/"+id, nil, member)
		if status != http.StatusOK || body["id"] != id {
			t.Fatalf("owned state %s hidden: status=%d body=%v", id, status, body)
		}
	}
	for _, id := range foreign {
		status, body, _ := p.request("reader", http.MethodGet, "/api/v1/documents/"+id, nil, member)
		if status != http.StatusNotFound || body["code"] != "DOCUMENT_NOT_FOUND" {
			t.Fatalf("foreign/unbound document %s exposed: status=%d body=%v", id, status, body)
		}
		beforeSign, beforeProbe := store.presignGet, store.exists
		status, body, _ = p.request("reader", http.MethodPost, "/api/v1/documents/"+id+"/download", nil, member)
		assertDocumentDownloadRefused(t, "foreign/unbound download "+id, store, beforeSign, status, body, http.StatusNotFound)
		assertDocumentBytesRefused(t, "foreign/unbound byte route "+id, p, "reader", id, member, nil, http.StatusNotFound)
		if t.Failed() {
			t.FailNow()
		}
		status, body, _ = p.request("reader", http.MethodPost, "/api/v1/documents/"+id+"/complete",
			map[string]any{"sha256": "e7a1ab2253a8b7df4e69e741c12518ce1043a5198df8b90275bda58ba7c6a5a0", "byteSize": 6},
			map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "member-document-matrix-complete-" + uuid.NewString()})
		if status != http.StatusNotFound || store.exists != beforeProbe {
			t.Fatalf("foreign/unbound complete %s exposed: status=%d body=%v probes=%d", id, status, body, store.exists-beforeProbe)
		}
		status, body, _ = p.request("reader", http.MethodDelete,
			"/api/v1/documents/"+id+"/links/"+uuid.NewString(), nil, member)
		if status != http.StatusNotFound {
			t.Fatalf("foreign/unbound unlink %s exposed: status=%d body=%v", id, status, body)
		}
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	if status, body, _ := p.request("reader", http.MethodGet, "/api/v1/documents/"+owned[0], nil, member); status != http.StatusForbidden || body["code"] != "PERMISSION_DENIED" {
		t.Fatalf("expired member read provenance: status=%d body=%v", status, body)
	}
}

func TestMemberDocumentOwnershipReviewForeignDigestCannotSelectLogicalObject(t *testing.T) {
	p, store := documentAuthorityReviewPilot(t)
	personA, _ := memberDocumentReviewPerson(t, p, "reader")
	personB, _ := memberDocumentReviewPerson(t, p, "ungranted")
	secretName := "b-secret-receipt.pdf"
	status, foreign, _ := p.request("ungranted", http.MethodPost, "/api/v1/documents/",
		map[string]any{"originalFilename": secretName, "contentType": "application/pdf",
			"byteSize": 6, "classification": "PERSONAL"},
		map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "member-digest-foreign"})
	if status != http.StatusCreated {
		t.Fatalf("B reserve: status=%d body=%v", status, foreign)
	}
	foreignID := foreign["document"].(map[string]any)["id"].(string)
	digest := sha256.Sum256([]byte("review"))
	p.h.AdminExec(`UPDATE document.object SET scan_status='CLEAN',bucket='secure',byte_size=6,
		sha256=$1 WHERE tenant_id=$2 AND id=$3`, digest[:], p.tenant, uuid.MustParse(foreignID))
	beforeSign := store.presignPut
	claim := map[string]any{"originalFilename": "a-own-receipt.pdf", "contentType": "application/pdf",
		"byteSize": 6, "classification": "PERSONAL", "sha256": hex.EncodeToString(digest[:])}
	status, created, _ := p.request("reader", http.MethodPost, "/api/v1/documents/", claim,
		map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": "member-digest-known-foreign"})
	if status != http.StatusCreated {
		t.Fatalf("A foreign-digest claim: status=%d body=%v", status, created)
	}
	doc := created["document"].(map[string]any)
	id := doc["id"].(string)
	if id == foreignID || doc["originalFilename"] != "a-own-receipt.pdf" || created["upload"] == nil ||
		doc["duplicateOfDocumentId"] != nil || store.presignPut != beforeSign+1 ||
		strings.Contains(created["upload"].(map[string]any)["url"].(string), foreignID) {
		t.Fatalf("A's digest claim selected B logical object/URL: status=%d body=%v signs=%d",
			status, created, store.presignPut-beforeSign)
	}
	var owner uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT owner_person_id FROM document.object
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id)).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if owner != personA {
		t.Fatalf("A digest miss stored owner=%s want=%s", owner, personA)
	}
	var bOwner uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT owner_person_id FROM document.object
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(foreignID)).Scan(&bOwner); err != nil {
		t.Fatal(err)
	}
	if bOwner != personB {
		t.Fatalf("B canonical owner changed=%s want=%s", bOwner, personB)
	}
	status, hidden, _ := p.request("reader", http.MethodGet, "/api/v1/documents/"+foreignID, nil,
		map[string]string{"X-Kapsora-App": "member"})
	if status != http.StatusNotFound || hidden["code"] != "DOCUMENT_NOT_FOUND" {
		t.Fatalf("A reached B logical row after digest miss: status=%d body=%v", status, hidden)
	}
}

func TestMemberDocumentOwnershipReviewReimbursementAppAnyReceiptOwner(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) })
	cursors, err := httpx.NewCursorCodec([]byte("member-document-reimbursement-review-key"))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := localkey.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Settlements: billingpg.NewSettlementRepository(),
		WorkItems: billingpg.NewWorkItems(p.logger), Cipher: keys,
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, billing: billing, limiter: ratelimit.NewPostgres(p.h.App)})
	memberDocumentReviewGrantExisting(t, p, "reader", seed.person)
	personB := memberDocumentReviewNewPerson(t, p)
	request := memberDocumentReviewRequest(t, p, seed, seed.person)
	var definition, version uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT id FROM catalog.service_definition
		WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant).Scan(&definition); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO service.service_request_version
		(tenant_id,service_request_id,version_no,status)
		VALUES($1,$2,1,'DRAFT') RETURNING id`,
		p.tenant, request).Scan(&version); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO service.service_request_item
		(tenant_id,service_request_version_id,line_no,service_definition_id,requested_quantity,unit_type)
		VALUES($1,$2,1,$3,1,'MONEY')`, p.tenant, version, definition)
	p.h.AdminExec(`UPDATE service.service_request_version SET status='SUBMITTED',snapshot_json='{}'::jsonb,
		submitted_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2`, p.tenant, version)
	p.h.AdminExec(`UPDATE service.service_request SET status='SUBMITTED',submitted_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, p.tenant, request)
	receipt := func(owner *uuid.UUID) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
			(tenant_id,owner_person_id,object_key,original_filename,content_type,
			 byte_size,sha256,bucket,scan_status,uploaded_at)
			VALUES($1,$2,$3,'receipt.pdf','application/pdf',6,sha256($3::text::bytea),
			 'secure','CLEAN',clock_timestamp()) RETURNING id`,
			p.tenant, owner, "member-reimburse/"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	foreignID := receipt(&personB)
	legacyID := receipt(nil)
	ownID := receipt(&seed.person)
	snapshot := func() [5]int {
		t.Helper()
		var out [5]int
		for i, query := range []string{
			`SELECT count(*) FROM billing.reimbursement WHERE tenant_id=$1`,
			`SELECT count(*) FROM claim.claim WHERE tenant_id=$1`,
			`SELECT count(*) FROM benefit.entitlement_ledger WHERE tenant_id=$1`,
			`SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1`,
			`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND outcome='SUCCESS' AND action_code='reimbursement.create'`,
		} {
			if err := p.h.Admin.QueryRow(context.Background(), query, p.tenant).Scan(&out[i]); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	body := func(document uuid.UUID) map[string]any {
		return map[string]any{"serviceRequestId": request.String(), "receiptDocumentId": document.String(),
			"requestedAmount": "7", "currencyCode": "TRY", "bankAccount": "TR330006100519786457841326"}
	}
	for _, tc := range []struct {
		label, app string
		id         uuid.UUID
	}{
		{"member foreign", "member", foreignID},
		{"app-any foreign", "", foreignID},
		{"member legacy", "member", legacyID},
		{"app-any legacy", "", legacyID},
	} {
		before := snapshot()
		status, problem, _ := p.request("reader", http.MethodPost, "/api/v1/reimbursements/", body(tc.id),
			map[string]string{"X-Kapsora-App": tc.app, "Idempotency-Key": "member-reimburse-deny-" + uuid.NewString()})
		if status != http.StatusUnprocessableEntity || problem["code"] != "REIMBURSEMENT_RECEIPT_UNUSABLE" {
			t.Fatalf("%s status=%d body=%v", tc.label, status, problem)
		}
		if after := snapshot(); after != before {
			t.Fatalf("%s changed business effects: before=%v after=%v", tc.label, before, after)
		}
	}
	before := snapshot()
	status, created, _ := p.request("reader", http.MethodPost, "/api/v1/reimbursements/", body(ownID),
		map[string]string{"X-Kapsora-App": "", "Idempotency-Key": "member-reimburse-own-" + uuid.NewString()})
	if status != http.StatusCreated || created["personId"] != seed.person.String() {
		t.Fatalf("own receipt AppAny status=%d body=%v", status, created)
	}
	if after := snapshot(); after[0] != before[0]+1 {
		t.Fatalf("own receipt AppAny did not create reimbursement: before=%v after=%v", before, after)
	}
}

func memberDocumentReviewRequest(t *testing.T, p *hf013nPilot, seed *hf013nAdmissionSeed, person uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO service.service_request
		(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
		 provider_tenant_organization_id,service_date,channel,status)
		VALUES($1,$2,'REIMBURSEMENT',$3,$4,$5,$6,'2026-03-09','MEMBER_PORTAL','DRAFT') RETURNING id`,
		p.tenant, "SR-"+uuid.NewString()[:12], person, seed.program, seed.enrollment, seed.provider).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMemberDocumentOwnershipReviewLinkTargetAndProjection(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) })
	store := documentAuthorityReviewWire(t, p)
	memberGrant := memberDocumentReviewGrantExisting(t, p, "reader", seed.person)
	otherPerson, _ := memberDocumentReviewPerson(t, p, "ungranted")
	ownRequest := memberDocumentReviewRequest(t, p, seed, seed.person)
	foreignRequest := memberDocumentReviewRequest(t, p, seed, otherPerson)
	id := memberDocumentReviewReserve(t, p, "reader", "member-document-link-source")
	body := func(target uuid.UUID) map[string]any {
		return map[string]any{"aggregateType": "SERVICE_REQUEST", "aggregateId": target.String(),
			"documentTypeCode": "RECEIPT"}
	}
	link := func(target uuid.UUID, key string, data map[string]any) *httptest.ResponseRecorder {
		if data == nil {
			data = body(target)
		}
		return documentAuthorityReviewRaw(p, "reader", http.MethodPost, "/api/v1/documents/"+id+"/links", data,
			map[string]string{"X-Kapsora-App": "member", "Idempotency-Key": key})
	}
	first := link(ownRequest, "member-document-link-own", nil)
	if first.Code != http.StatusCreated {
		t.Fatalf("own link status=%d body=%s", first.Code, first.Body.String())
	}
	linkID := documentAuthorityReviewJSON(t, first)["id"].(string)
	if replay := link(ownRequest, "member-document-link-own", nil); replay.Code != first.Code ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) || replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("own link receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	beforeRebound := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id))
	reboundPerson := memberDocumentReviewNewPerson(t, p)
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, reboundPerson, memberGrant)
	rebound := link(ownRequest, "member-document-link-own", nil)
	if rebound.Code != http.StatusForbidden && rebound.Code != http.StatusNotFound {
		t.Fatalf("rebound person recovered own-request link receipt: status=%d body=%s", rebound.Code, rebound.Body.String())
	}
	if rebound.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatal("rebound person replayed old link receipt")
	}
	if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != beforeRebound {
		t.Fatalf("rebound link receipt changed effects: before=%+v after=%+v", beforeRebound, after)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, seed.person, memberGrant)
	if replay := link(ownRequest, "member-document-link-own", nil); replay.Code != first.Code ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) || replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored link receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	p.h.AdminExec(`UPDATE service.service_request SET person_id=$1 WHERE tenant_id=$2 AND id=$3`,
		otherPerson, p.tenant, ownRequest)
	retargeted := link(ownRequest, "member-document-link-own", nil)
	if retargeted.Code != http.StatusForbidden && retargeted.Code != http.StatusNotFound {
		t.Fatalf("foreign retargeted request recovered link receipt: status=%d body=%s", retargeted.Code, retargeted.Body.String())
	}
	if retargeted.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatal("retargeted foreign request replayed old link receipt")
	}
	if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != beforeRebound {
		t.Fatalf("retargeted link receipt changed effects: before=%+v after=%+v", beforeRebound, after)
	}
	p.h.AdminExec(`UPDATE service.service_request SET person_id=$1 WHERE tenant_id=$2 AND id=$3`,
		seed.person, p.tenant, ownRequest)
	if replay := link(ownRequest, "member-document-link-own", nil); replay.Code != first.Code ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) || replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored request target receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	var originalReceipt []byte
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.link_create'
		AND idempotency_key='member-document-link-own'`, p.tenant, p.actors["reader"].id).Scan(&originalReceipt); err != nil {
		t.Fatal(err)
	}
	var forgedEnvelope map[string]any
	if err := json.Unmarshal(originalReceipt, &forgedEnvelope); err != nil {
		t.Fatal(err)
	}
	forgedEnvelope["document"].(map[string]any)["aggregateId"] = foreignRequest.String()
	rawBody, err := base64.StdEncoding.DecodeString(forgedEnvelope["body"].(string))
	if err != nil {
		t.Fatal(err)
	}
	var forgedBody map[string]any
	if err := json.Unmarshal(rawBody, &forgedBody); err != nil {
		t.Fatal(err)
	}
	forgedBody["aggregateId"] = foreignRequest.String()
	encodedBody, err := json.Marshal(forgedBody)
	if err != nil {
		t.Fatal(err)
	}
	forgedEnvelope["body"] = base64.StdEncoding.EncodeToString(encodedBody)
	forgedReceipt, err := json.Marshal(forgedEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code='document.link_create'
		AND idempotency_key='member-document-link-own'`, string(forgedReceipt), p.tenant, p.actors["reader"].id)
	forged := link(ownRequest, "member-document-link-own", nil)
	if forged.Code != http.StatusForbidden && forged.Code != http.StatusNotFound {
		t.Fatalf("forged foreign-target link receipt status=%d body=%s", forged.Code, forged.Body.String())
	}
	if forged.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatal("forged foreign-target link receipt replayed")
	}
	if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != beforeRebound {
		t.Fatalf("forged link receipt changed effects: before=%+v after=%+v", beforeRebound, after)
	}
	p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$1::jsonb
		WHERE tenant_id=$2 AND actor_id=$3 AND command_code='document.link_create'
		AND idempotency_key='member-document-link-own'`, string(originalReceipt), p.tenant, p.actors["reader"].id)
	for _, tc := range []struct {
		name   string
		target uuid.UUID
		data   map[string]any
	}{
		{"foreign request", foreignRequest, nil},
		{"unknown request", uuid.New(), nil},
		{"unsupported aggregate", ownRequest, map[string]any{"aggregateType": "CLAIM", "aggregateId": ownRequest.String(), "documentTypeCode": "RECEIPT"}},
		{"unsupported document type", ownRequest, map[string]any{"aggregateType": "SERVICE_REQUEST", "aggregateId": ownRequest.String(), "documentTypeCode": "INVOICE"}},
		{"required permission", ownRequest, map[string]any{"aggregateType": "SERVICE_REQUEST", "aggregateId": ownRequest.String(), "documentTypeCode": "RECEIPT", "requiredPermission": "health.clinical.read"}},
	} {
		before := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id))
		got := link(tc.target, "member-document-link-deny-"+uuid.NewString(), tc.data)
		if got.Code != http.StatusForbidden && got.Code != http.StatusNotFound {
			t.Fatalf("%s link status=%d body=%s", tc.name, got.Code, got.Body.String())
		}
		if after := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); after != before {
			t.Fatalf("%s link changed effects: before=%+v after=%+v", tc.name, before, after)
		}
	}
	var hiddenID uuid.UUID
	hiddenTarget := uuid.New()
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code,required_permission,created_by)
		VALUES($1,$2,'CLINICAL_CASE',$3,'REPORT','health.clinical.read',$4) RETURNING id`,
		p.tenant, uuid.MustParse(id), hiddenTarget, p.actors["maker"].id).Scan(&hiddenID); err != nil {
		t.Fatal(err)
	}
	status, view, _ := p.request("reader", http.MethodGet, "/api/v1/documents/"+id, nil,
		map[string]string{"X-Kapsora-App": "member"})
	if status != http.StatusOK {
		t.Fatalf("owned detail status=%d body=%v", status, view)
	}
	links, ok := view["links"].([]any)
	if !ok || len(links) != 1 || links[0].(map[string]any)["id"] != linkID {
		t.Fatalf("member detail disclosed hidden staff link: %v", view)
	}
	status, filtered, _ := p.request("reader", http.MethodGet,
		"/api/v1/documents/?aggregateType=CLINICAL_CASE&aggregateId="+hiddenTarget.String(), nil,
		map[string]string{"X-Kapsora-App": "member"})
	if status != http.StatusOK || len(filtered["items"].([]any)) != 0 {
		t.Fatalf("member aggregate filter disclosed unsupported link: status=%d body=%v", status, filtered)
	}
	var key string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(id)).Scan(&key); err != nil {
		t.Fatal(err)
	}
	store.Put("secure", key, []byte("review"))
	p.h.AdminExec(`UPDATE document.object SET bucket='secure',scan_status='CLEAN',
		byte_size=6,sha256=sha256('review'::bytea) WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id))
	beforeSign := store.presignGet
	status, denied, _ := p.request("reader", http.MethodPost, "/api/v1/documents/"+id+"/download", nil,
		map[string]string{"X-Kapsora-App": "member"})
	assertDocumentDownloadRefused(t, "hidden restrictive link did not block download", store, beforeSign,
		status, denied, http.StatusForbidden)
	assertDocumentBytesRefused(t, "hidden restrictive link did not block byte route", p, "reader", id,
		map[string]string{"X-Kapsora-App": "member"}, []byte("review"), http.StatusForbidden)
	if t.Failed() {
		t.FailNow()
	}
	status, denied, _ = p.request("reader", http.MethodDelete,
		"/api/v1/documents/"+id+"/links/"+hiddenID.String(), nil,
		map[string]string{"X-Kapsora-App": "member"})
	if status != http.StatusNotFound {
		t.Fatalf("member removed hidden staff link: status=%d body=%v", status, denied)
	}
	beforeDelete := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id))
	status, deleted, _ := p.request("reader", http.MethodDelete,
		"/api/v1/documents/"+id+"/links/"+linkID, nil,
		map[string]string{"X-Kapsora-App": "member"})
	if status != http.StatusNoContent {
		t.Fatalf("own unlink status=%d body=%v", status, deleted)
	}
	afterDelete := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id))
	if afterDelete.links != beforeDelete.links-1 {
		t.Fatalf("own unlink count before=%d after=%d", beforeDelete.links, afterDelete.links)
	}
	if replay := link(ownRequest, "member-document-link-own", nil); replay.Code != first.Code ||
		!bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) || replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("deleted link receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	if afterReplay := memberDocumentReviewSnapshot(t, p, uuid.MustParse(id)); afterReplay != afterDelete {
		t.Fatalf("deleted link receipt reinserted link: before=%+v after=%+v", afterDelete, afterReplay)
	}
}
