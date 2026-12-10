package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

var (
	ErrStayQuantityProfileInvalid  = errors.New("health: invalid stay quantity profile")
	ErrStayQuantityProfileNotFound = errors.New("health: stay quantity profile not found")
	ErrStayQuantityProfileStale    = errors.New("health: stay quantity profile version stale")
)

type StayQuantityProfile struct {
	ID, ProgramID, ServiceDefinitionID         uuid.UUID
	SupersedesProfileID                        *uuid.UUID
	Basis, TenantZone, SourceReference, Status string
	EffectiveFrom                              time.Time
	EffectiveTo                                *time.Time
	VersionNo                                  int
	RowVersion                                 int64
	CreatedAt                                  time.Time
	CreatedBy                                  uuid.UUID
	PublishedAt                                *time.Time
	PublishedBy                                *uuid.UUID
}

type CreateStayQuantityProfileInput struct {
	ProgramID, ServiceDefinitionID     uuid.UUID
	SupersedesProfileID                *uuid.UUID
	Basis, TenantZone, SourceReference string
	EffectiveFrom                      time.Time
	EffectiveTo                        *time.Time
}

func scanStayQuantityProfile(row pgx.Row) (StayQuantityProfile, error) {
	var p StayQuantityProfile
	err := row.Scan(&p.ID, &p.ProgramID, &p.ServiceDefinitionID, &p.Basis, &p.TenantZone,
		&p.SourceReference, &p.EffectiveFrom, &p.EffectiveTo, &p.Status, &p.VersionNo,
		&p.RowVersion, &p.CreatedAt, &p.CreatedBy, &p.PublishedAt, &p.PublishedBy, &p.SupersedesProfileID)
	return p, err
}

const stayQuantityProfileColumns = `id,program_id,service_definition_id,basis,tenant_zone,source_reference,
 effective_from,effective_to,status,version_no,row_version,created_at,created_by,published_at,published_by,supersedes_profile_id`

func (s *Service) ListStayQuantityProfiles(ctx context.Context, rc identity.RequestContext, programID, serviceID *uuid.UUID) ([]StayQuantityProfile, error) {
	if !admissionConfigAllowed(rc) || s.admissionConfigAuthority == nil {
		return nil, identity.ErrPermissionDenied
	}
	var out []StayQuantityProfile
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+stayQuantityProfileColumns+` FROM health.stay_quantity_profile
   WHERE tenant_id=$1 AND ($2::uuid IS NULL OR program_id=$2) AND ($3::uuid IS NULL OR service_definition_id=$3)
   ORDER BY created_at DESC,id DESC LIMIT 200`, rc.TenantID, programID, serviceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			p, err := scanStayQuantityProfile(rows)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) GetStayQuantityProfile(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (StayQuantityProfile, error) {
	if !admissionConfigAllowed(rc) || s.admissionConfigAuthority == nil {
		return StayQuantityProfile{}, identity.ErrPermissionDenied
	}
	var out StayQuantityProfile
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, false); err != nil {
			return err
		}
		var err error
		out, err = scanStayQuantityProfile(tx.QueryRow(ctx, `SELECT `+stayQuantityProfileColumns+`
   FROM health.stay_quantity_profile WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStayQuantityProfileNotFound
		}
		return err
	})
	return out, err
}

func (s *Service) CreateStayQuantityProfile(ctx context.Context, rc identity.RequestContext, in CreateStayQuantityProfileInput) (StayQuantityProfile, error) {
	if !admissionConfigAllowed(rc) || s.admissionConfigAuthority == nil {
		return StayQuantityProfile{}, identity.ErrPermissionDenied
	}
	if !rc.StepUpValid {
		return StayQuantityProfile{}, identity.ErrStepUpRequired
	}
	if in.ProgramID == uuid.Nil || in.ServiceDefinitionID == uuid.Nil ||
		(in.Basis != "EXPLICIT_QUANTITY" && in.Basis != "INCLUSIVE_CIVIL_DAYS") ||
		strings.TrimSpace(in.SourceReference) == "" || len(in.SourceReference) > 400 ||
		in.EffectiveFrom.IsZero() || (in.EffectiveTo != nil && in.EffectiveTo.Before(in.EffectiveFrom)) ||
		(in.SupersedesProfileID != nil && *in.SupersedesProfileID == uuid.Nil) ||
		len(in.TenantZone) > 100 {
		return StayQuantityProfile{}, ErrStayQuantityProfileInvalid
	}
	if _, err := time.LoadLocation(in.TenantZone); err != nil {
		return StayQuantityProfile{}, ErrStayQuantityProfileInvalid
	}
	var out StayQuantityProfile
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true); err != nil {
			return err
		}
		var active bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM benefit.program p JOIN catalog.service_definition d
    ON d.tenant_id=p.tenant_id WHERE p.tenant_id=$1 AND p.id=$2 AND p.status='ACTIVE'
    AND d.id=$3 AND d.active)`, rc.TenantID, in.ProgramID, in.ServiceDefinitionID).Scan(&active)
		if err != nil {
			return err
		}
		if !active {
			return ErrStayQuantityProfileInvalid
		}
		var zone string
		zone, err = s.stayRepo.TenantZone(ctx, tx, rc.TenantID)
		if err != nil {
			return err
		}
		if zone != in.TenantZone {
			return ErrStayQuantityProfileInvalid
		}
		_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
			"stay-profile:"+rc.TenantID.String()+":"+in.ProgramID.String()+":"+in.ServiceDefinitionID.String())
		if err != nil {
			return err
		}
		out, err = scanStayQuantityProfile(tx.QueryRow(ctx, `INSERT INTO health.stay_quantity_profile
   (tenant_id,program_id,service_definition_id,version_no,basis,tenant_zone,source_reference,
    effective_from,effective_to,created_by,supersedes_profile_id)
   SELECT $1,$2,$3,COALESCE(MAX(version_no),0)+1,$4,$5,$6,$7,$8,$9,$10
   FROM health.stay_quantity_profile WHERE tenant_id=$1 AND program_id=$2 AND service_definition_id=$3
   RETURNING `+stayQuantityProfileColumns, rc.TenantID, in.ProgramID, in.ServiceDefinitionID,
			in.Basis, in.TenantZone, strings.TrimSpace(in.SourceReference), in.EffectiveFrom, in.EffectiveTo, rc.Principal.ActorID, in.SupersedesProfileID))
		if err != nil {
			return fmt.Errorf("health: create stay quantity profile: %w", err)
		}
		return s.record(ctx, tx, rc, "stay_quantity_profile.create", "STAY_QUANTITY_PROFILE", out.ID,
			map[string]any{"profile_id": out.ID, "version": out.VersionNo, "source_ref": out.SourceReference})
	})
	return out, err
}

