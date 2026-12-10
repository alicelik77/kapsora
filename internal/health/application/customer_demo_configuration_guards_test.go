package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
)

type configurationFailureAudit struct{ audit.Recorder }

func (a configurationFailureAudit) Record(ctx context.Context, tx pgx.Tx, event audit.Event) error {
	if event.ActionCode == "health.admission_service.configure" {
		return errors.New("synthetic configuration audit failure")
	}
	return a.Recorder.Record(ctx, tx, event)
}

func demoConfigurationRC(f *stayFixture) identity.RequestContext {
	return identity.RequestContext{TenantID: f.tenant, MembershipID: uuid.New(),
		Principal:   identity.Principal{ActorID: f.actor},
		Permissions: map[string]struct{}{"program.manage": {}, "platform.tenant_settings.manage": {}}}
}

func TestCustomerDemoConfigurationAuditRollbackPreservesExistingEntries(t *testing.T) {
	f := newStayFixture(t)
	ctx := context.Background()
	otherProgram := uuid.New()
	original := `{"programs":{"` + otherProgram.String() + `":"OTHER_DEMO_NIGHT"}}`
	f.h.AdminExec(`INSERT INTO platform.tenant_setting (tenant_id,setting_key,value_json,is_sensitive)
		VALUES ($1,$2,$3::jsonb,false)`, f.tenant, application.AdmissionServiceSetting, original)
	svc, err := application.New(application.Deps{Pool: f.pool, Repo: healthpg.New(), Reports: healthpg.NewReports(), StayRepo: healthpg.NewStays(),
		Audit: configurationFailureAudit{auditpg.New()}, Now: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	err = svc.ConfigureAdmissionService(ctx, demoConfigurationRC(f), f.program, application.AdmissionServiceCode)
	if err == nil {
		t.Fatal("configuration succeeded despite failed audit")
	}
	var unchanged bool
	if err := f.h.Admin.QueryRow(ctx, `SELECT value_json=$3::jsonb FROM platform.tenant_setting
		WHERE tenant_id=$1 AND setting_key=$2`, f.tenant, application.AdmissionServiceSetting, original).Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("audit rollback changed existing setting: unchanged=%v error=%v", unchanged, err)
	}
	if n := f.count(t, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='health.admission_service.configure'`, f.tenant); n != 0 {
		t.Fatalf("failed configuration left %d business audit rows", n)
	}
	if err := f.health.ConfigureAdmissionService(ctx, demoConfigurationRC(f), f.program, application.AdmissionServiceCode); err != nil {
		t.Fatal(err)
	}
	var retained string
	if err := f.h.Admin.QueryRow(ctx, `SELECT value_json->'programs'->>$3 FROM platform.tenant_setting
		WHERE tenant_id=$1 AND setting_key=$2`, f.tenant, application.AdmissionServiceSetting, otherProgram.String()).Scan(&retained); err != nil || retained != "OTHER_DEMO_NIGHT" {
		t.Fatalf("successful merge lost unrelated entry: %q %v", retained, err)
	}
}

func TestCustomerDemoConfiguredAdmissionRejectsInvalidSettingsBeforeRequest(t *testing.T) {
	f := newStayFixture(t)
	caseID, serviceID := configuredAdmissionFixture(t, f)
	for _, test := range []struct {
		name, setting, mutation string
	}{
		{"malformed", `{"programs":[]}`, ""},
		{"missing service", `{"programs":{"` + f.program.String() + `":"MISSING_DEMO_NIGHT"}}`, ""},
		{"inactive service", `{"programs":{"` + f.program.String() + `":"REVIEW_DEMO_NIGHT"}}`, `UPDATE catalog.service_definition SET active=false WHERE id=$1`},
		{"wrong unit", `{"programs":{"` + f.program.String() + `":"REVIEW_DEMO_NIGHT"}}`, `UPDATE catalog.service_definition SET default_unit_type='COUNT' WHERE id=$1`},
		{"unmapped service", `{"programs":{"` + f.program.String() + `":"INPATIENT_DAY"}}`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			f.h.AdminExec(`UPDATE catalog.service_definition SET active=true,default_unit_type='NIGHT' WHERE id=$1`, serviceID)
			f.h.AdminExec(`INSERT INTO platform.tenant_setting (tenant_id,setting_key,value_json,is_sensitive)
				VALUES ($1,$2,$3::jsonb,false) ON CONFLICT (tenant_id,setting_key) DO UPDATE SET value_json=EXCLUDED.value_json`,
				f.tenant, application.AdmissionServiceSetting, test.setting)
			if test.mutation != "" {
				f.h.AdminExec(test.mutation, serviceID)
			}
			if _, err := f.createStay(t, caseID, 2, f.clock()); err == nil {
				t.Fatal("invalid configured admission created a stay")
			}
			for _, query := range []string{
				`SELECT count(*) FROM health.inpatient_stay WHERE tenant_id=$1`,
				`SELECT count(*) FROM service.service_request WHERE tenant_id=$1`,
				`SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code='inpatient_stay.create'`,
			} {
				if n := f.count(t, query, f.tenant); n != 0 {
					t.Fatalf("invalid admission wrote %d rows", n)
				}
			}
		})
	}
}
