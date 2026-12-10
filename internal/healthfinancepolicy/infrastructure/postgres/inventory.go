// Package postgres supplies only the read-only legacy inventory query. Callers must pass
// a transaction already bound to the authenticated tenant through db.WithTenantTx.
package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func ListLegacySettings(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) ([]application.RawSetting, error) {
	if tx == nil || tenantID == uuid.Nil {
		return nil, fmt.Errorf("inventory: tenant transaction and ID required")
	}
	registry := domain.Registry()
	keys := make([]string, len(registry))
	for i, f := range registry {
		keys[i] = string(f.Key)
	}
	rows, err := sqlcgen.New(tx).ListHealthFinanceLegacySettings(ctx, sqlcgen.ListHealthFinanceLegacySettingsParams{
		TenantID: tenantID, SettingKeys: keys,
	})
	if err != nil {
		return nil, fmt.Errorf("inventory: read legacy settings: %w", err)
	}
	out := make([]application.RawSetting, 0, len(rows))
	for _, r := range rows {
		if r.TenantID != tenantID {
			return nil, fmt.Errorf("inventory: tenant mismatch")
		}
		out = append(out, application.RawSetting{
			TenantID: r.TenantID, Key: r.SettingKey, ValueJSON: []byte(r.RawValueJson),
			IsSensitive: r.IsSensitive, RowVersion: r.RowVersion,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}
