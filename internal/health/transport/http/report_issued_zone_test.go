package healthhttp_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/health/domain"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// "Rapor tarihi gelecekte olamaz" is counted on the tenant's calendar. At 21:30 UTC on 10
// December it is 00:30 on 11 December in Istanbul, so a report issued on the 11th may be
// written there, while a tenant counting in UTC is still on the 10th and refuses it. Both
// the create and the draft patch path are asked.
func TestReportIssueDateIsJudgedOnTheTenantCalendarDay(t *testing.T) {
	s := newServer(t)
	cursors, err := httpx.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	at := time.Date(2026, time.December, 10, 21, 30, 0, 0, time.UTC)
	svc, err := application.New(application.Deps{
		Pool: s.h.App, Repo: healthpg.New(), Reports: healthpg.NewReports(),
		StayRepo: healthpg.NewStays(), WorkItems: healthpg.NewWorkItems(logger),
		Audit: auditpg.New(), Cursors: cursors, Logger: logger,
		Now: func() time.Time { return at },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	day := func(d int) *time.Time {
		v := time.Date(2026, time.December, d, 0, 0, 0, 0, time.UTC)
		return &v
	}
	validTo := time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC)
	subtype, summary, provider := reportSubtype, reportSummary, s.provider
	input := func(issued *time.Time) application.NewReportInput {
		return application.NewReportInput{
			PersonID: s.person, ReportType: reportType, ReportSubtype: &subtype,
			IssuingProviderOrganizationID: &provider, IssuedAt: issued, ValidFrom: issued,
			ValidTo: &validTo, ClinicalSummary: &summary,
		}
	}
	issuedRefused := func(err error) bool {
		var ve *domain.ValidationError
		if !errors.As(err, &ve) {
			return false
		}
		for _, f := range ve.Fields {
			if f.Field == "issuedAt" && f.Code == "RANGE" {
				return true
			}
		}
		return false
	}

	istanbul := reviewerContext(s)
	istanbul.Permissions[application.PermissionReportManage] = struct{}{}
	istanbul.TimeZone = "Europe/Istanbul"
	created, err := svc.CreateReport(ctx, istanbul, input(day(11)))
	if err != nil {
		t.Fatalf("Istanbul, issued 2026-12-11 at 00:30 local: %v", err)
	}
	if got := created.Report.IssuedAt.Format(time.DateOnly); got != "2026-12-11" {
		t.Fatalf("stored issue date = %s, want 2026-12-11", got)
	}
	if _, err := svc.CreateReport(ctx, istanbul, input(day(12))); !issuedRefused(err) {
		t.Fatalf("Istanbul, issued 2026-12-12 at 00:30 local: err = %v, want issuedAt RANGE", err)
	}
	if _, err := svc.PatchReportDraft(ctx, istanbul, created.Report.ID, input(day(12)),
		created.Report.RowVersion); !issuedRefused(err) {
		t.Fatalf("Istanbul patch to 2026-12-12: err = %v, want issuedAt RANGE", err)
	}
	if _, err := svc.PatchReportDraft(ctx, istanbul, created.Report.ID, input(day(11)),
		created.Report.RowVersion); err != nil {
		t.Fatalf("Istanbul patch keeping 2026-12-11: %v", err)
	}

	utc := reviewerContext(s)
	utc.Permissions[application.PermissionReportManage] = struct{}{}
	utc.TimeZone = "UTC"
	if _, err := svc.CreateReport(ctx, utc, input(day(11))); !issuedRefused(err) {
		t.Fatalf("UTC, issued 2026-12-11 at 21:30 on 2026-12-10: err = %v, want issuedAt RANGE", err)
	}
}
