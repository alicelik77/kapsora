package identitypg

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
)

// FiscalActorAuthority resolves a recorded human actor for a synthetic outbox
// action. A browser session captured at approval is never worker authority.
// Locks remain held through the caller's durable synthetic send transaction.
type FiscalActorAuthority struct{ authorizer *application.Authorizer }

func NewFiscalActorAuthority(pool *pgxpool.Pool) *FiscalActorAuthority {
	return &FiscalActorAuthority{authorizer: application.NewAuthorizer(NewAuthorizationRepository(pool), NewSessionStore(pool), nil, nil)}
}

func (a *FiscalActorAuthority) ResolveResponseActorTx(ctx context.Context, tx pgx.Tx, tenant, actor uuid.UUID) (identity.RequestContext, error) {
	if a == nil || a.authorizer == nil || tx == nil || tenant == uuid.Nil || actor == uuid.Nil {
		return identity.RequestContext{}, identity.ErrPermissionDenied
	}
	var membership uuid.UUID
	err := tx.QueryRow(ctx, `SELECT m.id FROM platform.tenant t
	 JOIN iam.tenant_membership m ON m.tenant_id=t.id
	 JOIN iam.actor a ON a.id=m.actor_id
	 WHERE t.id=$1 AND a.id=$2 AND t.status='ACTIVE' AND a.status='ACTIVE' AND a.actor_type='HUMAN'
	 AND m.membership_status='ACTIVE' AND m.valid_period @> clock_timestamp()::date
	 ORDER BY m.id LIMIT 1 FOR SHARE OF t,a,m`, tenant, actor).Scan(&membership)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.RequestContext{}, identity.ErrPermissionDenied
	}
	if err != nil {
		return identity.RequestContext{}, err
	}
	// Lock expired candidates too; evaluate validity only after all waits. Role
	// permissions cannot disappear between this read and the receipt commit.
	rows, err := tx.Query(ctx, `SELECT g.id FROM iam.access_grant g JOIN iam.role r ON r.tenant_id=g.tenant_id AND r.id=g.role_id WHERE g.tenant_id=$1 AND g.tenant_membership_id=$2 ORDER BY g.id FOR SHARE OF g,r`, tenant, membership)
	if err != nil {
		return identity.RequestContext{}, err
	}
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return identity.RequestContext{}, err
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return identity.RequestContext{}, err
	}
	rows, err = tx.Query(ctx, `SELECT rp.permission_code FROM iam.role_permission rp JOIN iam.access_grant g ON g.tenant_id=rp.tenant_id AND g.role_id=rp.role_id WHERE g.tenant_id=$1 AND g.tenant_membership_id=$2 ORDER BY rp.role_id,rp.permission_code FOR SHARE OF rp`, tenant, membership)
	if err != nil {
		return identity.RequestContext{}, err
	}
	for rows.Next() {
		var permission string
		if err = rows.Scan(&permission); err != nil {
			rows.Close()
			return identity.RequestContext{}, err
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return identity.RequestContext{}, err
	}
	return a.authorizer.ResolveTenantContextTx(ctx, tx, identity.Session{ActorID: actor, ActiveTenantID: uuid.NullUUID{UUID: tenant, Valid: true}}, tenant, identity.AppBackoffice, "")
}
