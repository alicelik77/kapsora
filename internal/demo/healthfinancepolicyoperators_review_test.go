package demo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

// The operator bootstrap is the only local direct IAM setup for policy commands.
// Exercise its app-role/RLS path against a disposable database, including a failure
// after the first role was staged so transaction rollback is observable.
func TestHealthFinancePolicyOperatorsExactScopeAndRollback(t *testing.T) {
	h := dbtest.New(t)
	s := newDemoSeeder(t, h.App)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	tenant, err := s.ensureTenant(ctx, "DEMO_A", "Demo A", "Demo A")
	if err != nil {
		t.Fatal(err)
	}
	otherTenant, err := s.ensureTenant(ctx, "OTHER", "Other", "Other")
	if err != nil {
		t.Fatal(err)
	}
	users := []string{"policy.author", "policy.publisher", "policy.other"}
	actors := make([]uuid.UUID, len(users))
	for i, username := range users {
		actors[i], err = s.ensureAccount(ctx, username, username, username+"@demo.test", "local test password 2026")
		if err != nil {
			t.Fatal(err)
		}
		h.AdminExec(`INSERT INTO iam.tenant_membership(tenant_id,actor_id,membership_status) VALUES($1,$2,'ACTIVE')`, tenant, actors[i])
	}

	if _, err = s.healthFinancePolicyOperators(ctx, "OTHER", users[0], users[1]); err == nil {
		t.Fatal("non-DEMO tenant accepted")
	}
	if _, err = s.healthFinancePolicyOperators(ctx, "DEMO_A", users[0], users[0]); err == nil {
		t.Fatal("one actor accepted as author and publisher")
	}

	// A pre-existing role with a missing permission must not be repaired silently.
	var publisherRole uuid.UUID
	if err = h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name,is_system_role)
	 VALUES($1,'HEALTH_FINANCE_POLICY_PUBLISHER_LOCAL','Conflicting local role',false) RETURNING id`, tenant).Scan(&publisherRole); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
	 VALUES($1,$2,'health_finance_policy.read')`, tenant, publisherRole)
	if _, err = s.healthFinancePolicyOperators(ctx, "DEMO_A", users[0], users[1]); err == nil {
		t.Fatal("pre-existing role with incomplete permissions accepted")
	}
	var authorRoles, bootstrapAudits int
	if err = h.Admin.QueryRow(ctx, `SELECT
	 (SELECT count(*) FROM iam.role WHERE tenant_id=$1 AND code='HEALTH_FINANCE_POLICY_AUTHOR_LOCAL'),
	 (SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND reason_code='LOCAL_POLICY_OPERATOR_SETUP')`, tenant).Scan(&authorRoles, &bootstrapAudits); err != nil {
		t.Fatal(err)
	}
	if authorRoles != 0 || bootstrapAudits != 0 {
		t.Fatalf("partial bootstrap survived rollback: roles=%d audit=%d", authorRoles, bootstrapAudits)
	}

	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
	 VALUES($1,$2,'health_finance_policy.publish')`, tenant, publisherRole)
	first, err := s.healthFinancePolicyOperators(ctx, "DEMO_A", users[0], users[1])
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.healthFinancePolicyOperators(ctx, "DEMO_A", users[0], users[1])
	if err != nil || first != second {
		t.Fatalf("rerun changed operator setup: first=%+v second=%+v err=%v", first, second, err)
	}
	var roles, perms, grants, otherRoles, audits int
	if err = h.Admin.QueryRow(ctx, `SELECT
	 (SELECT count(*) FROM iam.role WHERE tenant_id=$1 AND code LIKE 'HEALTH_FINANCE_POLICY_%_LOCAL'),
	 (SELECT count(*) FROM iam.role_permission WHERE tenant_id=$1 AND role_id IN ($2,$3)),
	 (SELECT count(*) FROM iam.access_grant WHERE tenant_id=$1 AND role_id IN ($2,$3) AND valid_period @> clock_timestamp()),
	 (SELECT count(*) FROM iam.role WHERE tenant_id=$4 AND code LIKE 'HEALTH_FINANCE_POLICY_%_LOCAL'),
	 (SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND reason_code='LOCAL_POLICY_OPERATOR_SETUP')`,
		tenant, first.AuthorRoleID, first.PublisherRoleID, otherTenant).Scan(&roles, &perms, &grants, &otherRoles, &audits); err != nil {
		t.Fatal(err)
	}
	if roles != 2 || perms != 4 || grants != 2 || otherRoles != 0 || audits != 3 {
		t.Fatalf("unexpected scoped setup: roles=%d perms=%d grants=%d other=%d audits=%d", roles, perms, grants, otherRoles, audits)
	}

	var otherMembership uuid.UUID
	if err = h.Admin.QueryRow(ctx, `SELECT id FROM iam.tenant_membership WHERE tenant_id=$1 AND actor_id=$2`, tenant, actors[2]).Scan(&otherMembership); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type)
	 VALUES($1,$2,$3,'TENANT')`, tenant, otherMembership, first.AuthorRoleID)
	if _, err = s.healthFinancePolicyOperators(ctx, "DEMO_A", users[0], users[1]); err == nil {
		t.Fatal("unintended current role grantee accepted")
	}
	h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2 AND role_id=$3`, tenant, otherMembership, first.AuthorRoleID)
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type)
	 SELECT tenant_id,tenant_membership_id,role_id,'TENANT' FROM iam.access_grant WHERE tenant_id=$1 AND id=$2`, tenant, first.AuthorGrantID)
	if _, err = s.healthFinancePolicyOperators(ctx, "DEMO_A", users[0], users[1]); err == nil {
		t.Fatal("duplicate current role grant accepted")
	}
}
