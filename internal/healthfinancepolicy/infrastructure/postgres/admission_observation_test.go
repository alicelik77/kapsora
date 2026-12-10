package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func admissionInput(tenant uuid.UUID, tx pgx.Tx) application.AdmissionObservation {
	return application.AdmissionObservation{Tx: tx, TenantID: tenant, StayID: uuid.New(), AdmissionAt: time.Date(2026, 3, 17, 12, 0, 0, 0, time.UTC), Now: time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC), ActualBackdateDays: 3, ActualFutureDays: 30}
}

func TestAdmissionObservationNoHeadDefaultsIsolationAndZone(t *testing.T) {
	h := dbtest.New(t)
	a := h.CreateTenant("HF_ADM_A")
	b := h.CreateTenant("HF_ADM_B")
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json) VALUES($1,$2,'8'::jsonb)`, b, domain.BackdateDays)
	check := func(tenant uuid.UUID, want string, revision uuid.UUID) {
		t.Helper()
		if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			got, err := (AdmissionObserver{}).ObserveAdmission(ctx, admissionInput(tenant, tx))
			if err != nil {
				return err
			}
			if got.Status != want || got.RevisionID != revision {
				t.Fatalf("status/revision: %s/%s", got.Status, got.RevisionID)
			}
			if want == "compared" && (got.Backdate.Decision.Value.Integer != 3 || got.Future.Decision.Value.Integer != 30) {
				t.Fatalf("defaults: %+v", got)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check(a, "no_published_head", uuid.Nil)
	maker := policyCaller(h, a, "hf_adm_maker")
	checker := policyCaller(h, a, "hf_adm_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	submitted, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "admission-schedule-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.PublishSchedule(context.Background(), checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "admission-schedule-publish-001")); err != nil {
		t.Fatal(err)
	}
	check(a, "compared", submitted.ScheduleRevisionID)
	check(b, "no_published_head", uuid.Nil)
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Local' WHERE id=$1`, a)
	if err := h.AppTx(a, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (AdmissionObserver{}).ObserveAdmission(ctx, admissionInput(a, tx))
		if err != nil {
			return err
		}
		if got.Status != "unavailable" || got.Code != "shadow_zone_invalid" {
			t.Fatalf("invalid zone: %+v", got)
		}
		if _, ok := got.AuditDetail()["policy_shadow_tenant_zone"]; ok {
			t.Fatal("invalid raw zone leaked")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionObservationSensitiveSnapshotAndSavepoint(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADM_SENSITIVE")
	maker := policyCaller(h, tenant, "hf_adm_sensitive_maker")
	checker := policyCaller(h, tenant, "hf_adm_sensitive_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	submitted, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "admission-sensitive-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.PublishSchedule(context.Background(), checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "admission-sensitive-publish-001")); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json,is_sensitive) VALUES($1,$2,'"private-scalar"'::jsonb,true)`, tenant, domain.BackdateDays)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (AdmissionObserver{}).ObserveAdmission(ctx, admissionInput(tenant, tx))
		if err != nil {
			return err
		}
		if got.Status != "compared" || !got.Backdate.Inventory.Blocker || !got.Future.Inventory.Blocker {
			t.Fatalf("sensitive group: %+v", got)
		}
		detail := got.AuditDetail()
		if _, ok := detail["policy_shadow_fields_equal"]; ok {
			t.Fatal("sensitive comparison emitted")
		}
		if _, ok := detail["policy_shadow_backdate_equal"]; ok {
			t.Fatal("sensitive field equality emitted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := admissionInput(tenant, &failingHeadTx{Tx: tx})
		got, err := (AdmissionObserver{}).ObserveAdmission(ctx, in)
		if err != nil {
			return err
		}
		if got.Status != "unavailable" || got.Code != "shadow_read_unavailable" {
			t.Fatalf("SQL failure: %+v", got)
		}
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil || one != 1 {
			t.Fatalf("outer transaction aborted: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionObservationLocalBoundaryAndCapturedRevision(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADM_BOUNDARY")
	maker := policyCaller(h, tenant, "hf_adm_boundary_maker")
	checker := policyCaller(h, tenant, "hf_adm_boundary_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	first, err := svc.CreateContent(context.Background(), maker, application.CreateContentCommand{Content: application.ContentInput{Key: domain.BackdateDays, Scope: domain.Tenant, Value: "5"}, Key: "admission-content-first-001", ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateContent(context.Background(), maker, application.CreateContentCommand{Content: application.ContentInput{Key: domain.BackdateDays, Scope: domain.Tenant, Value: "8"}, Key: "admission-content-second-001", ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	entries := []application.IntervalInput{{ContentVersionID: first.ContentVersionID, From: "2026-03-17", To: "2026-03-18"}, {ContentVersionID: second.ContentVersionID, From: "2026-03-18", To: "2026-03-19"}}
	old, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, entries, "admission-boundary-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(old.ScheduleRevisionID, uuid.Nil, "admission-boundary-publish-001")); err != nil {
		t.Fatal(err)
	}
	newer, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(old.ScheduleRevisionID, nil, "admission-newer-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		in := admissionInput(tenant, tx)
		in.AdmissionAt = time.Date(2026, 3, 17, 21, 30, 0, 0, time.UTC) // March 18 in Istanbul.
		got, err := (AdmissionObserver{}).ObserveAdmission(ctx, in)
		if err != nil {
			return err
		}
		if got.Status != "compared" || got.AdmissionDay != "2026-03-18" || got.Backdate.Decision.Value.Integer != 8 || got.Backdate.Decision.Provenance.EffectiveFrom != "2026-03-18" {
			t.Fatalf("half-open local boundary: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		changed := false
		wrapper := &headChangeTx{Tx: tx, beforeHydrate: func() {
			changed = true
			if _, e := svc.PublishSchedule(context.Background(), checker, policyPublish(newer.ScheduleRevisionID, old.ScheduleRevisionID, "admission-newer-publish-001")); e != nil {
				t.Fatalf("concurrent publication: %v", e)
			}
		}}
		in := admissionInput(tenant, wrapper)
		in.AdmissionAt = time.Date(2026, 3, 17, 21, 30, 0, 0, time.UTC)
		got, err := (AdmissionObserver{}).ObserveAdmission(ctx, in)
		if err != nil {
			return err
		}
		if !changed || got.RevisionID != old.ScheduleRevisionID || got.Backdate.Decision.Value.Integer != 8 {
			t.Fatalf("captured revision changed: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionObservationLegacySourceDisagreementAndCancellation(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADM_SOURCE")
	maker := policyCaller(h, tenant, "hf_adm_source_maker")
	checker := policyCaller(h, tenant, "hf_adm_source_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	submitted, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "admission-source-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.PublishSchedule(context.Background(), checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "admission-source-publish-001")); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json) VALUES($1,$2,'8'::jsonb)`, tenant, domain.BackdateDays)
	check := func(status application.InventoryStatus, blocked bool) {
		t.Helper()
		if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			got, err := (AdmissionObserver{}).ObserveAdmission(ctx, admissionInput(tenant, tx))
			if err != nil {
				return err
			}
			if got.Status != "compared" || got.Backdate.Inventory.Status != status || got.Backdate.Inventory.Blocker != blocked || got.Backdate.LegacyObservedMatchesActual || got.Backdate.Inventory.RowVersion < 1 {
				t.Fatalf("source classification: %+v", got)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check(application.ValidLegacy, false)
	h.AdminExec(`UPDATE platform.tenant_setting SET value_json='"invalid"'::jsonb WHERE tenant_id=$1 AND setting_key=$2`, tenant, domain.BackdateDays)
	check(application.InvalidValue, true)
	h.AdminExec(`UPDATE platform.tenant_setting SET value_json='null'::jsonb WHERE tenant_id=$1 AND setting_key=$2`, tenant, domain.BackdateDays)
	check(application.InvalidValue, true)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := (AdmissionObserver{}).ObserveAdmission(cancelled, admissionInput(tenant, tx))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation swallowed: %v", err)
		}
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil || one != 1 {
			t.Fatalf("cancelled observer damaged outer transaction: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
