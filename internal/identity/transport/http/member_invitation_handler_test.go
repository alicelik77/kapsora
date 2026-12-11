package identityhttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
)

func memberCall(s *authzServer, cookie *http.Cookie, csrf, method, path, body, key, etag string) (int, map[string]any, http.Header) {
	headers := map[string]string{identityhttp.TenantHeader: s.tenantA.String(), identity.AppHeader: string(identity.AppBackoffice)}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	if etag != "" {
		headers["If-Match"] = etag
	}
	rec := s.do(call{method: method, path: path, body: body, cookie: cookie, csrf: csrf, headers: headers})
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Header()
}

func TestMemberInvitationReviewedManualNewAccount(t *testing.T) {
	s := newAuthzServer(t)
	ctx := context.Background()
	s.invitationRepo.WithManualEnabled(true)
	for _, role := range []string{"TENANT_ADMIN", "PROGRAM_MANAGER"} {
		if _, err := s.prov.GrantRole(ctx, application.GrantRoleInput{TenantID: s.tenantA, ActorID: s.actor, RoleCode: role}); err != nil {
			t.Fatal(err)
		}
	}
	checker, err := s.svc.CreateAccount(ctx, "member-checker-76", "Checker", "member-checker-76", testPassword, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"TENANT_ADMIN", "PROGRAM_MANAGER"} {
		if _, err := s.prov.GrantRole(ctx, application.GrantRoleInput{TenantID: s.tenantA, ActorID: checker, RoleCode: role}); err != nil {
			t.Fatal(err)
		}
	}
	var person uuid.UUID
	err = s.h.Admin.QueryRow(ctx, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Synthetic','Member','synthetic member') RETURNING id`, s.tenantA).Scan(&person)
	if err != nil {
		t.Fatal(err)
	}
	makerCookie, makerCSRF := directorySession(t, s)
	stepUpDirectory(t, s, makerCookie, makerCSRF)
	create := `{"personId":"` + person.String() + `","expectedPersonVersion":1,"recipientEmail":"synthetic-member@example.test","deliveryChannel":"MANUAL","verification":{"method":"IN_PERSON","reference":"test-case-76-maker","confirmed":true}}`
	status, item, head := memberCall(s, makerCookie, makerCSRF, "POST", "/api/v1/admin/member-invitations", create, "member-create-key-0001", "")
	if status != 200 || item["status"] != "AWAITING_APPROVAL" || head.Get("ETag") == "" {
		t.Fatalf("create %d %v", status, item)
	}
	id := item["invitationId"].(string)
	if _, has := item["code"]; has {
		t.Fatal("create disclosed proof")
	}
	changedVersion := strings.Replace(create, `"expectedPersonVersion":1`, `"expectedPersonVersion":2`, 1)
	if code, body, _ := memberCall(s, makerCookie, makerCSRF, "POST", "/api/v1/admin/member-invitations", changedVersion, "member-create-key-0001", ""); code != 409 || body["code"] != "IDEMPOTENCY_KEY_REUSED" {
		t.Fatalf("changed version replay %d %v", code, body)
	}
	if code, _, _ := memberCall(s, makerCookie, makerCSRF, "POST", "/api/v1/admin/member-invitations/"+id+"/handoff", "", "member-handoff-too-early-0001", head.Get("ETag")); code != 409 {
		t.Fatalf("handoff before approval %d", code)
	}
	if code, _, _ := memberCall(s, makerCookie, makerCSRF, "POST", "/api/v1/admin/member-invitations/"+id+"/approve", `{"verification":{"method":"IN_PERSON","reference":"self-check","confirmed":true}}`, "member-self-approve-0001", head.Get("ETag")); code != 409 {
		t.Fatalf("self approve %d", code)
	}
	login := s.do(call{method: "POST", path: "/api/v1/session/login", body: `{"username":"member-checker-76","password":"` + testPassword + `"}`})
	if login.Code != 200 {
		t.Fatalf("checker login %d", login.Code)
	}
	checkerCookie := sessionCookie(t, login, s.cookies.Name())
	checkerCSRF, _ := decodeBody(t, login)["csrfToken"].(string)
	switched := s.do(call{method: "POST", path: "/api/v1/session/switch-tenant", cookie: checkerCookie, csrf: checkerCSRF, body: `{"tenantId":"` + s.tenantA.String() + `"}`})
	if switched.Code != 200 {
		t.Fatalf("checker switch %d", switched.Code)
	}
	stepUpDirectory(t, s, checkerCookie, checkerCSRF)
	status, list, _ := memberCall(s, checkerCookie, checkerCSRF, "GET", "/api/v1/admin/member-invitations?status=AWAITING_APPROVAL", "", "", "")
	if status != 200 || len(list["items"].([]any)) != 1 {
		t.Fatalf("checker list %d %v", status, list)
	}
	if _, ok := list["items"].([]any)[0].(map[string]any)["recipientEmail"]; ok {
		t.Fatal("list disclosed full recipient")
	}
	if code, detail, _ := memberCall(s, checkerCookie, checkerCSRF, "GET", "/api/v1/admin/member-invitations/"+id, "", "", ""); code != 200 || detail["recipientEmail"] != "synthetic-member@example.test" {
		t.Fatalf("checker cannot verify exact recipient %d %v", code, detail)
	}
	status, item, head = memberCall(s, checkerCookie, checkerCSRF, "POST", "/api/v1/admin/member-invitations/"+id+"/approve", `{"verification":{"method":"KNOWN_CHANNEL","reference":"test-case-76-checker","confirmed":true}}`, "member-approve-key-0001", head.Get("ETag"))
	if status != 200 || item["status"] != "PENDING" {
		t.Fatalf("approve %d %v", status, item)
	}
	if replay, original, _ := memberCall(s, checkerCookie, checkerCSRF, "POST", "/api/v1/admin/member-invitations/"+id+"/approve", `{"verification":{"method":"KNOWN_CHANNEL","reference":"test-case-76-checker","confirmed":true}}`, "member-approve-key-0001", `"1"`); replay != 200 || original["status"] != "PENDING" {
		t.Fatalf("approve replay %d %v", replay, original)
	}
	status, handoff, handoffHead := memberCall(s, checkerCookie, checkerCSRF, "POST", "/api/v1/admin/member-invitations/"+id+"/handoff", "", "member-handoff-key-0001", head.Get("ETag"))
	if status != 200 || handoff["deliveryStatus"] != "MANUAL_HANDOFF" || handoffHead.Get("Cache-Control") != "no-store" {
		t.Fatalf("handoff %d %v", status, handoff)
	}
	code := handoff["code"].(string)
	if !strings.HasPrefix(code, "v1.") {
		t.Fatal("bad proof")
	}
	if status, _ := invitationPost(s, checkerCookie, checkerCSRF, "/api/v1/invitations/inspect", `{"code":"`+code+`"}`, ""); status != 404 {
		t.Fatalf("existing-account inspect accepted member proof %d", status)
	}
	if status, _ := invitationPost(s, checkerCookie, checkerCSRF, "/api/v1/invitations/accept-existing", `{"code":"`+code+`","confirmed":true}`, "member-existing-refusal-0001"); status != 404 {
		t.Fatalf("existing-account accept accepted member proof %d", status)
	}
	status, _, _ = memberCall(s, checkerCookie, checkerCSRF, "POST", "/api/v1/admin/member-invitations/"+id+"/handoff", "", "member-handoff-key-0001", handoffHead.Get("ETag"))
	if status != 409 {
		t.Fatalf("handoff key reused with new version %d", status)
	}
	inspected, inspectBody, _ := newInvitationCall(s, "/api/v1/invitations/inspect-new", map[string]any{"code": code}, "", nil)
	if inspected != 200 || inspectBody["purpose"] != "MEMBER" || inspectBody["personConfirmation"] == nil {
		t.Fatalf("inspect %d %v", inspected, inspectBody)
	}
	acceptPayload := map[string]any{"code": code, "displayName": "Synthetic Member", "password": invitationNewPassword, "confirmed": true}
	type acceptance struct {
		status int
		result map[string]any
	}
	accepts := make([]acceptance, 2)
	var acceptWG sync.WaitGroup
	for i := 0; i < 2; i++ {
		acceptWG.Add(1)
		go func(i int) {
			defer acceptWG.Done()
			accepts[i].status, accepts[i].result, _ = newInvitationCall(s, "/api/v1/invitations/accept-new", acceptPayload, "member-accept-key-000"+string(rune('1'+i)), nil)
		}(i)
	}
	acceptWG.Wait()
	var result map[string]any
	winner := 0
	acceptedCount, conflictCount := 0, 0
	for i, a := range accepts {
		switch a.status {
		case 200:
			acceptedCount++
			result = a.result
			winner = i
		case 409:
			conflictCount++
		default:
			t.Fatalf("concurrent accept %d %v", a.status, a.result)
		}
	}
	if acceptedCount != 1 || conflictCount != 1 || result["accessPending"] != false {
		t.Fatalf("concurrent acceptance %+v", accepts)
	}
	winningKey := "member-accept-key-000" + string(rune('1'+winner))
	if replay, replayed, _ := newInvitationCall(s, "/api/v1/invitations/accept-new", acceptPayload, winningKey, nil); replay != 200 || replayed["membershipId"] != result["membershipId"] {
		t.Fatalf("accept replay %d %v", replay, replayed)
	}
	var grants int
	err = s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.access_grant g JOIN iam.role r ON r.tenant_id=g.tenant_id AND r.id=g.role_id WHERE g.tenant_id=$1 AND g.scope_type='PERSON' AND g.scope_id=$2 AND r.code='MEMBER'`, s.tenantA, person).Scan(&grants)
	if err != nil || grants != 1 {
		t.Fatalf("grant count %d %v", grants, err)
	}
	status, detail, _ := memberCall(s, makerCookie, makerCSRF, "GET", "/api/v1/admin/member-invitations/"+id, "", "", "")
	if status != 200 || detail["status"] != "ACCEPTED" || detail["code"] != nil {
		t.Fatalf("detail %d %v", status, detail)
	}
}

func TestGeneralInvitationManualHandoffRotatesWithoutOutbox(t *testing.T) {
	s := newAuthzServer(t)
	s.invitationRepo.WithDeliveryEnabled(false).WithManualEnabled(true)
	ctx := context.Background()
	if _, err := s.prov.GrantRole(ctx, application.GrantRoleInput{TenantID: s.tenantA, ActorID: s.actor, RoleCode: "TENANT_ADMIN"}); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := directorySession(t, s)
	stepUpDirectory(t, s, cookie, csrf)
	status, item, head := invitationCreateCall(s, cookie, csrf, s.tenantA, "general-manual-create-0001", "manual-general@example.test")
	if status != 200 || item["deliveryStatus"] != "READY_FOR_HANDOFF" {
		t.Fatalf("manual create %d %v", status, item)
	}
	id := item["invitationId"].(string)
	var outboxRows int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM system.outbox_event WHERE aggregate_id=$1`, uuid.MustParse(id)).Scan(&outboxRows); err != nil || outboxRows != 0 {
		t.Fatalf("manual outbox %d %v", outboxRows, err)
	}
	do := func(key, etag string) (int, map[string]any, http.Header) {
		rec := s.do(call{method: "POST", path: "/api/v1/admin/invitations/" + id + "/handoff", cookie: cookie, csrf: csrf, headers: map[string]string{identityhttp.TenantHeader: s.tenantA.String(), "Idempotency-Key": key, "If-Match": etag}})
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body, rec.Header()
	}
	status, first, h := do("general-manual-handoff-0001", head.Get("ETag"))
	if status != 200 || first["code"] == nil || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("handoff %d %v", status, first)
	}
	status, second, h2 := do("general-manual-handoff-0002", h.Get("ETag"))
	if status != 200 || second["code"] == first["code"] {
		t.Fatalf("rotation %d %v", status, second)
	}
	if status, _, _ = newInvitationCall(s, "/api/v1/invitations/inspect-new", map[string]any{"code": first["code"]}, "", nil); status != 404 {
		t.Fatalf("old proof still valid %d", status)
	}
	if status, _, _ = newInvitationCall(s, "/api/v1/invitations/inspect-new", map[string]any{"code": second["code"]}, "", nil); status != 200 {
		t.Fatalf("new proof unavailable %d", status)
	}
	if status, _, _ = do("general-manual-handoff-0001", h2.Get("ETag")); status != 409 {
		t.Fatalf("replayed key %d", status)
	}
	var detail []byte
	if err := s.h.Admin.QueryRow(ctx, `SELECT response_json FROM iam.tenant_invitation_create_receipt WHERE invitation_id=$1`, uuid.MustParse(id)).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(detail), first["code"].(string)) || strings.Contains(string(detail), second["code"].(string)) {
		t.Fatal("proof persisted in receipt")
	}
}

