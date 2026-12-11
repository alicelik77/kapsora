package provision

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

var (
	ErrTemplateNotFound = errors.New("provision: template policy not found")
	ErrTemplateStale    = errors.New("provision: template policy stale")
	ErrTemplateChecker  = errors.New("provision: template policy maker cannot activate")
	ErrTemplateInvalid  = errors.New("provision: template policy invalid")
)

type TemplatePolicy struct {
	ID                uuid.UUID  `json:"id"`
	ProgramID         uuid.UUID  `json:"programId"`
	Version           int        `json:"version"`
	EffectiveFrom     time.Time  `json:"effectiveFrom"`
	RequiresDischarge bool       `json:"requiresDischarge"`
	SourceRef         string     `json:"sourceRef"`
	Status            string     `json:"status"`
	CreatedAt         time.Time  `json:"createdAt"`
	CreatedBy         uuid.UUID  `json:"createdBy"`
	ActivatedAt       *time.Time `json:"activatedAt,omitempty"`
	ActivatedBy       *uuid.UUID `json:"activatedBy,omitempty"`
	RowVersion        int64      `json:"rowVersion"`
}

func (v TemplatePolicy) MarshalJSON() ([]byte, error) {
	type alias TemplatePolicy
	return json.Marshal(struct {
		EffectiveFrom string `json:"effectiveFrom"`
		alias
	}{EffectiveFrom: v.EffectiveFrom.Format(time.DateOnly), alias: alias(v)})
}

const templateColumns = `id,program_id,version,effective_from,requires_discharge,source_ref,status,created_at,created_by,activated_at,activated_by,row_version`

func scanTemplate(row pgx.Row) (TemplatePolicy, error) {
	var v TemplatePolicy
	err := row.Scan(&v.ID, &v.ProgramID, &v.Version, &v.EffectiveFrom, &v.RequiresDischarge, &v.SourceRef, &v.Status, &v.CreatedAt, &v.CreatedBy, &v.ActivatedAt, &v.ActivatedBy, &v.RowVersion)
	return v, err
}

func (s *Service) checkTemplateAuthority(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, stepUp bool) error {
	if s.TemplateAuthority == nil {
		return identity.ErrPermissionDenied
	}
	return s.TemplateAuthority.CheckTx(ctx, tx, rc, stepUp)
}

func (s *Service) CheckTemplatePolicyAuthority(ctx context.Context, rc identity.RequestContext, programID uuid.UUID) error {
	return s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var found bool
		err := tx.QueryRow(ctx, `SELECT true FROM benefit.program WHERE tenant_id=$1 AND id=$2 FOR SHARE`, rc.TenantID, programID).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTemplateNotFound
		}
		if err != nil {
			return err
		}
		return s.checkTemplateAuthority(ctx, tx, rc, true)
	})
}

func (s *Service) ListTemplatePolicies(ctx context.Context, rc identity.RequestContext, programID uuid.UUID) ([]TemplatePolicy, error) {
	result := []TemplatePolicy{}
	err := s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.checkTemplateAuthority(ctx, tx, rc, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+templateColumns+` FROM service.provision_template_policy
   WHERE tenant_id=$1 AND program_id=$2 ORDER BY version DESC LIMIT 100`, rc.TenantID, programID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanTemplate(rows)
			if err != nil {
				return err
			}
			result = append(result, v)
		}
		return rows.Err()
	})
	return result, err
}

func (s *Service) CreateTemplatePolicy(ctx context.Context, rc identity.RequestContext, programID uuid.UUID, effectiveFrom time.Time, requiresDischarge bool, sourceRef string) (TemplatePolicy, error) {
	sourceRef = strings.TrimSpace(sourceRef)
	if effectiveFrom.IsZero() || sourceRef == "" || len(sourceRef) > 500 {
		return TemplatePolicy{}, ErrTemplateInvalid
	}
	var result TemplatePolicy
	err := s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.checkTemplateAuthority(ctx, tx, rc, true); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT true FROM benefit.program WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, rc.TenantID, programID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
			return ErrTemplateNotFound
		} else if err != nil {
			return err
		}
		// The program row lock serializes version allocation for the program.
		return tx.QueryRow(ctx, `INSERT INTO service.provision_template_policy
   (tenant_id,program_id,version,effective_from,requires_discharge,source_ref,created_by)
   VALUES($1,$2,(SELECT coalesce(max(version),0)+1 FROM service.provision_template_policy WHERE tenant_id=$1 AND program_id=$2),$3,$4,$5,$6)
   RETURNING `+templateColumns, rc.TenantID, programID, effectiveFrom, requiresDischarge, sourceRef, rc.Principal.ActorID).
			Scan(&result.ID, &result.ProgramID, &result.Version, &result.EffectiveFrom, &result.RequiresDischarge, &result.SourceRef, &result.Status, &result.CreatedAt, &result.CreatedBy, &result.ActivatedAt, &result.ActivatedBy, &result.RowVersion)
	})
	return result, err
}

func (s *Service) ActivateTemplatePolicy(ctx context.Context, rc identity.RequestContext, programID uuid.UUID, version int, expected int64) (TemplatePolicy, error) {
	var result TemplatePolicy
	err := s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.checkTemplateAuthority(ctx, tx, rc, true); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT true FROM benefit.program WHERE tenant_id=$1 AND id=$2 FOR SHARE`, rc.TenantID, programID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
			return ErrTemplateNotFound
		} else if err != nil {
			return err
		}
		current, err := scanTemplate(tx.QueryRow(ctx, `SELECT `+templateColumns+` FROM service.provision_template_policy
   WHERE tenant_id=$1 AND program_id=$2 AND version=$3 FOR UPDATE`, rc.TenantID, programID, version))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTemplateNotFound
		}
		if err != nil {
			return err
		}
		if current.RowVersion != expected || current.Status != "DRAFT" {
			return ErrTemplateStale
		}
		if current.CreatedBy == rc.Principal.ActorID {
			return ErrTemplateChecker
		}
		return tx.QueryRow(ctx, `UPDATE service.provision_template_policy SET status='ACTIVE',activated_at=$4,activated_by=$5
    WHERE tenant_id=$1 AND program_id=$2 AND version=$3 AND row_version=$6 RETURNING `+templateColumns,
			rc.TenantID, programID, version, s.now(), rc.Principal.ActorID, expected).
			Scan(&result.ID, &result.ProgramID, &result.Version, &result.EffectiveFrom, &result.RequiresDischarge, &result.SourceRef, &result.Status, &result.CreatedAt, &result.CreatedBy, &result.ActivatedAt, &result.ActivatedBy, &result.RowVersion)
	})
	return result, err
}
