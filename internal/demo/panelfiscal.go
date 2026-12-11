package demo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/audit"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/platform/db"
)

const panelFiscalExtension = "fiscal-mock-authority-v1"

type panelFiscalOperator struct {
	Username, BaselineRole, Code   string
	Permissions                    []string
	Actor, Membership, Role, Grant uuid.UUID
}

// This extends only a pinned, complete, explicitly enabled demonstration.
// A committed marker wins over subsequent drift: startup never restores revoked
// grants, recreates deleted roles or expands existing production role templates.
func ensurePanelFiscalExtension(ctx context.Context, pool *pgxpool.Pool, enabled bool, logger *slog.Logger) error {
	if !enabled {
		return nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1514756946,95)`); err != nil {
		return err
	}
	var status string
	var version int
	err = tx.QueryRow(ctx, `SELECT status,fixture_version FROM platform.panel_demo_installation WHERE singleton FOR UPDATE`).Scan(&status, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if status != "COMPLETE" || version != panelFixtureVersion {
		return nil
	}
	var done bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.panel_demo_extension WHERE extension_key=$1)`, panelFiscalExtension).Scan(&done); err != nil || done {
		return err
	}
	deferReason := func(code string) error {
		if logger != nil {
			logger.Info("panel fiscal demo extension deferred", "reason", code)
		}
		return nil
	}
	var tenant uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM platform.tenant WHERE code='DEMO_A' AND status='ACTIVE' FOR SHARE`).Scan(&tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return deferReason("TENANT_NOT_ELIGIBLE")
	}
	if err != nil {
		return err
	}
	if err = db.BindTenant(ctx, tx, db.TenantContext{TenantID: tenant}); err != nil {
		return err
	}
	operators := []panelFiscalOperator{
		{Username: "financial.reviewer", BaselineRole: "FINANCIAL_REVIEWER", Code: "PANEL_FISCAL_MOCK_MAKER_V1", Permissions: []string{"fiscal.mock.manage", "fiscal.mock.response.prepare", "fiscal.signature.verify"}},
		{Username: "payer.approver", BaselineRole: "PAYER_APPROVER", Code: "PANEL_FISCAL_MOCK_CHECKER_V1", Permissions: []string{"document.read", "fiscal.edocument.read", "fiscal.mock.manage", "fiscal.mock.response.approve"}},
	}
	for i := range operators {
		op := &operators[i]
		err = tx.QueryRow(ctx, `SELECT a.id,m.id FROM platform.panel_demo_actor d
		 JOIN iam.actor a ON a.id=d.actor_id AND a.identity_issuer='kapsora' AND a.identity_subject=d.username AND a.actor_type='HUMAN' AND a.status='ACTIVE'
		 JOIN iam.tenant_membership m ON m.actor_id=a.id AND m.tenant_id=$2 AND m.membership_status='ACTIVE' AND m.valid_period @> CURRENT_DATE
		 JOIN iam.access_grant g ON g.tenant_id=$2 AND g.tenant_membership_id=m.id AND g.scope_type='TENANT' AND g.scope_id IS NULL AND g.valid_period @> clock_timestamp()
		 JOIN iam.role r ON r.tenant_id=g.tenant_id AND r.id=g.role_id AND r.code=$3 AND r.is_system_role
		 WHERE d.username=$1 ORDER BY g.id LIMIT 1 FOR SHARE OF d,a,m,g,r`, op.Username, tenant, op.BaselineRole).Scan(&op.Actor, &op.Membership)
		if errors.Is(err, pgx.ErrNoRows) {
			return deferReason("PINNED_OPERATOR_NOT_ELIGIBLE")
		}
		if err != nil {
			return err
		}
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM iam.permission WHERE code=ANY($1::text[])`, op.Permissions).Scan(&count); err != nil {
			return err
		}
		if count != len(op.Permissions) {
			return deferReason("PERMISSION_CATALOG_NOT_READY")
		}
		var occupied bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam.role WHERE tenant_id=$1 AND code=$2)`, tenant, op.Code).Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			return deferReason("RESERVED_ROLE_OWNERSHIP_CONFLICT")
		}
	}
	if operators[0].Actor == operators[1].Actor {
		return deferReason("OPERATORS_MUST_DIFFER")
	}
	// Never replenish a prerequisite that an administrator deliberately removed.
	baseline := []string{"document.read", "document.upload", "fiscal.edocument.read", "fiscal.edocument.import"}
	rows, err := tx.Query(ctx, `SELECT rp.permission_code FROM iam.access_grant g
	 JOIN iam.role_permission rp ON rp.tenant_id=g.tenant_id AND rp.role_id=g.role_id
	 WHERE g.tenant_id=$1 AND g.tenant_membership_id=$2 AND g.scope_type='TENANT' AND g.scope_id IS NULL AND g.valid_period @> clock_timestamp() AND rp.permission_code=ANY($3::text[]) FOR SHARE OF g,rp`, tenant, operators[0].Membership, baseline)
	if err != nil {
		return err
	}
	found := map[string]bool{}
	for rows.Next() {
		var permission string
		if err = rows.Scan(&permission); err != nil {
			rows.Close()
			return err
		}
		found[permission] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if len(found) != len(baseline) {
		return deferReason("MAKER_BASELINE_NOT_ELIGIBLE")
	}
	manifest, err := json.Marshal(map[string][]string{operators[0].Code: operators[0].Permissions, operators[1].Code: operators[1].Permissions})
	if err != nil {
		return err
	}
	digest := sha256.Sum256(manifest)
	recorder := auditpg.New()
	for i := range operators {
		op := &operators[i]
		if err = tx.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name,is_system_role) VALUES($1,$2,$2,false) RETURNING id`, tenant, op.Code).Scan(&op.Role); err != nil {
			return err
		}
		for _, permission := range op.Permissions {
			if _, err = tx.Exec(ctx, `INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,$3)`, tenant, op.Role, permission); err != nil {
				return err
			}
		}
		if err = tx.QueryRow(ctx, `INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type,grant_reason) VALUES($1,$2,$3,'TENANT','PANEL_FISCAL_DEMO_EXTENSION') RETURNING id`, tenant, op.Membership, op.Role).Scan(&op.Grant); err != nil {
			return err
		}
		for _, event := range []struct {
			action, resource string
			id               uuid.UUID
		}{{"role.create", "iam.role", op.Role}, {"access_grant.create", "iam.access_grant", op.Grant}} {
			if err = recorder.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: tenant, Valid: true}, Category: audit.CategoryAdmin, ActionCode: event.action, ResourceType: event.resource, ResourceID: uuid.NullUUID{UUID: event.id, Valid: true}, Outcome: audit.OutcomeSuccess, ReasonCode: "PANEL_FISCAL_DEMO_EXTENSION", Detail: map[string]any{"extension": panelFiscalExtension, "role_code": op.Code}}); err != nil {
				return err
			}
		}
	}
	maker, checker := operators[0], operators[1]
	if _, err = tx.Exec(ctx, `INSERT INTO platform.panel_demo_extension(extension_key,extension_version,tenant_id,maker_actor_id,checker_actor_id,maker_membership_id,checker_membership_id,maker_role_id,checker_role_id,maker_grant_id,checker_grant_id,permission_manifest_sha256) VALUES($1,1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, panelFiscalExtension, tenant, maker.Actor, checker.Actor, maker.Membership, checker.Membership, maker.Role, checker.Role, maker.Grant, checker.Grant, digest[:]); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
