package application

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type failingClaimDenialAudit struct {
	audit.NopRecorder
	seen *audit.AccessEvent
}

func (a *failingClaimDenialAudit) RecordAccess(_ context.Context, _ pgx.Tx, ev audit.AccessEvent) error {
	a.seen = &ev
	return fmt.Errorf("write denied access: %w", &pgconn.PgError{
		Code: "XX000", Detail: "SYNTHETIC_CLAIM_ACCESS_REASON_MARKER",
	})
}

func TestDeniedClaimAuditFailureOmitsReasonFromDiagnostics(t *testing.T) {
	h := dbtest.New(t)
	const marker = "SYNTHETIC_CLAIM_ACCESS_REASON_MARKER"
	var logs strings.Builder
	recorder := &failingClaimDenialAudit{}
	s := &Service{pool: h.App, audit: recorder, logger: slog.New(slog.NewJSONHandler(&logs, nil))}
	rc := identity.RequestContext{TenantID: uuid.New(), Principal: identity.Principal{ActorID: uuid.New()}}
	s.recordDenial(t.Context(), rc, uuid.New(), uuid.New(), AccessRequest{
		PurposeCode: "TREATMENT", ReasonText: marker,
	})

	if recorder.seen == nil || recorder.seen.Outcome != audit.OutcomeDenied || recorder.seen.ReasonText != marker {
		t.Fatal("denied claim access was not offered to the audit recorder with its intended reason")
	}
	if strings.Contains(logs.String(), marker) {
		t.Fatal("failed denied-claim audit copied the clinical reason to logs")
	}
	if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) {
		t.Fatalf("safe error class missing: %s", logs.String())
	}
}
