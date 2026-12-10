package application_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/platform/outbox"
	"github.com/celikbros/kapsora/internal/report/application"
	"github.com/celikbros/kapsora/internal/report/domain"
	reportpg "github.com/celikbros/kapsora/internal/report/infrastructure/postgres"
)

type failingExportDocuments struct{ application.Documents }

type failingScheduledReportRepo struct{ application.Repository }

func privateReportError(marker string) error {
	return fmt.Errorf("report dependency failed: %w", &pgconn.PgError{
		Code: "XX000", Message: marker, Detail: marker,
	})
}

func (failingScheduledReportRepo) ReconciliationCurrencies(context.Context, pgx.Tx, uuid.UUID, time.Time, time.Time) ([]string, error) {
	return nil, privateReportError("SYNTHETIC_REPORT_SCHEDULED_ROW_MARKER")
}

func (failingScheduledReportRepo) ListExpiredExports(context.Context, pgx.Tx, uuid.UUID, time.Time, int) ([]application.ExpiringExport, error) {
	return nil, privateReportError("SYNTHETIC_REPORT_SCHEDULED_ROW_MARKER")
}

func (failingExportDocuments) Store(context.Context, uuid.UUID, application.RenderedFile) (uuid.UUID, error) {
	return uuid.Nil, privateReportError("SYNTHETIC_REPORT_OBJECT_STORE_TOKEN_MARKER")
}

func TestExportRenderFailureOmitsPrivateDetailAndPersistsCode(t *testing.T) {
	if !strings.Contains(privateReportError("SYNTHETIC_REPORT_OBJECT_STORE_TOKEN_MARKER").Error(), "SYNTHETIC_REPORT_OBJECT_STORE_TOKEN_MARKER") {
		t.Fatal("synthetic storage error would not reach the prior raw-error log")
	}
	f := newFixture(t)
	ctx, cancel := f.ctx()
	defer cancel()
	export, err := f.reports.CreateExport(ctx, f.readerRC(), application.NewExportInput{
		Kind: domain.KindSettlements, Format: domain.FormatCSV,
	})
	if err != nil {
		t.Fatalf("create export: %v", err)
	}
	var logs strings.Builder
	worker, err := application.New(application.Deps{
		Pool: f.h.App, Repo: reportpg.New(), Documents: failingExportDocuments{},
		Audit: auditpg.New(), Logger: slog.New(slog.NewJSONHandler(&logs, nil)),
		Now: func() time.Time { return fixtureNow },
	})
	if err != nil {
		t.Fatalf("create worker: %v", err)
	}
	payload, err := json.Marshal(map[string]any{"exportId": export.ID})
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	if err := worker.HandleExportRequested(ctx, outbox.Delivery{
		TenantID: uuid.NullUUID{UUID: f.tenant, Valid: true}, Payload: payload,
	}); err != nil {
		t.Fatalf("record failed export: %v", err)
	}
	if strings.Contains(logs.String(), "SYNTHETIC_REPORT_OBJECT_STORE_TOKEN_MARKER") {
		t.Fatal("object-store detail escaped into export worker diagnostics")
	}
	if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) ||
		!strings.Contains(logs.String(), `"operation":"report.export.render"`) {
		t.Fatalf("bounded worker diagnostic fields missing: %s", logs.String())
	}
	failed, err := f.reports.GetExport(ctx, f.readerRC(), export.ID, false)
	if err != nil {
		t.Fatalf("read failed export: %v", err)
	}
	if failed.Status != domain.ExportFailed || failed.FailureCode == nil || *failed.FailureCode != "RENDER_FAILED" {
		t.Fatalf("failure projection changed: status %s code %v", failed.Status, failed.FailureCode)
	}
	if n := f.count(t, `SELECT count(*) FROM audit.event WHERE tenant_id = $1
		AND resource_id = $2 AND action_code = 'report.export.failed'`, f.tenant, export.ID); n != 1 {
		t.Fatalf("failed export wrote %d audit events, want one", n)
	}
}

func TestScheduledReportFailuresOmitDriverDetail(t *testing.T) {
	if !strings.Contains(privateReportError("SYNTHETIC_REPORT_SCHEDULED_ROW_MARKER").Error(), "SYNTHETIC_REPORT_SCHEDULED_ROW_MARKER") {
		t.Fatal("synthetic scheduled error would not reach the prior raw-error log")
	}
	f := newFixture(t)
	var logs strings.Builder
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: failingScheduledReportRepo{Repository: reportpg.New()},
		Logger: slog.New(slog.NewJSONHandler(&logs, nil)),
	})
	if err != nil {
		t.Fatalf("create scheduled service: %v", err)
	}
	ctx, cancel := f.ctx()
	defer cancel()
	if _, err := svc.Reconcile(ctx, fixtureNow); err != nil {
		t.Fatalf("reconciliation sweep: %v", err)
	}
	if _, err := svc.ExpireExports(ctx, fixtureNow); err != nil {
		t.Fatalf("expiry sweep: %v", err)
	}
	if strings.Contains(logs.String(), "SYNTHETIC_REPORT_SCHEDULED_ROW_MARKER") {
		t.Fatal("driver detail escaped into scheduled report diagnostics")
	}
	for _, operation := range []string{"report.reconcile", "report.export.expire"} {
		if !strings.Contains(logs.String(), `"operation":"`+operation+`"`) {
			t.Fatalf("missing %s diagnostic: %s", operation, logs.String())
		}
	}
	if strings.Count(logs.String(), `"error_type":"*fmt.wrapError"`) != 2 {
		t.Fatalf("scheduled error classes missing: %s", logs.String())
	}
}
