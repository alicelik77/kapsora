package application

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

var ErrElectronicCapabilityNotFound = errors.New("billing: provider electronic-invoice capability not found")
var ErrElectronicProviderProfileNotFound = errors.New("billing: provider profile not found")
var ErrElectronicCapabilityStale = errors.New("billing: provider electronic-invoice capability stale")
var ErrElectronicCapabilityChecker = errors.New("billing: capability maker cannot activate")

type ElectronicCapabilityRecord struct {
	ID                     uuid.UUID  `json:"id"`
	ProviderOrganizationID uuid.UUID  `json:"providerOrganizationId"`
	Version                int        `json:"version"`
	EffectiveFrom          time.Time  `json:"effectiveFrom"`
	Status                 string     `json:"status"`
	CopyOnSubmit           bool       `json:"copyOnSubmit"`
	SourceRef              string     `json:"sourceRef"`
	CreatedAt              time.Time  `json:"createdAt"`
	CreatedBy              uuid.UUID  `json:"createdBy"`
	ActivatedAt            *time.Time `json:"activatedAt,omitempty"`
	ActivatedBy            *uuid.UUID `json:"activatedBy,omitempty"`
	RowVersion             int64      `json:"rowVersion"`
}

func (v ElectronicCapabilityRecord) MarshalJSON() ([]byte, error) {
	type alias ElectronicCapabilityRecord
	return json.Marshal(struct {
		alias
		EffectiveFrom string `json:"effectiveFrom"`
	}{alias: alias(v), EffectiveFrom: v.EffectiveFrom.Format(time.DateOnly)})
}

func scanElectronicCapability(row pgx.Row) (ElectronicCapabilityRecord, error) {
	var out ElectronicCapabilityRecord
	err := row.Scan(&out.ID, &out.ProviderOrganizationID, &out.Version, &out.EffectiveFrom, &out.Status,
		&out.CopyOnSubmit, &out.SourceRef, &out.CreatedAt, &out.CreatedBy, &out.ActivatedAt, &out.ActivatedBy, &out.RowVersion)
	return out, err
}

const electronicCapabilityColumns = `id,provider_organization_id,version,effective_from,status,copy_on_submit,
    source_ref,created_at,created_by,activated_at,activated_by,row_version`

