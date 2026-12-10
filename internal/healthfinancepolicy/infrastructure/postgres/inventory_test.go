package postgres

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/settings"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func TestListLegacySettingsReadsRawJSONMetadataAndOnlyRegistryKeys(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("hf_inventory_a")
	other := h.CreateTenant("hf_inventory_b")
	const hidden = "synthetic-hidden-payload"
	values := map[domain.Key]string{
		domain.BackdateDays:                     `"004"`,
		domain.FutureDays:                       `30`,
		domain.AllocationTolerance:              `"0.0200"`,
		domain.InvoiceRequiresImage:             `false`,
		domain.BatchMinInvoices:                 `2`,
		domain.BatchMaxInvoices:                 `20`,
		domain.BatchDecisionThreshold:           `"110000.00"`,
		domain.SettlementCheckerThreshold:       `"` + hidden + `"`,
		domain.ReimbursementDuplicateWindowDays: `180`,
	}
	for key, raw := range values {
		h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id, setting_key, value_json, is_sensitive)
			VALUES ($1, $2, $3::jsonb, $4)`, tenant, key, raw, key == domain.SettlementCheckerThreshold)
	}
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id, setting_key, value_json)
		VALUES ($1, 'billing.unrelated', '{"ignored":true}'::jsonb),
		       ($2, $3, '999'::jsonb)`, tenant, other, domain.BackdateDays)

	// A read must leave the source rows and their database-managed metadata alone.
	before := settingSnapshot(t, h, tenant)
	err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := ListLegacySettings(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if len(rows) != len(values) {
			t.Fatalf("got %d inventory rows, want %d configured source keys", len(rows), len(values))
		}
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, string(key))
		}
		sort.Strings(keys)
		for i, key := range keys {
			row := rows[i]
			if row.TenantID != tenant || row.Key != key {
				t.Fatalf("row %d tenant/key = %s/%s; want %s/%s", i, row.TenantID, row.Key, tenant, key)
			}
			if row.RowVersion != 1 || row.CreatedAt.IsZero() || row.UpdatedAt.IsZero() {
				t.Fatalf("%s missing source metadata: version=%d created=%v updated=%v", row.Key, row.RowVersion, row.CreatedAt, row.UpdatedAt)
			}
			if key == string(domain.SettlementCheckerThreshold) {
				if !row.IsSensitive || len(row.ValueJSON) != 0 {
					t.Fatalf("sensitive %s was not redacted", row.Key)
				}
				continue
			}
			if row.IsSensitive || string(row.ValueJSON) != values[domain.Key(key)] {
				t.Fatalf("%s raw JSON or sensitivity changed: %q sensitive=%v", row.Key, row.ValueJSON, row.IsSensitive)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("list legacy settings: %v", err)
	}
	if after := settingSnapshot(t, h, tenant); !reflect.DeepEqual(before, after) {
		t.Fatal("inventory read changed tenant_setting rows or metadata")
	}
}

func TestListLegacySettingsTenantPredicateAndRLS(t *testing.T) {
	h := dbtest.New(t)
	tenantA := h.CreateTenant("hf_scope_a")
	tenantB := h.CreateTenant("hf_scope_b")
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id, setting_key, value_json)
			VALUES ($1, $2, '7'::jsonb)`, tenant, domain.BackdateDays)
	}
	// The admin bypasses RLS, so this proves that the query's tenant predicate works.
	ctx, cancel := h.Ctx()
	defer cancel()
	if err := db.WithTenantTx(ctx, h.Admin, db.TenantContext{TenantID: tenantA}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := ListLegacySettings(ctx, tx, tenantA)
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].TenantID != tenantA {
			t.Fatalf("admin query escaped explicit tenant predicate: %+v", rows)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The app role is bound to A. Even a caller that supplies B cannot see B's row.
	if err := h.AppTx(tenantA, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := ListLegacySettings(ctx, tx, tenantB)
		if err != nil {
			return err
		}
		if len(rows) != 0 {
			t.Fatalf("tenant A transaction saw %d tenant B rows", len(rows))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestListLegacySettingsRejectsMissingTransactionOrTenant(t *testing.T) {
	if _, err := ListLegacySettings(context.Background(), nil, uuid.New()); err == nil {
		t.Fatal("nil transaction accepted")
	}
	h := dbtest.New(t)
	tenant := h.CreateTenant("hf_invalid_args")
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := ListLegacySettings(ctx, tx, uuid.Nil); err == nil {
			t.Fatal("nil tenant ID accepted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestListLegacySettingsJSONNullRemainsDistinctFromMissingAndLegacyScansFail(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("hf_json_null")
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id, setting_key, value_json)
		VALUES ($1, $2, 'null'::jsonb), ($1, $3, 'null'::jsonb)`,
		tenant, domain.BackdateDays, domain.BatchMinInvoices)
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := ListLegacySettings(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if len(rows) != 2 {
			t.Fatalf("JSON null rows disappeared: got %d", len(rows))
		}
		for _, row := range rows {
			if row.IsSensitive || string(row.ValueJSON) != "null" {
				t.Fatalf("JSON null lost as %s: %q", row.Key, row.ValueJSON)
			}
		}
		// The existing consumers use #>> '{}' and scan into string. JSON null
		// becomes SQL NULL, so the old loader fails instead of applying a fallback.
		if _, err := settings.Load(ctx, tx, tenant); err == nil {
			t.Fatal("billing legacy loader unexpectedly accepted JSON null")
		}
		if _, err := sqlcgen.New(tx).GetInpatientWindowSetting(ctx, sqlcgen.GetInpatientWindowSettingParams{
			TenantID: tenant, SettingKey: string(domain.BackdateDays),
		}); err == nil {
			t.Fatal("health legacy scanner unexpectedly accepted JSON null")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type settingState struct {
	key       string
	value     string
	sensitive bool
	version   int64
	created   time.Time
	updated   time.Time
}

func settingSnapshot(t *testing.T, h *dbtest.Harness, tenant uuid.UUID) []settingState {
	t.Helper()
	ctx, cancel := h.Ctx()
	defer cancel()
	rows, err := h.Admin.Query(ctx, `SELECT setting_key, value_json::text, is_sensitive, row_version, created_at, updated_at
		FROM platform.tenant_setting WHERE tenant_id = $1 ORDER BY setting_key`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []settingState
	for rows.Next() {
		var row settingState
		if err := rows.Scan(&row.key, &row.value, &row.sensitive, &row.version, &row.created, &row.updated); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
