package identitypg

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity/application"
)

// Called only while the tenant and invitation rows are locked in AcceptNewInvitation.
// A failure aborts actor, credential, membership, grant and acceptance together.
func grantMemberInvitationTx(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, person, maker, makerMember, checker, checkerMember uuid.NullUUID, membership uuid.UUID) error {
	if !person.Valid || !maker.Valid || !makerMember.Valid || !checker.Valid || !checkerMember.Valid || maker.UUID == checker.UUID {
		return application.ErrInvitationUnavailable
	}
	for _, a := range [][2]uuid.UUID{{maker.UUID, makerMember.UUID}, {checker.UUID, checkerMember.UUID}} {
		ok, err := memberAuthority(ctx, tx, tenant, a[0], a[1])
		if err != nil {
			return err
		}
		if !ok {
			return application.ErrInvitationUnavailable
		}
	}
	if err := eligibleMemberTarget(ctx, tx, tenant, person.UUID); err != nil {
		return application.ErrInvitationUnavailable
	}
	roleID, err := canonicalMemberRole(ctx, tx, tenant)
	if err != nil {
		return err
	}
	// New membership must have no current, future or historical binding/grant.
	var existing bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2)`, tenant, membership).Scan(&existing)
	if err != nil {
		return err
	}
	if existing {
		return application.ErrMemberInvitationConflict
	}
	_, err = tx.Exec(ctx, `INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type,scope_id,granted_by,grant_reason)
 VALUES($1,$2,$3,'PERSON',$4,$5,'APPROVED_MEMBER_INVITATION')`, tenant, membership, roleID, person.UUID, checker.UUID)
	return err
}

func canonicalMemberRole(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (uuid.UUID, error) {
	var roleID uuid.UUID
	var system bool
	err := tx.QueryRow(ctx, `SELECT id,is_system_role FROM iam.role WHERE tenant_id=$1 AND code='MEMBER' FOR UPDATE`, tenant).Scan(&roleID, &system)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, application.ErrMemberRoleInvalid
	}
	if err != nil {
		return uuid.Nil, err
	}
	if !system {
		return uuid.Nil, application.ErrMemberRoleInvalid
	}
	rows, err := tx.Query(ctx, `SELECT permission_code FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 ORDER BY permission_code`, tenant, roleID)
	if err != nil {
		return uuid.Nil, err
	}
	actual := []string{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			rows.Close()
			return uuid.Nil, err
		}
		actual = append(actual, code)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return uuid.Nil, err
	}
	expected := []string{}
	for _, t := range application.RoleTemplates() {
		if t.Code == "MEMBER" {
			expected = append(expected, t.Permissions...)
			break
		}
	}
	slices.Sort(expected)
	if !slices.Equal(actual, expected) {
		return uuid.Nil, application.ErrMemberRoleInvalid
	}
	return roleID, nil
}
