package identitypg

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/identity/application"
)

// NewAuditSink returns an application.AuditSink that writes each authentication event in
// its own short transaction. Login happens before a tenant is chosen, so this is not a
// tenant-bound transaction; audit.event carries a nullable tenant_id for exactly this case.
//
// A failed audit write is logged and swallowed: it must not stop a user from logging out.
func NewAuditSink(pool *pgxpool.Pool, recorder audit.Recorder, logger *slog.Logger) application.AuditSink {
	if logger == nil {
		logger = slog.Default()
	}
	return func(ctx context.Context, ev audit.Event) error {
		tx, err := pool.Begin(ctx)
		if err != nil {
			logAuditFailure(logger, "begin", ev.ActionCode, err)
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()

		if err := recorder.Record(ctx, tx, ev); err != nil {
			logAuditFailure(logger, "write", ev.ActionCode, err)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			logAuditFailure(logger, "commit", ev.ActionCode, err)
			return err
		}
		return nil
	}
}

// A driver error can include SQL values, credentials or submitted identifiers.
// The fixed operation, action code and Go error type identify the failed boundary.
func logAuditFailure(logger *slog.Logger, operation, action string, err error) {
	logger.Error("audit: "+operation+" failed", "action", action, "error_type", fmt.Sprintf("%T", err))
}
