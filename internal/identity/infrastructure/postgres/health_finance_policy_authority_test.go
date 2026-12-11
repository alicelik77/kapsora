package identitypg

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type healthFinanceAuthorityFixture struct {
	h         *dbtest.Harness
	authority *HealthFinancePolicyAuthority
	rc        identity.RequestContext
	role      uuid.UUID
	grant     uuid.UUID
}

func newHealthFinanceAuthorityFixture(t *testing.T) healthFinanceAuthorityFixture {
	t.Helper()
	h := dbtest.New(t)
	tenant := h.CreateTenant("hf_authority")
	actor := h.CreateActor("hf-authority", "Health Finance Authority")
	member := h.CreateMembership(tenant, actor)
	var role, grant uuid.UUID
	ctx := context.Background()
	if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'HF_AUTH_TEST','HF Auth Test') RETURNING id`, tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES
	 ($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.draft'),($1,$2,'health_finance_policy.publish')`, tenant, role)
	if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type)
	 VALUES($1,$2,$3,'TENANT') RETURNING id`, tenant, member, role).Scan(&grant); err != nil {
		t.Fatal(err)
	}
	const sid = "health-finance-authority-session"
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until)
	 VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`,
		domain.TokenHash(sid), actor, tenant)
	rc := identity.RequestContext{
		Principal: identity.Principal{ActorID: actor, ActorType: identity.ActorHuman},
		TenantID:  tenant, MembershipID: member, SessionID: sid,
		ClientType: identity.ClientBrowser, App: identity.AppBackoffice,
		Permissions: map[string]struct{}{}, StepUpValid: false,
	}
	return healthFinanceAuthorityFixture{h: h, authority: NewHealthFinancePolicyAuthority(30 * time.Minute), rc: rc, role: role, grant: grant}
}

