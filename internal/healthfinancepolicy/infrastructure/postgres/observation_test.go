package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestInvoiceObservationNoHeadAndPublishedEmpty(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SHADOW_EMPTY")
	invoice := uuid.New()
	input := application.InvoiceObservation{TenantID: tenant, InvoiceID: invoice, BusinessDate: "2026-03-17", Currency: "TRY", ActualTolerance: "0.01", ActualRequiresImage: true}
	check := func(want string, revision uuid.UUID) {
		t.Helper()
		if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			input.Tx = tx
			got, err := (InvoiceObserver{}).ObserveInvoice(ctx, input)
			if err != nil {
				return err
			}
			if got.Status != want || got.RevisionID != revision {
				t.Fatalf("status/revision = %s/%s; want %s/%s", got.Status, got.RevisionID, want, revision)
			}
			if got.AuditDetail()["policy_shadow_actual_origin"] != "legacy_runtime" {
				t.Fatal("lost applied legacy origin")
			}
			if want == "compared" && (got.Tolerance.Decision.Provenance.Origin != "application_default" || !got.Equal) {
				t.Fatalf("empty published revision did not resolve defaults: %+v", got)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check("no_published_head", uuid.Nil)
	maker := policyCaller(h, tenant, "hf_shadow_maker")
	checker := policyCaller(h, tenant, "hf_shadow_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	submitted, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "shadow-empty-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "shadow-empty-publish-001")); err != nil {
		t.Fatal(err)
	}
	check("compared", submitted.ScheduleRevisionID)
}

// A real PostgreSQL error aborts the nested transaction. Rollback to its savepoint must
// restore the outer transaction so the invoice's remaining writes can still proceed.
type failingHeadTx struct {
	pgx.Tx
	failHead bool
}

type failedCleanupTx struct{ failingHeadTx }

func (t *failedCleanupTx) Begin(ctx context.Context) (pgx.Tx, error) {
	sp, err := t.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &failedRollbackSavepoint{failingHeadTx: failingHeadTx{Tx: sp, failHead: true}}, nil
}

type failedRollbackSavepoint struct{ failingHeadTx }

func (t *failedRollbackSavepoint) Rollback(context.Context) error {
	return errors.New("synthetic savepoint cleanup failure")
}

type headChangeTx struct {
	pgx.Tx
	beforeHydrate func()
}

func (t *headChangeTx) Begin(ctx context.Context) (pgx.Tx, error) {
	sp, err := t.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &headChangeTx{Tx: sp, beforeHydrate: t.beforeHydrate}, nil
}
func (t *headChangeTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if t.beforeHydrate != nil && strings.Contains(sql, "FROM platform.health_finance_policy_schedule s WHERE") {
		hook := t.beforeHydrate
		t.beforeHydrate = nil
		hook()
	}
	return t.Tx.QueryRow(ctx, sql, args...)
}

func (t *failingHeadTx) Begin(ctx context.Context) (pgx.Tx, error) {
	sp, err := t.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &failingHeadTx{Tx: sp, failHead: true}, nil
}
func (t *failingHeadTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if t.failHead {
		t.failHead = false
		return t.Tx.QueryRow(ctx, `SELECT * FROM platform.shadow_missing_relation`)
	}
	return t.Tx.QueryRow(ctx, sql, args...)
}

func TestInvoiceObservationSavepointRecoversSQLFailure(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SHADOW_SAVEPOINT")
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (InvoiceObserver{}).ObserveInvoice(ctx, application.InvoiceObservation{Tx: &failingHeadTx{Tx: tx}, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-03-17", Currency: "TRY", ActualTolerance: "0.01", ActualRequiresImage: true})
		if err != nil {
			return err
		}
		if got.Status != "unavailable" || got.Code != "shadow_read_unavailable" {
			t.Fatalf("SQL failure leaked or mislabeled: %+v", got)
		}
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil {
			t.Fatalf("outer transaction remained aborted: %v", err)
		}
		if one != 1 {
			t.Fatal("outer transaction returned wrong result")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestInvoiceObservationPropagatesFailedSavepointCleanup(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SHADOW_CLEANUP")
	err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		_, err := (InvoiceObserver{}).ObserveInvoice(ctx, application.InvoiceObservation{Tx: &failedCleanupTx{failingHeadTx: failingHeadTx{Tx: tx}}, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-03-17", Currency: "TRY", ActualTolerance: "0.01", ActualRequiresImage: true})
		if err == nil {
			t.Fatal("failed savepoint rollback was ignored")
		}
		return err
	})
	if err == nil {
		t.Fatal("outer transaction accepted an unrecoverable shadow failure")
	}
}

func TestInvoiceObservationPublishedContentMismatchDoesNotChangeActual(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SHADOW_MISMATCH")
	maker := policyCaller(h, tenant, "hf_shadow_content_maker")
	checker := policyCaller(h, tenant, "hf_shadow_content_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	content, err := svc.CreateContent(context.Background(), maker, application.CreateContentCommand{Content: application.ContentInput{Key: domain.AllocationTolerance, Scope: domain.Tenant, Currency: "TRY", Value: "0"}, Key: "shadow-content-create-001", ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, []application.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-03-17", To: "2026-03-18"}}, "shadow-content-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(submitted.ScheduleRevisionID, uuid.Nil, "shadow-content-publish-001")); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (InvoiceObserver{}).ObserveInvoice(ctx, application.InvoiceObservation{Tx: tx, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-03-17", Currency: "TRY", ActualTolerance: "0.01", ActualRequiresImage: true})
		if err != nil {
			return err
		}
		if got.Status != "compared" || got.Equal || got.Tolerance.Equal || !got.RequiresImage.Equal {
			t.Fatalf("comparison mismatch: %+v", got)
		}
		if got.Tolerance.Decision.Provenance.ContentVersionID != content.ContentVersionID || got.RevisionID != submitted.ScheduleRevisionID {
			t.Fatalf("wrong immutable provenance: %+v", got)
		}
		if got.AuditDetail()["policy_shadow_actual_tolerance"] != "0.01" {
			t.Fatal("applied legacy tolerance changed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (InvoiceObserver{}).ObserveInvoice(ctx, application.InvoiceObservation{Tx: tx, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-03-18", Currency: "TRY", ActualTolerance: "0.01", ActualRequiresImage: true})
		if err != nil {
			return err
		}
		if got.Status != "compared" || !got.Equal || got.Tolerance.Decision.Provenance.ContentVersionID != uuid.Nil || got.RevisionID != submitted.ScheduleRevisionID {
			t.Fatalf("half-open end did not use published default: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestInvoiceObservationPayerContextIsTenantScoped(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SHADOW_PAYER")
	foreign := h.CreateTenant("HF_SHADOW_FOREIGN")
	payer := h.CreateTenantOrganization(tenant, "Shadow payer", "PAYER")
	nonPayer := h.CreateTenantOrganization(tenant, "Shadow provider", "PROVIDER")
	otherPayer := h.CreateTenantOrganization(foreign, "Foreign payer", "PAYER")
	for _, tc := range []struct {
		name  string
		payer uuid.UUID
		want  string
	}{
		{"valid", payer, "no_published_head"},
		{"missing", uuid.New(), "unavailable"},
		{"non_payer", nonPayer, "unavailable"},
		{"foreign", otherPayer, "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
				got, err := (InvoiceObserver{}).ObserveInvoice(ctx, application.InvoiceObservation{Tx: tx, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-03-17", Currency: "TRY", PayerID: tc.payer, ActualTolerance: "0.01", ActualRequiresImage: true})
				if err != nil {
					return err
				}
				if got.Status != tc.want {
					t.Fatalf("payer %s: %s/%s, want %s", tc.name, got.Status, got.Code, tc.want)
				}
				if tc.want == "unavailable" && got.Code != "shadow_payer_invalid" {
					t.Fatalf("payer error leaked: %s", got.Code)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInvoiceObservationInventoryRedactsAndNeverAttributesChangedRow(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SHADOW_INVENTORY")
	maker := policyCaller(h, tenant, "hf_inventory_maker")
	checker := policyCaller(h, tenant, "hf_inventory_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	schedule, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "shadow-inventory-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(schedule.ScheduleRevisionID, uuid.Nil, "shadow-inventory-publish-001")); err != nil {
		t.Fatal(err)
	}
	const secret = "private-shadow-setting-value"
	for _, tc := range []struct {
		name, value, status string
		sensitive           bool
		match               bool
	}{
		{"sensitive", `"` + secret + `"`, "unsupported_representation", true, false},
		{"unsupported", `{"bad":"` + secret + `"}`, "unsupported_representation", false, false},
		{"null", `null`, "invalid_value", false, false},
		{"changed", `"0.02"`, "valid_legacy", false, false},
		{"matching", `"0.01"`, "valid_legacy", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json,is_sensitive) VALUES($1,$2,$3::jsonb,$4) ON CONFLICT(tenant_id,setting_key) DO UPDATE SET value_json=excluded.value_json,is_sensitive=excluded.is_sensitive`, tenant, domain.AllocationTolerance, tc.value, tc.sensitive)
			if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
				got, err := (InvoiceObserver{}).ObserveInvoice(ctx, application.InvoiceObservation{Tx: tx, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-03-17", Currency: "TRY", ActualTolerance: "0.01", ActualRequiresImage: true})
				if err != nil {
					return err
				}
				if got.Status != "compared" || string(got.Tolerance.Inventory.Status) != tc.status || got.Tolerance.LegacyObservedMatchesActual != tc.match {
					t.Fatalf("inventory classification: %+v", got.Tolerance)
				}
				for _, v := range got.AuditDetail() {
					if s, ok := v.(string); ok && s == secret {
						t.Fatal("raw sensitive value reached audit")
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInvoiceObservationHydratesCapturedHeadAfterPublicationMoves(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_SHADOW_CAPTURE")
	maker := policyCaller(h, tenant, "hf_capture_maker")
	checker := policyCaller(h, tenant, "hf_capture_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	old, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "shadow-capture-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(old.ScheduleRevisionID, uuid.Nil, "shadow-capture-publish-001")); err != nil {
		t.Fatal(err)
	}
	content, err := svc.CreateContent(context.Background(), maker, application.CreateContentCommand{Content: application.ContentInput{Key: domain.AllocationTolerance, Scope: domain.Tenant, Currency: "TRY", Value: "0"}, Key: "shadow-capture-content-001", ReasonCode: "OPERATING_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(old.ScheduleRevisionID, []application.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-01-01"}}, "shadow-capture-submit-002"))
	if err != nil {
		t.Fatal(err)
	}
	hookCalled := false
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		hook := func() {
			hookCalled = true
			if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(next.ScheduleRevisionID, old.ScheduleRevisionID, "shadow-capture-publish-002")); err != nil {
				t.Fatalf("move head during hydration: %v", err)
			}
		}
		got, err := (InvoiceObserver{}).ObserveInvoice(ctx, application.InvoiceObservation{Tx: &headChangeTx{Tx: tx, beforeHydrate: hook}, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-03-17", Currency: "TRY", ActualTolerance: "0.01", ActualRequiresImage: true})
		if err != nil {
			return err
		}
		if !hookCalled || got.Status != "compared" || got.RevisionID != old.ScheduleRevisionID || !got.Equal {
			t.Fatalf("observer retargeted moved head: %+v hook=%v", got, hookCalled)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	view, err := svc.ReadHead(context.Background(), checker)
	if err != nil || view.Schedule.RevisionID != next.ScheduleRevisionID {
		t.Fatalf("head did not actually move: %+v %v", view, err)
	}
}

func TestInvoiceObservationCannotReadForeignHeadThroughTenantRLS(t *testing.T) {
	h := dbtest.New(t)
	tenantA := h.CreateTenant("HF_SHADOW_RLS_A")
	tenantB := h.CreateTenant("HF_SHADOW_RLS_B")
	maker := policyCaller(h, tenantB, "hf_rls_maker")
	checker := policyCaller(h, tenantB, "hf_rls_checker")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	schedule, err := svc.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, nil, "shadow-rls-submit-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishSchedule(context.Background(), checker, policyPublish(schedule.ScheduleRevisionID, uuid.Nil, "shadow-rls-publish-001")); err != nil {
		t.Fatal(err)
	}
	if err := h.AppTx(tenantA, func(ctx context.Context, tx pgx.Tx) error {
		got, err := (InvoiceObserver{}).ObserveInvoice(ctx, application.InvoiceObservation{Tx: tx, TenantID: tenantB, InvoiceID: uuid.New(), BusinessDate: "2026-03-17", Currency: "TRY", ActualTolerance: "0.01", ActualRequiresImage: true})
		if err != nil {
			return err
		}
		if got.RevisionID != uuid.Nil || got.Status != "no_published_head" {
			t.Fatalf("tenant A read tenant B head: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
