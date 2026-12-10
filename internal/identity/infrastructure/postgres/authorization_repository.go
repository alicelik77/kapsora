package identitypg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// AuthorizationRepository resolves memberships and grants under the RLS rules: membership
// lookups in an actor transaction (policy actor_self_membership, migration 000009), grant
// resolution in the tenant transaction.
type AuthorizationRepository struct {
	pool *pgxpool.Pool
}

// NewAuthorizationRepository returns a repository backed by pool.
func NewAuthorizationRepository(pool *pgxpool.Pool) *AuthorizationRepository {
	return &AuthorizationRepository{pool: pool}
}

var _ application.AuthorizationRepository = (*AuthorizationRepository)(nil)

// FindActiveMembership implements application.AuthorizationRepository.
func (r *AuthorizationRepository) FindActiveMembership(ctx context.Context, actorID, tenantID uuid.UUID) (application.Membership, error) {
	var out application.Membership
	err := db.WithActorTx(ctx, r.pool, actorID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = r.FindActiveMembershipTx(ctx, tx, actorID, tenantID)
		return err
	})
	return out, err
}

func (*AuthorizationRepository) FindActiveMembershipTx(ctx context.Context, tx pgx.Tx, actorID, tenantID uuid.UUID) (application.Membership, error) {
	// CURRENT_DATE is fixed at transaction start. A graph wait may cross the
	// membership's natural expiry, so evaluate the date after the wait.
	var out application.Membership
	err := tx.QueryRow(ctx, `SELECT m.id,m.tenant_id,t.code,t.display_name,t.status,t.default_locale,t.default_time_zone,a.actor_type
		FROM iam.tenant_membership m
		JOIN iam.actor a ON a.id=m.actor_id
		JOIN platform.tenant t ON t.id=m.tenant_id
		WHERE m.actor_id=$1 AND m.tenant_id=$2 AND m.membership_status='ACTIVE'
		AND m.valid_period @> clock_timestamp()::date AND t.status='ACTIVE'`, actorID, tenantID).
		Scan(&out.ID, &out.Tenant.ID, &out.Tenant.Code, &out.Tenant.DisplayName,
			&out.Tenant.Status, &out.Tenant.DefaultLocale, &out.Tenant.DefaultTimeZone, &out.ActorType)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.Membership{}, application.ErrNoMembership
	}
	if err != nil {
		return application.Membership{}, fmt.Errorf("identity: find membership: %w", err)
	}
	return out, nil
}

// ListMemberships implements application.AuthorizationRepository.
func (r *AuthorizationRepository) ListMemberships(ctx context.Context, actorID uuid.UUID) ([]application.Membership, error) {
	var out []application.Membership
	err := db.WithActorTx(ctx, r.pool, actorID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := sqlcgen.New(tx).ListMembershipsForActor(ctx, actorID)
		if err != nil {
			return fmt.Errorf("identity: list memberships: %w", err)
		}
		out = make([]application.Membership, 0, len(rows))
		for _, row := range rows {
			out = append(out, application.Membership{ID: row.ID, ActorType: identity.ActorType(row.ActorType), Tenant: application.TenantSummary{
				ID: row.TenantID, Code: row.Code, DisplayName: row.DisplayName, Status: row.Status,
				DefaultLocale: row.DefaultLocale, DefaultTimeZone: row.DefaultTimeZone,
			}})
		}
		return nil
	})
	return out, err
}

// ResolveGrants implements application.AuthorizationRepository.
func (r *AuthorizationRepository) ResolveGrants(ctx context.Context, tenantID, membershipID uuid.UUID) (application.Grants, error) {
	var out application.Grants
	err := db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: tenantID}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = r.ResolveGrantsTx(ctx, tx, tenantID, membershipID)
		return err
	})
	return out, err
}

func (*AuthorizationRepository) ResolveGrantsTx(ctx context.Context, tx pgx.Tx, tenantID, membershipID uuid.UUID) (application.Grants, error) {
	rows, err := sqlcgen.New(tx).ListGrantsForMembership(ctx, sqlcgen.ListGrantsForMembershipParams{TenantID: tenantID, TenantMembershipID: membershipID})
	if err != nil {
		return application.Grants{}, fmt.Errorf("identity: list grants: %w", err)
	}
	var out application.Grants
	var last uuid.UUID
	for _, row := range rows {
		if len(out.Items) == 0 || row.ID != last {
			out.Items = append(out.Items, application.Grant{Scope: identity.Scope{Type: row.ScopeType, ID: row.ScopeID}})
			last = row.ID
		}
		if row.PermissionCode != nil {
			g := &out.Items[len(out.Items)-1]
			g.Permissions = append(g.Permissions, *row.PermissionCode)
		}
	}
	return out, nil
}