func (f healthFinanceAuthorityFixture) check(rc identity.RequestContext, permission string) error {
	return f.h.AppTx(rc.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM platform.tenant WHERE id=$1 FOR UPDATE`, rc.TenantID).Scan(&status); err != nil {
			return err
		}
		if status != "ACTIVE" {
			return identity.ErrPermissionDenied
		}
		return f.authority.CheckTx(ctx, tx, rc, permission)
	})
}

func expectHealthFinanceAuthority(t *testing.T, got, want error) {
	t.Helper()
	if want == nil && got == nil {
		return
	}
	if !errors.Is(got, want) {
		t.Fatalf("authority error = %v, want %v", got, want)
	}
}

func TestHealthFinancePolicyAuthorityCurrentIdentity(t *testing.T) {
	f := newHealthFinanceAuthorityFixture(t)
	t.Run("nil authority fails closed", func(t *testing.T) {
		without := f
		without.authority = nil
		expectHealthFinanceAuthority(t, without.check(f.rc, application.PermissionHealthFinancePolicyRead), identity.ErrPermissionDenied)
	})
	for _, permission := range []string{
		application.PermissionHealthFinancePolicyRead,
		application.PermissionHealthFinancePolicyDraft,
		application.PermissionHealthFinancePolicyPublish,
	} {
		expectHealthFinanceAuthority(t, f.check(f.rc, permission), nil)
	}

	t.Run("cached claims are ignored", func(t *testing.T) {
		rc := f.rc
		rc.Permissions = map[string]struct{}{
			application.PermissionHealthFinancePolicyRead: {}, application.PermissionHealthFinancePolicyDraft: {},
			application.PermissionHealthFinancePolicyPublish: {},
		}
		rc.StepUpValid = true
		f.h.AdminExec(`UPDATE iam.session SET step_up_until=NULL WHERE id_hash=$1`, domain.TokenHash(rc.SessionID))
		expectHealthFinanceAuthority(t, f.check(rc, application.PermissionHealthFinancePolicyDraft), identity.ErrStepUpRequired)
		expectHealthFinanceAuthority(t, f.check(rc, application.PermissionHealthFinancePolicyRead), nil)
		f.h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, domain.TokenHash(rc.SessionID))
	})

	t.Run("context correlation and app", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			edit func(*identity.RequestContext)
			want error
		}{
			{"wrong actor", func(rc *identity.RequestContext) { rc.Principal.ActorID = f.h.CreateActor("hf-wrong", "Wrong") }, identity.ErrUnauthenticated},
			{"wrong tenant", func(rc *identity.RequestContext) { rc.TenantID = f.h.CreateTenant("hf_foreign") }, identity.ErrUnauthenticated},
			{"wrong membership", func(rc *identity.RequestContext) { rc.MembershipID = uuid.New() }, identity.ErrPermissionDenied},
			{"provider app", func(rc *identity.RequestContext) { rc.App = identity.AppProvider }, identity.ErrPermissionDenied},
			{"member app", func(rc *identity.RequestContext) { rc.App = identity.AppMember }, identity.ErrPermissionDenied},
			{"machine client", func(rc *identity.RequestContext) { rc.ClientType = identity.ClientService }, identity.ErrUnauthenticated},
			{"missing session", func(rc *identity.RequestContext) { rc.SessionID = "" }, identity.ErrUnauthenticated},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rc := f.rc
				tc.edit(&rc)
				expectHealthFinanceAuthority(t, f.check(rc, application.PermissionHealthFinancePolicyRead), tc.want)
			})
		}
		expectHealthFinanceAuthority(t, f.check(f.rc, "platform.tenant_settings.manage"), identity.ErrPermissionDenied)
	})

	t.Run("session lifecycle", func(t *testing.T) {
		hash := domain.TokenHash(f.rc.SessionID)
		for _, tc := range []struct {
			name, set, reset string
		}{
			{"revoked", `UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1`, `UPDATE iam.session SET revoked_at=NULL WHERE id_hash=$1`},
			{"expired", `UPDATE iam.session SET created_at=clock_timestamp()-interval '2 hours',expires_at=clock_timestamp()-interval '1 hour' WHERE id_hash=$1`, `UPDATE iam.session SET expires_at=clock_timestamp()+interval '1 hour' WHERE id_hash=$1`},
			{"idle", `UPDATE iam.session SET last_seen_at=clock_timestamp()-interval '31 minutes' WHERE id_hash=$1`, `UPDATE iam.session SET last_seen_at=clock_timestamp() WHERE id_hash=$1`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f.h.AdminExec(tc.set, hash)
				defer f.h.AdminExec(tc.reset, hash)
				expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyRead), identity.ErrUnauthenticated)
			})
		}
	})

	t.Run("actor and membership", func(t *testing.T) {
		for _, tc := range []struct {
			name, set, reset string
			args             []any
		}{
			{"suspended actor", `UPDATE iam.actor SET status='SUSPENDED' WHERE id=$1`, `UPDATE iam.actor SET status='ACTIVE' WHERE id=$1`, []any{f.rc.Principal.ActorID}},
			{"nonhuman actor", `UPDATE iam.actor SET actor_type='SERVICE_ACCOUNT' WHERE id=$1`, `UPDATE iam.actor SET actor_type='HUMAN' WHERE id=$1`, []any{f.rc.Principal.ActorID}},
			{"suspended membership", `UPDATE iam.tenant_membership SET membership_status='SUSPENDED' WHERE tenant_id=$1 AND id=$2`, `UPDATE iam.tenant_membership SET membership_status='ACTIVE' WHERE tenant_id=$1 AND id=$2`, []any{f.rc.TenantID, f.rc.MembershipID}},
			{"expired membership", `UPDATE iam.tenant_membership SET valid_period=daterange('2020-01-01','2020-01-02','[)') WHERE tenant_id=$1 AND id=$2`, `UPDATE iam.tenant_membership SET valid_period=daterange(current_date,NULL,'[)') WHERE tenant_id=$1 AND id=$2`, []any{f.rc.TenantID, f.rc.MembershipID}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f.h.AdminExec(tc.set, tc.args...)
				defer f.h.AdminExec(tc.reset, tc.args...)
				expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyRead), identity.ErrPermissionDenied)
			})
		}
	})
}

func TestHealthFinancePolicyAuthorityLivePermissionEvidence(t *testing.T) {
	f := newHealthFinanceAuthorityFixture(t)
	tenant, role := f.rc.TenantID, f.role

	t.Run("read is prerequisite for both writes", func(t *testing.T) {
		f.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='health_finance_policy.read'`, tenant, role)
		defer f.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'health_finance_policy.read')`, tenant, role)
		for _, permission := range []string{application.PermissionHealthFinancePolicyRead, application.PermissionHealthFinancePolicyDraft, application.PermissionHealthFinancePolicyPublish} {
			expectHealthFinanceAuthority(t, f.check(f.rc, permission), identity.ErrPermissionDenied)
		}
	})

	t.Run("matching write grant required", func(t *testing.T) {
		for _, permission := range []string{application.PermissionHealthFinancePolicyDraft, application.PermissionHealthFinancePolicyPublish} {
			f.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code=$3`, tenant, role, permission)
			expectHealthFinanceAuthority(t, f.check(f.rc, permission), identity.ErrPermissionDenied)
			expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyRead), nil)
			f.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,$3)`, tenant, role, permission)
		}
	})

	t.Run("old settings grants cannot authorize new policy", func(t *testing.T) {
		f.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2`, tenant, role)
		defer f.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES
		 ($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.draft'),($1,$2,'health_finance_policy.publish')`, tenant, role)
		f.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES
		 ($1,$2,'platform.tenant_settings.read'),($1,$2,'platform.tenant_settings.manage')`, tenant, role)
		defer f.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code LIKE 'platform.tenant_settings.%'`, tenant, role)
		rc := f.rc
		rc.Permissions = map[string]struct{}{application.PermissionHealthFinancePolicyRead: {}, application.PermissionHealthFinancePolicyDraft: {}, application.PermissionHealthFinancePolicyPublish: {}}
		rc.StepUpValid = true
		expectHealthFinanceAuthority(t, f.check(rc, application.PermissionHealthFinancePolicyRead), identity.ErrPermissionDenied)
		expectHealthFinanceAuthority(t, f.check(rc, application.PermissionHealthFinancePolicyDraft), identity.ErrPermissionDenied)
	})

	t.Run("expired and non-tenant grants", func(t *testing.T) {
		f.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(clock_timestamp()-interval '2 hours',clock_timestamp()-interval '1 hour','[)') WHERE id=$1`, f.grant)
		expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyRead), identity.ErrPermissionDenied)
		f.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(clock_timestamp()-interval '1 hour',NULL,'[)') WHERE id=$1`, f.grant)
		f.h.AdminExec(`UPDATE iam.access_grant SET scope_type='PROGRAM',scope_id=$2 WHERE id=$1`, f.grant, uuid.New())
		defer f.h.AdminExec(`UPDATE iam.access_grant SET scope_type='TENANT',scope_id=NULL WHERE id=$1`, f.grant)
		expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyRead), identity.ErrPermissionDenied)
	})

	t.Run("revoked grant", func(t *testing.T) {
		f.h.AdminExec(`DELETE FROM iam.access_grant WHERE id=$1`, f.grant)
		defer f.h.AdminExec(`INSERT INTO iam.access_grant(id,tenant_id,tenant_membership_id,role_id,scope_type)
		 VALUES($1,$2,$3,$4,'TENANT')`, f.grant, tenant, f.rc.MembershipID, role)
		expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyRead), identity.ErrPermissionDenied)
	})

	t.Run("expired step-up applies only to writes", func(t *testing.T) {
		hash := domain.TokenHash(f.rc.SessionID)
		f.h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, hash)
		defer f.h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, hash)
		expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyRead), nil)
		expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyDraft), identity.ErrStepUpRequired)
		expectHealthFinanceAuthority(t, f.check(f.rc, application.PermissionHealthFinancePolicyPublish), identity.ErrStepUpRequired)
	})
}

func TestHealthFinancePolicyAuthorityRechecksGrantAfterLockWait(t *testing.T) {
	f := newHealthFinanceAuthorityFixture(t)
	// Keep the grant valid when the authority starts, but let it expire while
	// another transaction holds the grant row. The final decision must use the
	// database clock after that wait.
	f.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(clock_timestamp()-interval '1 hour',clock_timestamp()+interval '500 milliseconds','[)') WHERE id=$1`, f.grant)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	blocker, err := f.h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(context.Background()) }()
	if _, err := blocker.Exec(ctx, `SELECT id FROM iam.access_grant WHERE id=$1 FOR UPDATE`, f.grant); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- f.h.AppTx(f.rc.TenantID, func(ctx context.Context, tx pgx.Tx) error {
			var status string
			if err := tx.QueryRow(ctx, `SELECT status FROM platform.tenant WHERE id=$1 FOR UPDATE`, f.rc.TenantID).Scan(&status); err != nil {
				return err
			}
			close(entered)
			return f.authority.CheckTx(ctx, tx, f.rc, application.PermissionHealthFinancePolicyRead)
		})
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	time.Sleep(650 * time.Millisecond)
	if err := blocker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		expectHealthFinanceAuthority(t, err, identity.ErrPermissionDenied)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
