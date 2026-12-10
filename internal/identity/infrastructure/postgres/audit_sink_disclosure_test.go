package identitypg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type failingAuditRecorder struct{ err error }

func (r failingAuditRecorder) Record(context.Context, pgx.Tx, audit.Event) error { return r.err }
func (r failingAuditRecorder) RecordAccess(context.Context, pgx.Tx, audit.AccessEvent) error {
	return r.err
}

func TestAuditWriteFailureOmitsDriverDetailFromLog(t *testing.T) {
	const private = "PRIVATE_AUDIT_IDENTIFIER_MARKER"
	h := dbtest.New(t)
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	driverErr := fmt.Errorf("insert audit: %w", &pgconn.PgError{
		Code: "23505", Detail: "Key (identifier)=(" + private + ") already exists",
	})
	sink := NewAuditSink(h.Admin, failingAuditRecorder{err: driverErr}, logger)
	err := sink(context.Background(), audit.Event{ActionCode: "session.login"})
	if !errors.Is(err, driverErr) {
		t.Fatalf("sink changed error propagation: %v", err)
	}
	line := logs.String()
	if strings.Contains(line, private) || !strings.Contains(line, `"msg":"audit: write failed"`) ||
		!strings.Contains(line, `"action":"session.login"`) || !strings.Contains(line, `"error_type":"*fmt.wrapError"`) {
		t.Fatalf("audit write log lost safe context or exposed detail: %s", line)
	}
}

func TestAuditFailureLogOmitsWrappedDetailsForEachOperation(t *testing.T) {
	const private = "PRIVATE_AUDIT_DRIVER_DETAIL_MARKER"
	for _, operation := range []string{"begin", "write", "commit"} {
		t.Run(operation, func(t *testing.T) {
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			logAuditFailure(logger, operation, "session.logout",
				fmt.Errorf("database: %w", &pgconn.PgError{Detail: private}))
			line := logs.String()
			if strings.Contains(line, private) || !strings.Contains(line, `"msg":"audit: `+operation+` failed"`) ||
				!strings.Contains(line, `"action":"session.logout"`) || !strings.Contains(line, `"error_type":"*fmt.wrapError"`) {
				t.Fatalf("unsafe audit %s log: %s", operation, line)
			}
		})
	}
}
