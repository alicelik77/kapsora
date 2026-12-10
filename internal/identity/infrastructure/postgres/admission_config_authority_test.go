package identitypg

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestAdmissionConfigAuthorityCurrentSessionAndCorrelatedGrants(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("admission_authority")
	actor := h.CreateActor("admission-authority", "Admission Authority")
	member := h.CreateMembership(tenant, actor)
	var programRole, settingsRole, programGrant, settingsGrant uuid.UUID
	ctx := context.Background()
	for _, row := range []struct {
		code, permission string
		role, grant      *uuid.UUID
	}{
		{"ADMISSION_PROGRAM", "program.manage", &programRole, &programGrant},
		{"ADMISSION_SETTINGS", "platform.tenant_settings.manage", &settingsRole, &settingsGrant},
	} {
		if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,$2,$2) RETURNING id`, tenant, row.code).Scan(row.role); err != nil {
			t.Fatal(err)
		}
		h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,$3)`, tenant, *row.role, row.permission)
		if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type) VALUES($1,$2,$3,'TENANT') RETURNING id`, tenant, member, *row.role).Scan(row.grant); err != nil {
			t.Fatal(err)
		}
	}
	const sessionID = "admission-selector-authority-session"
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until) VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`, domain.TokenHash(sessionID), actor, tenant)
	rc := identity.RequestContext{TenantID: tenant, MembershipID: member, SessionID: sessionID,
		App: identity.AppBackoffice, ClientType: identity.ClientBrowser, Principal: identity.Principal{ActorID: actor},
		Permissions: map[string]struct{}{"program.manage": {}, "platform.tenant_settings.manage": {}}, StepUpValid: true}
	authority := NewAdmissionConfigAuthority(30 * time.Minute)
	check := func(write bool) error {
		return h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error { return authority.CheckTx(ctx, tx, rc, write) })
	}
	if err := check(false); err != nil {
		t.Fatal(err)
	}
	if err := check(true); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, settingsGrant)
	if err := check(false); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("revoked correlated settings grant: %v", err)
	}
	h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(clock_timestamp()-interval '1 hour',NULL,'[)') WHERE id=$1`, settingsGrant)
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, domain.TokenHash(sessionID))
	if err := check(true); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("expired step-up: %v", err)
	}
	if err := check(false); err != nil {
		t.Fatalf("read after step-up expiry: %v", err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, domain.TokenHash(sessionID))
	lock, err := h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := lock.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Errorf("rollback session lock: %v", err)
		}
	}()
	if _, err := lock.Exec(ctx, `UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1`, domain.TokenHash(sessionID)); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- check(true) }()
	select {
	case err := <-result:
		t.Fatalf("authority passed before revocation committed: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, identity.ErrUnauthenticated) {
			t.Fatalf("revoke while waiting: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("authority remained blocked after revoke")
	}
	h.AdminExec(`UPDATE iam.session SET revoked_at=NULL WHERE id_hash=$1`, domain.TokenHash(sessionID))
	h.AdminExec(`UPDATE platform.tenant SET status='SUSPENDED' WHERE id=$1`, tenant)
	if err := check(false); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("inactive tenant replay/read: %v", err)
	}
}
