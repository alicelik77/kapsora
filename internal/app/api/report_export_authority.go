package api

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
)

// currentExportContext runs after the export row lock is obtained. A request's
// earlier context can be stale if the row lock waited on another transaction.
func (d identityDeps) currentExportContext(ctx context.Context, original identity.RequestContext) (identity.RequestContext, error) {
	if d.service == nil || d.authz == nil || original.SessionID == "" ||
		original.TenantID == uuid.Nil || original.Principal.ActorID == uuid.Nil {
		return identity.RequestContext{}, identity.ErrUnauthenticated
	}
	session, err := d.service.LoadSession(ctx, original.SessionID)
	if err != nil {
		if errors.Is(err, identity.ErrSessionNotFound) {
			return identity.RequestContext{}, identity.ErrUnauthenticated
		}
		return identity.RequestContext{}, err
	}
	if session.ActorID != original.Principal.ActorID {
		return identity.RequestContext{}, identity.ErrUnauthenticated
	}
	current, err := d.authz.ResolveTenantContext(ctx, session, original.TenantID, original.App, original.RequestID)
	if err != nil {
		if errors.Is(err, identityapp.ErrNoMembership) || errors.Is(err, identityapp.ErrTenantMismatch) {
			return identity.RequestContext{}, identity.ErrUnauthenticated
		}
		return identity.RequestContext{}, err
	}
	if current.SessionID != original.SessionID || current.Principal.ActorID != original.Principal.ActorID ||
		current.TenantID != original.TenantID {
		return identity.RequestContext{}, identity.ErrUnauthenticated
	}
	return current, nil
}

// currentContextTx is the post-lock counterpart of currentExportContext. It
// keeps every identity read on the caller's connection, including at pool size 1.
func (d identityDeps) currentContextTx(ctx context.Context, tx pgx.Tx, original identity.RequestContext) (identity.RequestContext, error) {
	if d.service == nil || d.authz == nil || original.SessionID == "" ||
		original.TenantID == uuid.Nil || original.Principal.ActorID == uuid.Nil {
		return identity.RequestContext{}, identity.ErrPermissionDenied
	}
	session, err := d.service.LoadSessionTx(ctx, tx, original.SessionID)
	if err != nil {
		if errors.Is(err, identity.ErrSessionNotFound) || errors.Is(err, identityapp.ErrActorSuspended) {
			return identity.RequestContext{}, identity.ErrPermissionDenied
		}
		return identity.RequestContext{}, err
	}
	if session.ActorID != original.Principal.ActorID {
		return identity.RequestContext{}, identity.ErrPermissionDenied
	}
	current, err := d.authz.ResolveTenantContextTx(ctx, tx, session, original.TenantID, original.App, original.RequestID)
	if err != nil {
		if errors.Is(err, identityapp.ErrNoMembership) || errors.Is(err, identityapp.ErrTenantMismatch) {
			return identity.RequestContext{}, identity.ErrPermissionDenied
		}
		return identity.RequestContext{}, err
	}
	if current.SessionID != original.SessionID || current.Principal.ActorID != original.Principal.ActorID ||
		current.TenantID != original.TenantID || current.MembershipID != original.MembershipID {
		return identity.RequestContext{}, identity.ErrPermissionDenied
	}
	return current, nil
}
