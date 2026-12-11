package identitypg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/domain"
)

// AdmissionConfigAuthority rechecks current IAM evidence after the selector's
// tenant lock. Its row locks make revocation and selector writes ordered.
type AdmissionConfigAuthority struct{ IdleTimeout time.Duration }

func NewAdmissionConfigAuthority(idleTimeout time.Duration) *AdmissionConfigAuthority {
	if idleTimeout <= 0 {
		idleTimeout = domain.DefaultPolicy().IdleTimeout
	}
	return &AdmissionConfigAuthority{IdleTimeout: idleTimeout}
}

var _ healthapp.AdmissionConfigAuthority = (*AdmissionConfigAuthority)(nil)

func (a *AdmissionConfigAuthority) CheckTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, stepUpRequired bool) error {
	if a == nil || tx == nil {
		return identity.ErrPermissionDenied
	}
	if rc.App != identity.AppBackoffice {
		return identity.ErrPermissionDenied
	}
	if rc.ClientType != identity.ClientBrowser || rc.SessionID == "" || rc.MembershipID == uuid.Nil {
		return identity.ErrUnauthenticated
	}
	var tenantStatus string
	err := tx.QueryRow(ctx, `SELECT status FROM platform.tenant WHERE id=$1 FOR SHARE`, rc.TenantID).Scan(&tenantStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrPermissionDenied
	}
	if err != nil {
		return fmt.Errorf("identity: lock admission selector tenant: %w", err)
	}
	if tenantStatus != "ACTIVE" {
		return identity.ErrPermissionDenied
	}
	var actorID, activeTenant, clientType string
	var lastSeen, expires time.Time
	var stepUp, revoked *time.Time
	err = tx.QueryRow(ctx, `SELECT actor_id::text,coalesce(active_tenant_id::text,''),client_type,last_seen_at,expires_at,step_up_until,revoked_at FROM iam.session WHERE id_hash=$1 FOR SHARE`, domain.TokenHash(rc.SessionID)).Scan(&actorID, &activeTenant, &clientType, &lastSeen, &expires, &stepUp, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrUnauthenticated
	}
	if err != nil {
		return fmt.Errorf("identity: lock admission selector session: %w", err)
	}
	if actorID != rc.Principal.ActorID.String() || activeTenant != rc.TenantID.String() || clientType != string(identity.ClientBrowser) {
		return identity.ErrUnauthenticated
	}
	var actorType, actorStatus, memberStatus string
	var memberPeriodValid bool
	err = tx.QueryRow(ctx, `SELECT a.actor_type,a.status,m.membership_status,m.valid_period @> clock_timestamp()::date FROM iam.tenant_membership m JOIN iam.actor a ON a.id=m.actor_id WHERE m.tenant_id=$1 AND m.id=$2 AND m.actor_id=$3 FOR SHARE OF a,m`, rc.TenantID, rc.MembershipID, rc.Principal.ActorID).Scan(&actorType, &actorStatus, &memberStatus, &memberPeriodValid)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrPermissionDenied
	}
	if err != nil {
		return fmt.Errorf("identity: lock admission selector membership: %w", err)
	}
	if actorType != "HUMAN" || actorStatus != "ACTIVE" || memberStatus != "ACTIVE" || !memberPeriodValid {
		return identity.ErrPermissionDenied
	}
	rows, err := tx.Query(ctx, `SELECT g.id FROM iam.access_grant g JOIN iam.role_permission rp ON rp.tenant_id=g.tenant_id AND rp.role_id=g.role_id WHERE g.tenant_id=$1 AND g.tenant_membership_id=$2 AND g.scope_type='TENANT' AND rp.permission_code IN ('program.manage','platform.tenant_settings.manage') ORDER BY g.id,rp.permission_code FOR SHARE OF g,rp`, rc.TenantID, rc.MembershipID)
	if err != nil {
		return fmt.Errorf("identity: lock admission selector grants: %w", err)
	}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return err
	}
	if revoked != nil || !now.Before(expires) || now.Sub(lastSeen) > a.IdleTimeout {
		return identity.ErrUnauthenticated
	}
	if stepUpRequired && (stepUp == nil || !now.Before(*stepUp)) {
		return identity.ErrStepUpRequired
	}
	var membershipCurrent, programGrant, settingsGrant bool
	err = tx.QueryRow(ctx, `SELECT m.valid_period @> $3::timestamptz::date,
	 EXISTS(SELECT 1 FROM iam.access_grant g JOIN iam.role_permission rp ON rp.tenant_id=g.tenant_id AND rp.role_id=g.role_id WHERE g.tenant_id=$1 AND g.tenant_membership_id=$2 AND g.scope_type='TENANT' AND g.valid_period @> $3::timestamptz AND rp.permission_code='program.manage'),
	 EXISTS(SELECT 1 FROM iam.access_grant g JOIN iam.role_permission rp ON rp.tenant_id=g.tenant_id AND rp.role_id=g.role_id WHERE g.tenant_id=$1 AND g.tenant_membership_id=$2 AND g.scope_type='TENANT' AND g.valid_period @> $3::timestamptz AND rp.permission_code='platform.tenant_settings.manage')
	 FROM iam.tenant_membership m WHERE m.tenant_id=$1 AND m.id=$2`, rc.TenantID, rc.MembershipID, now).Scan(&membershipCurrent, &programGrant, &settingsGrant)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrPermissionDenied
	}
	if err != nil {
		return fmt.Errorf("identity: check admission selector grants: %w", err)
	}
	if !membershipCurrent || !programGrant || !settingsGrant {
		return identity.ErrPermissionDenied
	}
	return nil
}