func TestMemberInvitationConcurrentTargetAndCancel(t *testing.T) {
	s := newAuthzServer(t)
	s.invitationRepo.WithManualEnabled(true)
	ctx := context.Background()
	for _, role := range []string{"TENANT_ADMIN", "PROGRAM_MANAGER"} {
		if _, err := s.prov.GrantRole(ctx, application.GrantRoleInput{TenantID: s.tenantA, ActorID: s.actor, RoleCode: role}); err != nil {
			t.Fatal(err)
		}
	}
	var person uuid.UUID
	if err := s.h.Admin.QueryRow(ctx, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Concurrent','Member','concurrent member') RETURNING id`, s.tenantA).Scan(&person); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := directorySession(t, s)
	stepUpDirectory(t, s, cookie, csrf)
	type outcome struct {
		status int
		item   map[string]any
		head   http.Header
	}
	got := make([]outcome, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := `{"personId":"` + person.String() + `","recipientEmail":"concurrent-` + string(rune('a'+i)) + `@example.test","deliveryChannel":"MANUAL","verification":{"method":"IN_PERSON","reference":"concurrent-case-76","confirmed":true}}`
			got[i].status, got[i].item, got[i].head = memberCall(s, cookie, csrf, "POST", "/api/v1/admin/member-invitations", body, "member-concurrent-key-000"+string(rune('1'+i)), "")
		}(i)
	}
	wg.Wait()
	successes := 0
	var winner outcome
	for _, o := range got {
		if o.status == 200 {
			successes++
			winner = o
		} else if o.status != 409 {
			t.Fatalf("concurrent outcome %d %v", o.status, o.item)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent successes %d", successes)
	}
	id := winner.item["invitationId"].(string)
	if status, _, _ := memberCall(s, cookie, csrf, "POST", "/api/v1/admin/member-invitations/"+id+"/cancel", "", "member-cancel-stale-0001", `"99"`); status != 412 {
		t.Fatalf("stale version %d", status)
	}
	if status, item, _ := memberCall(s, cookie, csrf, "POST", "/api/v1/admin/member-invitations/"+id+"/cancel", "", "member-cancel-valid-0001", winner.head.Get("ETag")); status != 200 || item["status"] != "CANCELLED" {
		t.Fatalf("cancel %d %v", status, item)
	}
	var pending int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.tenant_invitation WHERE tenant_id=$1 AND member_person_id=$2 AND status IN ('PENDING','AWAITING_APPROVAL')`, s.tenantA, person).Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("pending intents %d %v", pending, err)
	}
}

func TestMemberInvitationAcceptRollsBackWhenMakerAuthorityRevoked(t *testing.T) {
	s := newAuthzServer(t)
	s.invitationRepo.WithManualEnabled(true)
	ctx := context.Background()
	for _, role := range []string{"TENANT_ADMIN", "PROGRAM_MANAGER"} {
		if _, err := s.prov.GrantRole(ctx, application.GrantRoleInput{TenantID: s.tenantA, ActorID: s.actor, RoleCode: role}); err != nil {
			t.Fatal(err)
		}
	}
	checker, err := s.svc.CreateAccount(ctx, "member-rollback-checker", "Checker", "member-rollback-checker", testPassword, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"TENANT_ADMIN", "PROGRAM_MANAGER"} {
		if _, err := s.prov.GrantRole(ctx, application.GrantRoleInput{TenantID: s.tenantA, ActorID: checker, RoleCode: role}); err != nil {
			t.Fatal(err)
		}
	}
	var person uuid.UUID
	if err := s.h.Admin.QueryRow(ctx, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Rollback','Member','rollback member') RETURNING id`, s.tenantA).Scan(&person); err != nil {
		t.Fatal(err)
	}
	makerCookie, makerCSRF := directorySession(t, s)
	stepUpDirectory(t, s, makerCookie, makerCSRF)
	create := `{"personId":"` + person.String() + `","recipientEmail":"member-rollback@example.test","deliveryChannel":"MANUAL","verification":{"method":"IN_PERSON","reference":"maker-rollback-case","confirmed":true}}`
	status, item, head := memberCall(s, makerCookie, makerCSRF, "POST", "/api/v1/admin/member-invitations", create, "member-rollback-create-0001", "")
	if status != 200 {
		t.Fatalf("create %d %v", status, item)
	}
	id := item["invitationId"].(string)
	login := s.do(call{method: "POST", path: "/api/v1/session/login", body: `{"username":"member-rollback-checker","password":"` + testPassword + `"}`})
	if login.Code != 200 {
		t.Fatalf("checker login %d", login.Code)
	}
	cookie := sessionCookie(t, login, s.cookies.Name())
	csrf, _ := decodeBody(t, login)["csrfToken"].(string)
	switched := s.do(call{method: "POST", path: "/api/v1/session/switch-tenant", cookie: cookie, csrf: csrf, body: `{"tenantId":"` + s.tenantA.String() + `"}`})
	if switched.Code != 200 {
		t.Fatalf("switch %d", switched.Code)
	}
	stepUpDirectory(t, s, cookie, csrf)
	status, _, head = memberCall(s, cookie, csrf, "POST", "/api/v1/admin/member-invitations/"+id+"/approve", `{"verification":{"method":"KNOWN_CHANNEL","reference":"checker-rollback-case","confirmed":true}}`, "member-rollback-approve-0001", head.Get("ETag"))
	if status != 200 {
		t.Fatalf("approve %d", status)
	}
	status, handoff, _ := memberCall(s, cookie, csrf, "POST", "/api/v1/admin/member-invitations/"+id+"/handoff", "", "member-rollback-handoff-0001", head.Get("ETag"))
	if status != 200 {
		t.Fatalf("handoff %d %v", status, handoff)
	}
	code := handoff["code"].(string)
	// A valid proof cannot bypass the review's ongoing authority requirement.
	if _, err := s.h.Admin.Exec(ctx, `UPDATE iam.actor SET status='SUSPENDED' WHERE id=$1`, s.actor); err != nil {
		t.Fatal(err)
	}
	var before, after int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.actor`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	accepted, _, _ := newInvitationCall(s, "/api/v1/invitations/accept-new", map[string]any{"code": code, "displayName": "Rollback Member", "password": invitationNewPassword, "confirmed": true}, "member-rollback-accept-0001", nil)
	if accepted != 404 {
		t.Fatalf("revoked maker accepted %d", accepted)
	}
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.actor`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("partial actor before=%d after=%d", before, after)
	}
	var grants int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.access_grant WHERE tenant_id=$1 AND scope_type='PERSON' AND scope_id=$2`, s.tenantA, person).Scan(&grants); err != nil || grants != 0 {
		t.Fatalf("partial grant %d %v", grants, err)
	}
}

func TestMemberInvitationRefusesHistoricalPersonAndCorruptRole(t *testing.T) {
	s := newAuthzServer(t)
	s.invitationRepo.WithManualEnabled(true)
	ctx := context.Background()
	for _, role := range []string{"TENANT_ADMIN", "PROGRAM_MANAGER"} {
		if _, err := s.prov.GrantRole(ctx, application.GrantRoleInput{TenantID: s.tenantA, ActorID: s.actor, RoleCode: role}); err != nil {
			t.Fatal(err)
		}
	}
	var priorPerson, newPerson uuid.UUID
	for _, target := range []*uuid.UUID{&priorPerson, &newPerson} {
		if err := s.h.Admin.QueryRow(ctx, `INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Bound','Target','bound target') RETURNING id`, s.tenantA).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	priorActor, err := s.svc.CreateAccount(ctx, "prior-bound-member", "Prior Member", "prior-bound-member", testPassword, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.prov.GrantRole(ctx, application.GrantRoleInput{TenantID: s.tenantA, ActorID: priorActor, RoleCode: "MEMBER", ScopeType: "PERSON", ScopeID: uuid.NullUUID{UUID: priorPerson, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.Admin.Exec(ctx, `UPDATE iam.access_grant SET valid_period=tstzrange(clock_timestamp()-interval '2 days',clock_timestamp()-interval '1 day','[)') WHERE tenant_id=$1 AND scope_type='PERSON' AND scope_id=$2`, s.tenantA, priorPerson); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := directorySession(t, s)
	stepUpDirectory(t, s, cookie, csrf)
	body := func(person uuid.UUID, email string) string {
		return `{"personId":"` + person.String() + `","recipientEmail":"` + email + `","deliveryChannel":"MANUAL","verification":{"method":"IN_PERSON","reference":"historical-case-76","confirmed":true}}`
	}
	if status, _, _ := memberCall(s, cookie, csrf, "POST", "/api/v1/admin/member-invitations", body(priorPerson, "historical@example.test"), "historical-member-create-0001", ""); status != 409 {
		t.Fatalf("historical binding permitted %d", status)
	}
	if _, err := s.h.Admin.Exec(ctx, `DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=(SELECT id FROM iam.role WHERE tenant_id=$1 AND code='MEMBER') AND permission_code='provider.read'`, s.tenantA); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := memberCall(s, cookie, csrf, "POST", "/api/v1/admin/member-invitations", body(newPerson, "corrupt-role@example.test"), "corrupt-member-create-0001", ""); status != 409 {
		t.Fatalf("corrupt canonical role permitted %d", status)
	}
	var intents int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.tenant_invitation WHERE tenant_id=$1 AND purpose='MEMBER'`, s.tenantA).Scan(&intents); err != nil || intents != 0 {
		t.Fatalf("invalid intents persisted %d %v", intents, err)
	}
}
