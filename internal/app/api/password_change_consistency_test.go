package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
)

const consistencyNewPassword = "New secure credential for consistency 2026!"

type passwordChangeSnapshot struct {
	hash              string
	caller, other     int
	actorSessions     int
	successfulChanges int
}

func passwordChangeState(t *testing.T, p *hf013nPilot, caller, other string) passwordChangeSnapshot {
	t.Helper()
	a := p.actors["maker"]
	var s passwordChangeSnapshot
	err := p.h.Admin.QueryRow(context.Background(), `SELECT password_hash FROM iam.credential WHERE actor_id=$1`, a.id).Scan(&s.hash)
	if err != nil {
		t.Fatal(err)
	}
	err = p.h.Admin.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM iam.session WHERE id_hash=$1),
		(SELECT count(*) FROM iam.session WHERE id_hash=$2),
		(SELECT count(*) FROM iam.session WHERE actor_id=$3),
		(SELECT count(*) FROM audit.event WHERE actor_id=$3 AND action_code='session.password_change' AND outcome='SUCCESS')`,
		domain.TokenHash(caller), domain.TokenHash(other), a.id).Scan(&s.caller, &s.other, &s.actorSessions, &s.successfulChanges)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPasswordChangePreservesCallerSessionMetadata(t *testing.T) {
	p := newHF013nPilot(t)
	a := p.actors["maker"]
	other, err := p.ident.service.Login(context.Background(), identityapp.LoginInput{Username: a.username, Password: hf013nPassword})
	if err != nil {
		t.Fatalf("create other device: %v", err)
	}
	p.h.AdminExec(`UPDATE iam.session SET source_ip='198.51.100.210'::inet,
		user_agent_hash=decode(repeat('ab',32),'hex') WHERE id_hash=$1`, domain.TokenHash(a.cookie.Value))
	read := func() (sourceIP, userAgentHash, created, expires, tenant string) {
		t.Helper()
		err := p.h.Admin.QueryRow(context.Background(), `SELECT source_ip::text,
			encode(user_agent_hash,'hex'),created_at::text,expires_at::text,active_tenant_id::text
			FROM iam.session WHERE id_hash=$1`, domain.TokenHash(a.cookie.Value)).Scan(
			&sourceIP, &userAgentHash, &created, &expires, &tenant)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	oldIP, oldAgent, oldCreated, oldExpires, oldTenant := read()
	p.h.AdminExec(`CREATE FUNCTION iam.password_consistency_forbid_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'caller replacement insert forbidden'; END $$`)
	p.h.AdminExec(`CREATE TRIGGER password_consistency_forbid_insert BEFORE INSERT ON iam.session
		FOR EACH ROW EXECUTE FUNCTION iam.password_consistency_forbid_insert()`)
	code, body, _ := p.request("maker", http.MethodPost, "/api/v1/session/password",
		map[string]any{"currentPassword": hf013nPassword, "newPassword": consistencyNewPassword}, nil)
	p.h.AdminExec(`DROP TRIGGER password_consistency_forbid_insert ON iam.session`)
	p.h.AdminExec(`DROP FUNCTION iam.password_consistency_forbid_insert()`)
	if code != http.StatusNoContent {
		t.Fatalf("password change: status=%d code=%v", code, body["code"])
	}
	newIP, newAgent, newCreated, newExpires, newTenant := read()
	if newIP != oldIP || newAgent != oldAgent || newCreated != oldCreated || newExpires != oldExpires || newTenant != oldTenant {
		t.Fatalf("caller row metadata changed: sourceIP=%t userAgent=%t created=%t expires=%t tenant=%t",
			newIP != oldIP, newAgent != oldAgent, newCreated != oldCreated, newExpires != oldExpires, newTenant != oldTenant)
	}
	if after := passwordChangeState(t, p, a.cookie.Value, other.Session.ID); after.caller != 1 || after.other != 0 || after.actorSessions != 1 || after.successfulChanges != 1 {
		t.Fatalf("successful password change session/audit effects: caller=%d other=%d actor sessions=%d successes=%d",
			after.caller, after.other, after.actorSessions, after.successfulChanges)
	}
	if code, _, _ := p.request("maker", http.MethodGet, "/api/v1/session", nil, nil); code != http.StatusOK {
		t.Fatalf("caller session unusable after password change: status=%d", code)
	}
	if _, err := p.ident.service.Login(context.Background(), identityapp.LoginInput{Username: a.username, Password: hf013nPassword}); !errors.Is(err, identityapp.ErrInvalidCredentials) {
		t.Fatalf("old credential after change: invalid=%t", errors.Is(err, identityapp.ErrInvalidCredentials))
	}
	if _, err := p.ident.service.Login(context.Background(), identityapp.LoginInput{Username: a.username, Password: consistencyNewPassword}); err != nil {
		t.Fatalf("new credential rejected: %v", err)
	}
}

func TestPasswordChangeRefusalsLeaveCredentialAndSessions(t *testing.T) {
	p := newHF013nPilot(t)
	a := p.actors["maker"]
	other, err := p.ident.service.Login(context.Background(), identityapp.LoginInput{Username: a.username, Password: hf013nPassword})
	if err != nil {
		t.Fatalf("create other device: %v", err)
	}
	for _, tc := range []struct {
		name, current, next, csrf, code string
		status                          int
	}{
		{"wrong_current", "incorrect current credential", consistencyNewPassword, a.csrf, "INVALID_CREDENTIALS", http.StatusUnauthorized},
		{"policy", hf013nPassword, "short", a.csrf, "PASSWORD_POLICY_VIOLATION", http.StatusUnprocessableEntity},
		{"missing_csrf", hf013nPassword, consistencyNewPassword, "", "CSRF_TOKEN_INVALID", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := passwordChangeState(t, p, a.cookie.Value, other.Session.ID)
			code, body, headers := p.request("maker", http.MethodPost, "/api/v1/session/password",
				map[string]any{"currentPassword": tc.current, "newPassword": tc.next},
				map[string]string{"X-CSRF-Token": tc.csrf})
			if code != tc.status || body["code"] != tc.code || len((&http.Response{Header: headers}).Cookies()) != 0 {
				t.Fatalf("refusal: status=%d code=%v cookies=%d, want %d/%s", code, body["code"], len((&http.Response{Header: headers}).Cookies()), tc.status, tc.code)
			}
			if after := passwordChangeState(t, p, a.cookie.Value, other.Session.ID); after != before {
				t.Fatalf("refusal changed credential or session state: hash-changed=%t caller=%d other=%d actor sessions=%d successes=%d",
					after.hash != before.hash, after.caller, after.other, after.actorSessions, after.successfulChanges)
			}
		})
	}
}

func TestPasswordChangeStorageFaultRollsBackCredentialAndSessions(t *testing.T) {
	for _, tc := range []struct{ name, table, event string }{{"revoke_delete", "iam.session", "DELETE"}, {"credential_update", "iam.credential", "UPDATE"}} {
		t.Run(tc.name, func(t *testing.T) {
			p := newHF013nPilot(t)
			a := p.actors["maker"]
			other, err := p.ident.service.Login(context.Background(), identityapp.LoginInput{Username: a.username, Password: hf013nPassword})
			if err != nil {
				t.Fatalf("create other device: %v", err)
			}
			if tc.name == "revoke_delete" {
				p.h.AdminExec(`UPDATE iam.session SET source_ip='198.51.100.250'::inet WHERE id_hash=$1`, domain.TokenHash(other.Session.ID))
			}
			before := passwordChangeState(t, p, a.cookie.Value, other.Session.ID)
			if before.caller != 1 || before.other != 1 || before.actorSessions != 2 {
				t.Fatalf("fixture session state: caller=%d other=%d actor sessions=%d", before.caller, before.other, before.actorSessions)
			}
			function := "iam.password_consistency_fail_" + tc.name
			trigger := "password_consistency_fail_" + tc.name
			p.h.AdminExec(fmt.Sprintf(`CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN RAISE EXCEPTION 'synthetic password change failure'; END $$`, function))
			when := ""
			if tc.name == "revoke_delete" {
				when = " WHEN (OLD.source_ip = '198.51.100.250'::inet)"
			}
			p.h.AdminExec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE %s ON %s
				FOR EACH ROW%s EXECUTE FUNCTION %s()`, trigger, tc.event, tc.table, when, function))
			code, body, headers := p.request("maker", http.MethodPost, "/api/v1/session/password",
				map[string]any{"currentPassword": hf013nPassword, "newPassword": consistencyNewPassword}, nil)
			p.h.AdminExec(fmt.Sprintf(`DROP TRIGGER %s ON %s`, trigger, tc.table))
			p.h.AdminExec(fmt.Sprintf(`DROP FUNCTION %s()`, function))
			if code != http.StatusInternalServerError || body["code"] != "INTERNAL_ERROR" || len((&http.Response{Header: headers}).Cookies()) != 0 {
				t.Fatalf("storage failure response: status=%d code=%v cookies=%d", code, body["code"], len((&http.Response{Header: headers}).Cookies()))
			}
			after := passwordChangeState(t, p, a.cookie.Value, other.Session.ID)
			if after != before {
				t.Fatalf("failed password change persisted partial effects: hash-changed=%t caller=%d other=%d actor sessions=%d successes=%d",
					after.hash != before.hash, after.caller, after.other, after.actorSessions, after.successfulChanges)
			}
		})
	}
}
