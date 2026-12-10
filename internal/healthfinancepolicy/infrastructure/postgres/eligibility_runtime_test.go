package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestHistoricalDateAcceptedCivilAndDST(t *testing.T) {
	for _, tc := range []struct {
		service, command string
		days             int
		accepted         bool
	}{
		{"2026-03-29", "2026-04-08", 10, true},
		{"2026-03-28", "2026-04-08", 10, false},
		{"2026-11-01", "2026-11-11", 10, true},
		{"2026-10-31", "2026-11-11", 10, false},
		{"2026-11-11", "2026-11-11", 0, true},
		{"2026-11-10", "2026-11-11", 0, false},
		{"2026-11-12", "2026-11-11", 0, true}, // future dates retain legacy handling
	} {
		if got := historicalDateAccepted(tc.service, tc.command, tc.days); got != tc.accepted {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// The UTC instant is the next day, but it is still the tenant's D-10.
	serviceAt := time.Date(2026, 3, 29, 3, 30, 0, 0, time.UTC)
	commandAt := time.Date(2026, 4, 8, 12, 0, 0, 0, time.UTC)
	day, command := eligibilityCivilDays(serviceAt, commandAt, zone)
	if day != "2026-03-29" || command != "2026-04-08" {
		t.Fatalf("wrong civil dates: %s %s", day, command)
	}
	if !historicalDateAccepted(day, command, 10) {
		t.Fatal("tenant-local D-10 rejected across spring DST")
	}
}

func TestPublishedHistoricalEligibilityPolicy(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ELIG_HISTORY")
	payer := h.CreateTenantOrganization(tenant, "Historical payer", "PAYER")
	// The relationship's valid_period defaults to daterange(CURRENT_DATE, NULL), which
	// would not cover the fixed command day below on any later wall-clock day. Pin it so
	// the payer-scope check is evaluated against a validity the fixture controls.
	h.AdminExec(`UPDATE directory.tenant_organization SET valid_period = daterange('2026-01-01', NULL, '[)')
		WHERE tenant_id = $1 AND id = $2`, tenant, payer)
	maker := policyCaller(h, tenant, "historical_eligibility_maker")
	checker := policyCaller(h, tenant, "historical_eligibility_checker")
	pub := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	resolve := func(day string, p uuid.UUID) (bool, int, string) {
		t.Helper()
		service, _ := time.Parse(time.DateOnly, day)
		var active bool
		var days int
		var scope string
		err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			d, err := (EligibilityHistoricalPolicyResolver{}).ResolveHistorical(ctx, tx, tenant, p, service, now)
			active, days, scope = d.Active, d.Days, d.Scope
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return active, days, scope
	}
	if active, _, _ := resolve("2026-11-01", payer); active {
		t.Fatal("unconfigured policy active")
	}
	content := func(scope domain.Scope, p uuid.UUID, value, key string) uuid.UUID {
		t.Helper()
		r, err := pub.CreateContent(context.Background(), maker, application.CreateContentCommand{
			Content: application.ContentInput{Key: domain.EligibilityHistoricalLookbackDays, Scope: scope, PayerID: p, Value: value},
			Key:     key, ReasonCode: "OPERATING_REQUIREMENT"})
		if err != nil {
			t.Fatal(err)
		}
		return r.ContentVersionID
	}
	tenantZero := content(domain.Tenant, uuid.Nil, "0", "eligibility-zero-content-001")
	payerTen := content(domain.Payer, payer, "10", "eligibility-ten-content-001")
	submitted, err := pub.SubmitSchedule(context.Background(), maker, application.SubmitScheduleCommand{
		Entries: []application.IntervalInput{
			{ContentVersionID: tenantZero, From: "2026-01-01"},
			{ContentVersionID: payerTen, From: "2026-01-01"},
		}, Key: "eligibility-history-schedule-001", ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pub.PublishSchedule(context.Background(), checker, application.PublishScheduleCommand{
		ScheduleID: submitted.ScheduleRevisionID, Key: "eligibility-history-publish-001", ReasonCode: "OPERATING_REQUIREMENT"}); err != nil {
		t.Fatal(err)
	}
	if active, days, scope := resolve("2026-11-01", payer); !active || days != 10 || scope != "payer" {
		t.Fatalf("payer D-10: active=%v days=%d scope=%s", active, days, scope)
	}
	if active, days, scope := resolve("2026-11-01", uuid.Nil); !active || days != 0 || scope != "tenant" {
		t.Fatalf("configured zero: active=%v days=%d scope=%s", active, days, scope)
	}
}
