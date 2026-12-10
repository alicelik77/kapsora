package identitypg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

type HealthFinancePolicyAuthority struct{ IdleTimeout time.Duration }

func NewHealthFinancePolicyAuthority(idleTimeout time.Duration) *HealthFinancePolicyAuthority {
	if idleTimeout <= 0 {
		idleTimeout = domain.DefaultPolicy().IdleTimeout
	}
	return &HealthFinancePolicyAuthority{IdleTimeout: idleTimeout}
}

var _ application.HealthFinancePolicyAuthority = (*HealthFinancePolicyAuthority)(nil)

// CheckTx rechecks current database evidence after the caller's ACTIVE tenant lock.
// Its row locks stay held until the caller finishes the policy transaction.
func (a *HealthFinancePolicyAuthority) CheckTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, permission string) error {
	if a == nil {
		return identity.ErrPermissionDenied
	}
	switch permission {
	case application.PermissionHealthFinancePolicyRead,
		application.PermissionHealthFinancePolicyDraft,
		application.PermissionHealthFinancePolicyPublish:
	default:
		return identity.ErrPermissionDenied
	}
	if rc.App != identity.AppAny && rc.App != identity.AppBackoffice {
		return identity.ErrPermissionDenied
	}
	if tx == nil || rc.ClientType != identity.ClientBrowser || rc.SessionID == "" ||
		rc.TenantID == uuid.Nil || rc.Principal.ActorID == uuid.Nil || rc.MembershipID == uuid.Nil {
		return identity.ErrUnauthenticated
	}
	q := sqlcgen.New(tx)
	session, err := q.LockHealthFinancePolicySession(ctx, domain.TokenHash(rc.SessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrUnauthenticated
	}
	if err != nil {
		return fmt.Errorf("identity: lock health-finance policy session: %w", err)
	}
	if session.ActorID != rc.Principal.ActorID || !session.ActiveTenantID.Valid ||
		session.ActiveTenantID.UUID != rc.TenantID || session.ClientType != string(identity.ClientBrowser) {
		return identity.ErrUnauthenticated
	}
	membership, err := q.LockHealthFinancePolicyMembership(ctx, sqlcgen.LockHealthFinancePolicyMembershipParams{
		TenantID: rc.TenantID, MembershipID: rc.MembershipID, ActorID: rc.Principal.ActorID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrPermissionDenied
	}
	if err != nil {
		return fmt.Errorf("identity: lock health-finance policy membership: %w", err)
	}
	if membership.ActorType != string(identity.ActorHuman) || membership.ActorStatus != "ACTIVE" || membership.MembershipStatus != "ACTIVE" {
		return identity.ErrPermissionDenied
	}
	// Lock all candidate grants, including expired ones. An expiry may occur during
	// this wait, so the result of this query is never used as authorization proof.
	_, err = q.LockHealthFinancePolicyGrants(ctx, sqlcgen.LockHealthFinancePolicyGrantsParams{
		TenantID: rc.TenantID, MembershipID: rc.MembershipID,
	})
	if err != nil {
		return fmt.Errorf("identity: lock health-finance policy grants: %w", err)
	}
	now, err := q.HealthFinancePolicyAuthorityNow(ctx)
	if err != nil {
		return fmt.Errorf("identity: read health-finance policy clock: %w", err)
	}
	if session.RevokedAt != nil || !now.Before(session.ExpiresAt) || now.Sub(session.LastSeenAt) > a.IdleTimeout {
		return identity.ErrUnauthenticated
	}
	evidence, err := q.RecheckHealthFinancePolicyEvidence(ctx, sqlcgen.RecheckHealthFinancePolicyEvidenceParams{
		TenantID: rc.TenantID, MembershipID: rc.MembershipID, AtTime: now,
	})
	if err != nil {
		return fmt.Errorf("identity: recheck health-finance policy evidence: %w", err)
	}
	if !evidence.MembershipCurrent || !evidence.CanRead ||
		(permission == application.PermissionHealthFinancePolicyDraft && !evidence.CanDraft) ||
		(permission == application.PermissionHealthFinancePolicyPublish && !evidence.CanPublish) {
		return identity.ErrPermissionDenied
	}
	if permission != application.PermissionHealthFinancePolicyRead &&
		(session.StepUpUntil == nil || !now.Before(*session.StepUpUntil)) {
		return identity.ErrStepUpRequired
	}
	return nil
}
