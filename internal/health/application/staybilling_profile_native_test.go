package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/health/application"
)

func TestStayQuantityProfileSupersessionKeepsPublishedContentAndCutsSelection(t *testing.T) {
	f := newStayFixture(t)
	f.health.WithAdmissionConfigAuthority(admissionAuthorityFixture{})
	ctx := context.Background()
	var zone string
	if err := f.h.Admin.QueryRow(ctx, `SELECT default_time_zone FROM platform.tenant WHERE id=$1`, f.tenant).Scan(&zone); err != nil {
		t.Fatal(err)
	}
	maker := admissionConfigRC(f)
	checker := maker
	checker.Principal.ActorID = f.h.CreateActor("stay-billing-checker", "Stay billing checker")
	first, err := f.health.CreateStayQuantityProfile(ctx, maker, application.CreateStayQuantityProfileInput{
		ProgramID: f.program, ServiceDefinitionID: f.definition, Basis: "INCLUSIVE_CIVIL_DAYS",
		TenantZone: zone, SourceReference: "TEST_QUANTITY_POLICY_V1", EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	first, err = f.health.PublishStayQuantityProfile(ctx, checker, first.ID, first.RowVersion)
	if err != nil {
		t.Fatalf("first publish: %v", err)
	}
	cutoff := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	through := time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC)
	next, err := f.health.CreateStayQuantityProfile(ctx, checker, application.CreateStayQuantityProfileInput{
		ProgramID: f.program, ServiceDefinitionID: f.definition, SupersedesProfileID: &first.ID,
		Basis: "EXPLICIT_QUANTITY", TenantZone: zone, SourceReference: "TEST_QUANTITY_POLICY_V2",
		EffectiveFrom: cutoff, EffectiveTo: &through})
	if err != nil {
		t.Fatal(err)
	}
	next, err = f.health.PublishStayQuantityProfile(ctx, maker, next.ID, next.RowVersion)
	if err != nil {
		t.Fatalf("successor publish: %v", err)
	}
	for _, tc := range []struct {
		day  string
		want string
	}{{"2026-06-19", first.ID.String()},
		{"2026-06-20", next.ID.String()}, {"2026-06-25", next.ID.String()}, {"2026-06-26", ""}} {
		var selected string
		err := f.h.Admin.QueryRow(ctx, `SELECT COALESCE((SELECT p.id::text FROM health.stay_quantity_profile p
   WHERE p.tenant_id=$1 AND p.program_id=$2 AND p.service_definition_id=$3
    AND p.status='PUBLISHED' AND p.effective_from<=$4::date
    AND (p.effective_to IS NULL OR p.effective_to>=$4::date)
    AND NOT EXISTS(SELECT 1 FROM health.stay_quantity_profile_supersession sp
     WHERE sp.tenant_id=p.tenant_id AND sp.old_profile_id=p.id AND sp.cutoff_date<=$4::date)), '')`,
			f.tenant, f.program, f.definition, tc.day).Scan(&selected)
		if err != nil || selected != tc.want {
			t.Fatalf("day %s selector=%s want=%s err=%v", tc.day, selected, tc.want, err)
		}
	}
	var originalSource string
	if err := f.h.Admin.QueryRow(ctx, `SELECT source_reference FROM health.stay_quantity_profile WHERE id=$1`, first.ID).Scan(&originalSource); err != nil {
		t.Fatal(err)
	}
	if originalSource != "TEST_QUANTITY_POLICY_V1" {
		t.Fatalf("original content changed: %s", originalSource)
	}
	if _, err := f.h.Admin.Exec(ctx, `UPDATE health.stay_quantity_profile SET source_reference='MUTATED' WHERE id=$1`, first.ID); err == nil {
		t.Fatal("published content mutated")
	}
	unrelated, err := f.health.CreateStayQuantityProfile(ctx, maker, application.CreateStayQuantityProfileInput{
		ProgramID: f.program, ServiceDefinitionID: f.definition, Basis: "EXPLICIT_QUANTITY",
		TenantZone: zone, SourceReference: "OVERLAP", EffectiveFrom: cutoff})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.health.PublishStayQuantityProfile(ctx, checker, unrelated.ID, unrelated.RowVersion); !errors.Is(err, application.ErrStayQuantityProfileInvalid) {
		t.Fatalf("overlap publish=%v", err)
	}
}