// Provider routes identify a network profile. Resolve it to the organization
// relationship used by invoice scope and capability storage.
func (s *Service) ResolveProviderProfileOrganization(ctx context.Context, rc identity.RequestContext, profileID uuid.UUID) (uuid.UUID, error) {
	var organizationID uuid.UUID
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT p.tenant_organization_id FROM provider.provider_profile p
			JOIN directory.tenant_organization o ON o.tenant_id=p.tenant_id AND o.id=p.tenant_organization_id
			WHERE p.tenant_id=$1 AND p.id=$2 AND o.relationship_role='PROVIDER' AND o.status='ACTIVE'`, rc.TenantID, profileID).Scan(&organizationID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrElectronicProviderProfileNotFound
	}
	return organizationID, err
}

func (s *Service) ListElectronicCapabilities(ctx context.Context, rc identity.RequestContext, provider uuid.UUID) ([]ElectronicCapabilityRecord, error) {
	if !rc.CanActForOrganization("provider.manage", provider) && !rc.CanActForOrganization(PermissionManage, provider) {
		return nil, ErrProviderScope
	}
	out := []ElectronicCapabilityRecord{}
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+electronicCapabilityColumns+` FROM billing.provider_einvoice_capability
            WHERE tenant_id=$1 AND provider_organization_id=$2 ORDER BY version DESC LIMIT 100`, rc.TenantID, provider)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanElectronicCapability(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) CheckElectronicCapabilityAuthority(ctx context.Context, rc identity.RequestContext, provider uuid.UUID) error {
	if !rc.CanActForOrganization("provider.manage", provider) {
		return ErrProviderScope
	}
	if !rc.StepUpValid {
		return identity.ErrStepUpRequired
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var active bool
		err := tx.QueryRow(ctx, `SELECT relationship_role='PROVIDER' AND status='ACTIVE'
            FROM directory.tenant_organization WHERE tenant_id=$1 AND id=$2`, rc.TenantID, provider).Scan(&active)
		if err != nil || !active {
			return ErrProviderUnknown
		}
		return nil
	})
}

func (s *Service) CreateElectronicCapability(ctx context.Context, rc identity.RequestContext, provider uuid.UUID,
	effectiveFrom time.Time, copyOnSubmit bool, sourceRef string) (ElectronicCapabilityRecord, error) {
	if !rc.CanActForOrganization("provider.manage", provider) {
		return ElectronicCapabilityRecord{}, ErrProviderScope
	}
	if !rc.StepUpValid {
		return ElectronicCapabilityRecord{}, identity.ErrStepUpRequired
	}
	sourceRef = strings.TrimSpace(sourceRef)
	if effectiveFrom.IsZero() || sourceRef == "" || len(sourceRef) > 500 {
		return ElectronicCapabilityRecord{}, fieldError("sourceRef", "REQUIRED", "kaynak ve etkin tarih gerekli")
	}
	var out ElectronicCapabilityRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		// The provider relationship is authoritative, never the requested UUID alone.
		var role string
		if err := tx.QueryRow(ctx, `SELECT relationship_role FROM directory.tenant_organization WHERE tenant_id=$1 AND id=$2`, rc.TenantID, provider).Scan(&role); err != nil || role != "PROVIDER" {
			return ErrProviderUnknown
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text,0))`, rc.TenantID.String()+provider.String()); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO billing.provider_einvoice_capability
            (tenant_id,provider_organization_id,version,effective_from,copy_on_submit,source_ref,created_by)
            VALUES($1,$2,(SELECT COALESCE(max(version),0)+1 FROM billing.provider_einvoice_capability
              WHERE tenant_id=$1 AND provider_organization_id=$2),$3,$4,$5,$6)
            RETURNING `+electronicCapabilityColumns, rc.TenantID, provider, effectiveFrom, copyOnSubmit, sourceRef, rc.Principal.ActorID).
			Scan(&out.ID, &out.ProviderOrganizationID, &out.Version, &out.EffectiveFrom, &out.Status,
				&out.CopyOnSubmit, &out.SourceRef, &out.CreatedAt, &out.CreatedBy, &out.ActivatedAt, &out.ActivatedBy, &out.RowVersion)
	})
	return out, err
}

func (s *Service) ActivateElectronicCapability(ctx context.Context, rc identity.RequestContext, provider, capabilityID uuid.UUID, expected int64) (ElectronicCapabilityRecord, error) {
	if !rc.CanActForOrganization("provider.manage", provider) {
		return ElectronicCapabilityRecord{}, ErrProviderScope
	}
	if !rc.StepUpValid {
		return ElectronicCapabilityRecord{}, identity.ErrStepUpRequired
	}
	var out ElectronicCapabilityRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		current, err := scanElectronicCapability(tx.QueryRow(ctx, `SELECT `+electronicCapabilityColumns+` FROM billing.provider_einvoice_capability
            WHERE tenant_id=$1 AND provider_organization_id=$2 AND id=$3 FOR UPDATE`, rc.TenantID, provider, capabilityID))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrElectronicCapabilityNotFound
		}
		if err != nil {
			return err
		}
		if current.RowVersion != expected || current.Status != "DRAFT" {
			return ErrElectronicCapabilityStale
		}
		if current.CreatedBy == rc.Principal.ActorID {
			return ErrElectronicCapabilityChecker
		}
		return tx.QueryRow(ctx, `UPDATE billing.provider_einvoice_capability
            SET status='ACTIVE',activated_at=$4,activated_by=$5
            WHERE tenant_id=$1 AND provider_organization_id=$2 AND id=$3 AND row_version=$6
            RETURNING `+electronicCapabilityColumns,
			rc.TenantID, provider, capabilityID, s.now().UTC(), rc.Principal.ActorID, expected).
			Scan(&out.ID, &out.ProviderOrganizationID, &out.Version, &out.EffectiveFrom, &out.Status,
				&out.CopyOnSubmit, &out.SourceRef, &out.CreatedAt, &out.CreatedBy, &out.ActivatedAt, &out.ActivatedBy, &out.RowVersion)
	})
	return out, err
}
