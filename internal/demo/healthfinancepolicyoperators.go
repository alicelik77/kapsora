package demo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// This is a local seed bootstrap for the policy permissions introduced in migration
// 000062. There is no general role-definition API. It creates only two non-system,
// tenant-local roles and gives them to two *existing*, distinct, active human
// accounts. The policy itself is configured later through authenticated commands.
// Re-running the command verifies the exact role permissions and current grants.
type policyOperatorResult struct {
	TenantID         uuid.UUID `json:"tenantId"`
	AuthorActorID    uuid.UUID `json:"authorActorId"`
	PublisherActorID uuid.UUID `json:"publisherActorId"`
	AuthorRoleID     uuid.UUID `json:"authorRoleId"`
	PublisherRoleID  uuid.UUID `json:"publisherRoleId"`
	AuthorGrantID    uuid.UUID `json:"authorGrantId"`
	PublisherGrantID uuid.UUID `json:"publisherGrantId"`
}

type policyOperatorSpec struct {
	username    string
	code        string
	name        string
	permissions []string
	actorID     uuid.UUID
	memberID    uuid.UUID
	roleID      uuid.UUID
	grantID     uuid.UUID
}

func (s *seeder) healthFinancePolicyOperators(ctx context.Context, tenantCode, authorName, publisherName string) (policyOperatorResult, error) {
	if !strings.HasPrefix(tenantCode, "DEMO_") || authorName == "" || publisherName == "" || authorName == publisherName {
		return policyOperatorResult{}, errors.New("an existing DEMO_ tenant and two distinct existing operator names are required")
	}
	q := sqlcgen.New(s.pool)
	tenantID, err := q.GetTenantIDByCode(ctx, tenantCode)
	if err != nil {
		return policyOperatorResult{}, fmt.Errorf("find existing tenant: %w", err)
	}
	specs := []policyOperatorSpec{
		{username: authorName, code: "HEALTH_FINANCE_POLICY_AUTHOR_LOCAL", name: "Local health finance policy author", permissions: []string{"health_finance_policy.draft", "health_finance_policy.read"}},
		{username: publisherName, code: "HEALTH_FINANCE_POLICY_PUBLISHER_LOCAL", name: "Local health finance policy publisher", permissions: []string{"health_finance_policy.publish", "health_finance_policy.read"}},
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return policyOperatorResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = db.BindTenant(ctx, tx, db.TenantContext{TenantID: tenantID}); err != nil {
		return policyOperatorResult{}, err
	}
	tq := sqlcgen.New(tx)
	for i := range specs {
		spec := &specs[i]
		account, e := s.credentials.FindByUsername(ctx, domain.NormalizeUsername(spec.username))
		if e != nil || account.Status != identityapp.ActorActive {
			return policyOperatorResult{}, fmt.Errorf("operator %q must be an existing active local account: %w", spec.username, e)
		}
		spec.actorID = account.ActorID
		memberID, e := tq.LockLocalPolicyOperatorMembership(ctx, sqlcgen.LockLocalPolicyOperatorMembershipParams{ActorID: account.ActorID, TenantID: tenantID})
		if e != nil {
			return policyOperatorResult{}, fmt.Errorf("operator %q must have an active human membership: %w", spec.username, e)
		}
		spec.memberID = memberID
	}
	if specs[0].actorID == specs[1].actorID {
		return policyOperatorResult{}, errors.New("policy author and publisher must be distinct actors")
	}

	recorder := auditpg.New()
	for i := range specs {
		spec := &specs[i]
		role, e := tq.GetRoleByCode(ctx, sqlcgen.GetRoleByCodeParams{TenantID: tenantID, Code: spec.code})
		if errors.Is(e, pgx.ErrNoRows) {
			description := "Local operator bootstrap for authenticated health finance policy commands"
			spec.roleID, e = tq.CreateRole(ctx, sqlcgen.CreateRoleParams{TenantID: tenantID, Code: spec.code, Name: spec.name, Description: &description, IsSystemRole: false})
			if e != nil {
				return policyOperatorResult{}, fmt.Errorf("create narrow policy role: %w", e)
			}
			for _, permission := range spec.permissions {
				if e = tq.AddRolePermission(ctx, sqlcgen.AddRolePermissionParams{TenantID: tenantID, RoleID: spec.roleID, PermissionCode: permission}); e != nil {
					return policyOperatorResult{}, fmt.Errorf("add narrow policy permission: %w", e)
				}
			}
			if e = recorder.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: tenantID, Valid: true}, Category: audit.CategoryAdmin, ActionCode: "role.create", ResourceType: "iam.role", ResourceID: uuid.NullUUID{UUID: spec.roleID, Valid: true}, Outcome: audit.OutcomeSuccess, ReasonCode: "LOCAL_POLICY_OPERATOR_SETUP", Detail: map[string]any{"role_code": spec.code}}); e != nil {
				return policyOperatorResult{}, fmt.Errorf("audit narrow role creation: %w", e)
			}
		} else if e != nil {
			return policyOperatorResult{}, fmt.Errorf("read policy role: %w", e)
		} else {
			if role.IsSystemRole {
				return policyOperatorResult{}, fmt.Errorf("role %s is a system role", spec.code)
			}
			spec.roleID = role.ID
		}
		permissionRows, e := tq.ListRoleAssignmentPermissions(ctx, sqlcgen.ListRoleAssignmentPermissionsParams{TenantID: tenantID, RoleID: spec.roleID})
		if e != nil {
			return policyOperatorResult{}, fmt.Errorf("read policy role permissions: %w", e)
		}
		actual := make([]string, 0, len(permissionRows))
		for _, item := range permissionRows {
			actual = append(actual, item.PermissionCode)
		}
		if !slices.Equal(actual, spec.permissions) {
			return policyOperatorResult{}, fmt.Errorf("role %s permissions differ from exact local policy scope: %v", spec.code, actual)
		}
		grants, e := tq.ListLocalPolicyRoleCurrentTenantGrants(ctx, sqlcgen.ListLocalPolicyRoleCurrentTenantGrantsParams{TenantID: tenantID, RoleID: spec.roleID})
		if e != nil {
			return policyOperatorResult{}, fmt.Errorf("read current policy role grants: %w", e)
		}
		for _, grant := range grants {
			if grant.ActorID != spec.actorID || grant.ScopeType != "TENANT" {
				return policyOperatorResult{}, fmt.Errorf("role %s already has a current grant outside its designated tenant operator", spec.code)
			}
			if spec.grantID != uuid.Nil {
				return policyOperatorResult{}, fmt.Errorf("role %s has multiple current grants", spec.code)
			}
			spec.grantID = grant.ID
		}
		if spec.grantID == uuid.Nil {
			reason := "LOCAL_POLICY_OPERATOR_SETUP"
			spec.grantID, e = tq.CreateAccessGrant(ctx, sqlcgen.CreateAccessGrantParams{TenantID: tenantID, TenantMembershipID: spec.memberID, RoleID: spec.roleID, ScopeType: "TENANT", GrantReason: &reason})
			if e != nil {
				return policyOperatorResult{}, fmt.Errorf("create policy operator grant: %w", e)
			}
			if e = recorder.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: tenantID, Valid: true}, Category: audit.CategoryAdmin, ActionCode: "access_grant.create", ResourceType: "iam.access_grant", ResourceID: uuid.NullUUID{UUID: spec.grantID, Valid: true}, Outcome: audit.OutcomeSuccess, ReasonCode: "LOCAL_POLICY_OPERATOR_SETUP", Detail: map[string]any{"role_code": spec.code, "scope_type": "TENANT", "target_actor_id": spec.actorID}}); e != nil {
				return policyOperatorResult{}, fmt.Errorf("audit policy operator grant: %w", e)
			}
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return policyOperatorResult{}, err
	}
	return policyOperatorResult{TenantID: tenantID, AuthorActorID: specs[0].actorID, PublisherActorID: specs[1].actorID, AuthorRoleID: specs[0].roleID, PublisherRoleID: specs[1].roleID, AuthorGrantID: specs[0].grantID, PublisherGrantID: specs[1].grantID}, nil
}
