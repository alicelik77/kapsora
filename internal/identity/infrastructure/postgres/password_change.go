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
)

// lockActorCredential establishes the common actor -> credential order used by
// password change and login session creation. Actor FOR UPDATE also serializes
// session inserts through the session actor foreign key.
func lockActorCredential(ctx context.Context, tx pgx.Tx, actorID uuid.UUID) (application.ActorStatus, string, time.Time, error) {
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM iam.actor WHERE id=$1 FOR UPDATE`, actorID).Scan(&status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", time.Time{}, application.ErrInvalidCredentials
		}
		return "", "", time.Time{}, fmt.Errorf("identity: lock actor: %w", err)
	}
	var hash string
	var lockedUntil *time.Time
	if err := tx.QueryRow(ctx, `SELECT password_hash,locked_until FROM iam.credential WHERE actor_id=$1 FOR UPDATE`, actorID).Scan(&hash, &lockedUntil); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", time.Time{}, application.ErrInvalidCredentials
		}
		return "", "", time.Time{}, fmt.Errorf("identity: lock credential: %w", err)
	}
	return application.ActorStatus(status), hash, derefTime(lockedUntil), nil
}

// effectiveAuthNow is read after the relevant row locks. PostgreSQL's statement
// clock would otherwise be captured before a lock wait; the injected clock keeps
// controlled tests and application policy on the same time line.
func effectiveAuthNow(ctx context.Context, tx pgx.Tx, now func() time.Time) (time.Time, error) {
	var dbNow time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&dbNow); err != nil {
		return time.Time{}, fmt.Errorf("identity: read transaction time: %w", err)
	}
	current := now()
	if dbNow.After(current) {
		current = dbNow
	}
	return current, nil
}

// ChangePasswordPreservingSession commits the credential update and other-session
// revocation together, leaving every column of the still-valid caller row intact.
func (r *CredentialRepository) ChangePasswordPreservingSession(ctx context.Context, actorID uuid.UUID, callerID, expectedHash, nextHash string, now func() time.Time, policy domain.Policy, lockout domain.Lockout) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("identity: begin password change: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	status, currentHash, lockedUntil, err := lockActorCredential(ctx, tx, actorID)
	if err != nil {
		return err
	}
	if status != application.ActorActive && status != application.ActorInvited {
		return application.ErrActorSuspended
	}
	if currentHash != expectedHash {
		return application.ErrInvalidCredentials
	}
	var callerActor uuid.UUID
	var lastSeen, expires time.Time
	if err := tx.QueryRow(ctx, `SELECT actor_id,last_seen_at,expires_at FROM iam.session WHERE id_hash=$1 AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, domain.TokenHash(callerID)).Scan(&callerActor, &lastSeen, &expires); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.ErrSessionNotFound
		}
		return fmt.Errorf("identity: lock caller session: %w", err)
	}
	if callerActor != actorID {
		return identity.ErrSessionNotFound
	}
	current, err := effectiveAuthNow(ctx, tx, now)
	if err != nil {
		return err
	}
	if lockout.IsLocked(lockedUntil, current) {
		return application.ErrAccountLocked
	}
	if policy.Evaluate(identity.Session{LastSeenAt: lastSeen, ExpiresAt: expires}, current) != domain.StatusActive {
		return identity.ErrSessionNotFound
	}
	if _, err := tx.Exec(ctx, `UPDATE iam.credential SET password_hash=$2,password_updated_at=$3,must_change_password=false,failed_attempts=0,locked_until=NULL WHERE actor_id=$1`, actorID, nextHash, current); err != nil {
		return fmt.Errorf("identity: update password: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM iam.session WHERE actor_id=$1 AND id_hash<>$2`, actorID, domain.TokenHash(callerID)); err != nil {
		return fmt.Errorf("identity: revoke other sessions: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("identity: commit password change: %w", err)
	}
	return nil
}
