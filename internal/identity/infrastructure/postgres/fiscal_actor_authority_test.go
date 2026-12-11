package identitypg

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestFiscalWorkerAuthorityLocksAndRechecksIdentity(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("FISCAL_AUTH")
	actor := h.CreateActor("worker-authority", "Synthetic checker")
	member := h.CreateMembership(tenant, actor)
	var role, grant uuid.UUID
	if err := h.Admin.QueryRow(t.Context(), `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'FISCAL_WORKER_TEST','Synthetic checker') RETURNING id`, tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'fiscal.mock.response.approve')`, tenant, role)
	if err := h.Admin.QueryRow(t.Context(), `INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id) VALUES($1,$2,$3) RETURNING id`, tenant, member, role).Scan(&grant); err != nil {
		t.Fatal(err)
	}
	authority := NewFiscalActorAuthority(h.App)
	begin := func() pgx.Tx {
		t.Helper()
		tx, err := h.App.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err = db.BindTenant(t.Context(), tx, db.TenantContext{TenantID: tenant}); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	tx := begin()
	defer func() { _ = tx.Rollback(t.Context()) }()
	rc, err := authority.ResolveResponseActorTx(t.Context(), tx, tenant, actor)
	if err != nil || !rc.Has("fiscal.mock.response.approve") || rc.App != identity.AppBackoffice || rc.SessionID != "" {
		t.Fatalf("fresh worker identity: %+v %v", rc, err)
	}
	// IAM changes do not use the document graph advisory lock. Verify actual
	// authority rows stay locked until the durable-send transaction completes.
	for _, lock := range []struct {
		query string
		id    uuid.UUID
	}{
		{`SELECT id FROM platform.tenant WHERE id=$1 FOR UPDATE NOWAIT`, tenant},
		{`SELECT id FROM iam.actor WHERE id=$1 FOR UPDATE NOWAIT`, actor},
		{`SELECT id FROM iam.tenant_membership WHERE id=$1 FOR UPDATE NOWAIT`, member},
		{`SELECT id FROM iam.access_grant WHERE id=$1 FOR UPDATE NOWAIT`, grant},
		{`SELECT id FROM iam.role WHERE id=$1 FOR UPDATE NOWAIT`, role},
		{`SELECT permission_code FROM iam.role_permission WHERE role_id=$1 FOR UPDATE NOWAIT`, role},
	} {
		other, e := h.Admin.Begin(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		_, e = other.Exec(t.Context(), lock.query, lock.id)
		_ = other.Rollback(t.Context())
		if dbtest.SQLState(e) != "55P03" {
			t.Fatalf("authority row not held: %s: %v", lock.query, e)
		}
	}
	if err = tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	tx = begin()
	rc, err = authority.ResolveResponseActorTx(t.Context(), tx, tenant, actor)
	_ = tx.Rollback(t.Context())
	if err != nil || rc.Has("fiscal.mock.response.approve") {
		t.Fatalf("revoked grant survived worker refresh: %+v %v", rc, err)
	}
	h.AdminExec(`UPDATE iam.actor SET status='SUSPENDED' WHERE id=$1`, actor)
	tx = begin()
	_, err = authority.ResolveResponseActorTx(t.Context(), tx, tenant, actor)
	_ = tx.Rollback(t.Context())
	if !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("suspended actor accepted: %v", err)
	}
	h.AdminExec(`UPDATE iam.actor SET status='ACTIVE',actor_type='SERVICE_ACCOUNT' WHERE id=$1`, actor)
	tx = begin()
	_, err = authority.ResolveResponseActorTx(t.Context(), tx, tenant, actor)
	_ = tx.Rollback(t.Context())
	if !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("nonhuman actor accepted: %v", err)
	}
	otherTenant := h.CreateTenant("FISCAL_OTHER")
	tx = begin()
	_, err = authority.ResolveResponseActorTx(t.Context(), tx, otherTenant, actor)
	_ = tx.Rollback(t.Context())
	if !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("other tenant actor accepted: %v", err)
	}
}