func (s *Service) PublishStayQuantityProfile(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64) (StayQuantityProfile, error) {
	if !admissionConfigAllowed(rc) || s.admissionConfigAuthority == nil {
		return StayQuantityProfile{}, identity.ErrPermissionDenied
	}
	if !rc.StepUpValid {
		return StayQuantityProfile{}, identity.ErrStepUpRequired
	}
	if id == uuid.Nil || expected < 1 {
		return StayQuantityProfile{}, ErrStayQuantityProfileInvalid
	}
	var out StayQuantityProfile
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true); err != nil {
			return err
		}
		var err error
		var pending StayQuantityProfile
		pending, err = scanStayQuantityProfile(tx.QueryRow(ctx, `SELECT `+stayQuantityProfileColumns+`
   FROM health.stay_quantity_profile WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, rc.TenantID, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStayQuantityProfileNotFound
		}
		if err != nil {
			return err
		}
		if pending.RowVersion != expected || pending.Status != "DRAFT" || pending.CreatedBy == rc.Principal.ActorID {
			return ErrStayQuantityProfileStale
		}
		_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
			"stay-profile:"+rc.TenantID.String()+":"+pending.ProgramID.String()+":"+pending.ServiceDefinitionID.String())
		if err != nil {
			return err
		}
		if pending.SupersedesProfileID != nil {
			var valid bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM health.stay_quantity_profile old
    WHERE old.tenant_id=$1 AND old.id=$2 AND old.program_id=$3 AND old.service_definition_id=$4
     AND old.status='PUBLISHED' AND old.effective_from<=$5
     AND (old.effective_to IS NULL OR old.effective_to>=$5)
     AND NOT EXISTS(SELECT 1 FROM health.stay_quantity_profile_supersession sp
      WHERE sp.tenant_id=old.tenant_id AND sp.old_profile_id=old.id))`,
				rc.TenantID, *pending.SupersedesProfileID, pending.ProgramID, pending.ServiceDefinitionID, pending.EffectiveFrom).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid {
				return ErrStayQuantityProfileInvalid
			}
		}
		var conflicts int
		err = tx.QueryRow(ctx, `SELECT count(*) FROM health.stay_quantity_profile other
   WHERE other.tenant_id=$1 AND other.program_id=$2 AND other.service_definition_id=$3
    AND other.status='PUBLISHED' AND other.id IS DISTINCT FROM $4::uuid
    AND daterange(other.effective_from,COALESCE(other.effective_to,'infinity'::date),'[]')
        && daterange($5::date,COALESCE($6::date,'infinity'::date),'[]')
    AND NOT EXISTS(SELECT 1 FROM health.stay_quantity_profile_supersession sp
      WHERE sp.tenant_id=other.tenant_id AND sp.old_profile_id=other.id
       AND sp.cutoff_date<=$5::date)`, rc.TenantID, pending.ProgramID, pending.ServiceDefinitionID,
			pending.SupersedesProfileID, pending.EffectiveFrom, pending.EffectiveTo).Scan(&conflicts)
		if err != nil {
			return err
		}
		if conflicts > 0 {
			return ErrStayQuantityProfileInvalid
		}
		out, err = scanStayQuantityProfile(tx.QueryRow(ctx, `UPDATE health.stay_quantity_profile
   SET status='PUBLISHED',published_at=clock_timestamp(),published_by=$3
   WHERE tenant_id=$1 AND id=$2 AND row_version=$4 AND status='DRAFT'
    AND created_by<>$3
   RETURNING `+stayQuantityProfileColumns, rc.TenantID, id, rc.Principal.ActorID, expected))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStayQuantityProfileStale
		}
		if err != nil {
			return err
		}
		if pending.SupersedesProfileID != nil {
			_, err = tx.Exec(ctx, `INSERT INTO health.stay_quantity_profile_supersession
    (tenant_id,old_profile_id,new_profile_id,cutoff_date,published_by) VALUES($1,$2,$3,$4,$5)`,
				rc.TenantID, *pending.SupersedesProfileID, id, pending.EffectiveFrom, rc.Principal.ActorID)
			if err != nil {
				return err
			}
		}
		return s.record(ctx, tx, rc, "stay_quantity_profile.publish", "STAY_QUANTITY_PROFILE", out.ID,
			map[string]any{"profile_id": out.ID, "version": out.VersionNo})
	})
	return out, err
}
