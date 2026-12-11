package healthpg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/health/application"
)

const reportRequirementColumns = `id,program_id,service_definition_id,supersedes_requirement_id,schema_version,required,report_type,report_subtype,effective_from,effective_to,source_ref,status,created_at,created_by,activated_at,row_version`

func scanReportRequirement(row pgx.Row) (application.ReportRequirement, error) {
	var out application.ReportRequirement
	err := row.Scan(&out.ID, &out.ProgramID, &out.ServiceDefinitionID, &out.SupersedesRequirementID, &out.SchemaVersion, &out.Required, &out.ReportType, &out.ReportSubtype, &out.EffectiveFrom, &out.EffectiveTo, &out.SourceRef, &out.Status, &out.CreatedAt, &out.CreatedBy, &out.ActivatedAt, &out.RowVersion)
	return out, err
}

func (ReportRepository) ListReportRequirements(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, programID, serviceID *uuid.UUID, includeInactive bool) ([]application.ReportRequirement, error) {
	rows, err := tx.Query(ctx, `SELECT `+reportRequirementColumns+` FROM health.medical_report_requirement WHERE tenant_id=$1 AND ($2::uuid IS NULL OR program_id=$2) AND ($3::uuid IS NULL OR service_definition_id=$3) AND ($4 OR status='ACTIVE') ORDER BY program_id,service_definition_id,effective_from DESC,id DESC`, tenantID, programID, serviceID, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("health: list report requirements: %w", err)
	}
	defer rows.Close()
	out := make([]application.ReportRequirement, 0)
	for rows.Next() {
		r, err := scanReportRequirement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (ReportRepository) CreateReportRequirement(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in application.ReportRequirement) (application.ReportRequirement, error) {
	row := tx.QueryRow(ctx, `INSERT INTO health.medical_report_requirement (tenant_id,program_id,service_definition_id,supersedes_requirement_id,schema_version,required,report_type,report_subtype,effective_from,effective_to,source_ref,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+reportRequirementColumns, tenantID, in.ProgramID, in.ServiceDefinitionID, in.SupersedesRequirementID, in.SchemaVersion, in.Required, in.ReportType, in.ReportSubtype, in.EffectiveFrom, in.EffectiveTo, in.SourceRef, in.CreatedBy)
	out, err := scanReportRequirement(row)
	if err != nil {
		return out, fmt.Errorf("health: create report requirement: %w", err)
	}
	return out, nil
}

func (ReportRepository) ActivateReportRequirement(ctx context.Context, tx pgx.Tx, tenantID, id, actorID uuid.UUID, expected int64) (application.ReportRequirement, error) {
	var current application.ReportRequirement
	current, err := scanReportRequirement(tx.QueryRow(ctx, `SELECT `+reportRequirementColumns+` FROM health.medical_report_requirement WHERE tenant_id=$1 AND id=$2 AND status='DRAFT' AND row_version=$3 AND created_by<>$4 FOR UPDATE`, tenantID, id, expected, actorID))
	if err != nil {
		return current, err
	}
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text || $2::text || $3::text, 0))`, tenantID, current.ProgramID, current.ServiceDefinitionID)
	if err != nil {
		return current, err
	}
	if current.SupersedesRequirementID != nil {
		var valid bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM health.medical_report_requirement old
		 WHERE old.tenant_id=$1 AND old.id=$2 AND old.status='ACTIVE' AND old.program_id=$3 AND old.service_definition_id=$4
		 AND old.effective_from<$5::date AND (old.effective_to IS NULL OR old.effective_to>=$5::date)
		 AND NOT EXISTS(SELECT 1 FROM health.medical_report_requirement_supersession x WHERE x.tenant_id=old.tenant_id AND x.old_requirement_id=old.id))`, tenantID, *current.SupersedesRequirementID, current.ProgramID, current.ServiceDefinitionID, current.EffectiveFrom).Scan(&valid)
		if err != nil {
			return current, err
		}
		if !valid {
			return current, application.ErrReportRequirementStale
		}
	}
	var overlap bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM health.medical_report_requirement other
	 WHERE other.tenant_id=$1 AND other.program_id=$2 AND other.service_definition_id=$3 AND other.status='ACTIVE'
	 AND other.id IS DISTINCT FROM $4::uuid
	 AND daterange(other.effective_from,COALESCE(other.effective_to+1,'infinity'::date),'[)') && daterange($5::date,COALESCE($6::date+1,'infinity'::date),'[)')
	 AND NOT EXISTS(SELECT 1 FROM health.medical_report_requirement_supersession x WHERE x.tenant_id=other.tenant_id AND x.old_requirement_id=other.id AND x.cutoff_date<=$5::date))`, tenantID, current.ProgramID, current.ServiceDefinitionID, current.SupersedesRequirementID, current.EffectiveFrom, current.EffectiveTo).Scan(&overlap)
	if err != nil {
		return current, err
	}
	if overlap {
		return current, application.ErrReportRequirementStale
	}
	current, err = scanReportRequirement(tx.QueryRow(ctx, `UPDATE health.medical_report_requirement SET status='ACTIVE',activated_at=clock_timestamp(),activated_by=$4 WHERE tenant_id=$1 AND id=$2 AND row_version=$3 AND status='DRAFT' AND created_by<>$4 RETURNING `+reportRequirementColumns, tenantID, id, expected, actorID))
	if err != nil {
		return current, err
	}
	if current.SupersedesRequirementID != nil {
		_, err = tx.Exec(ctx, `INSERT INTO health.medical_report_requirement_supersession(tenant_id,old_requirement_id,new_requirement_id,cutoff_date,activated_by) VALUES($1,$2,$3,$4,$5)`, tenantID, *current.SupersedesRequirementID, current.ID, current.EffectiveFrom, actorID)
		if err != nil {
			return current, err
		}
	}
	return current, nil
}

func (ReportRepository) ActiveReportRequirement(ctx context.Context, tx pgx.Tx, tenantID, programID, serviceID uuid.UUID, day time.Time) (*application.ReportRequirement, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtextextended($1::text || $2::text || $3::text, 0))`, tenantID, programID, serviceID); err != nil {
		return nil, fmt.Errorf("health: lock report requirement: %w", err)
	}
	row := tx.QueryRow(ctx, `SELECT `+reportRequirementColumns+` FROM health.medical_report_requirement r WHERE tenant_id=$1 AND program_id=$2 AND service_definition_id=$3 AND status='ACTIVE' AND effective_from<=$4::date AND (effective_to IS NULL OR effective_to>=$4::date) AND NOT EXISTS (SELECT 1 FROM health.medical_report_requirement_supersession x WHERE x.tenant_id=r.tenant_id AND x.old_requirement_id=r.id AND x.cutoff_date<=$4::date) ORDER BY effective_from DESC LIMIT 1`, tenantID, programID, serviceID, day)
	out, err := scanReportRequirement(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("health: active report requirement: %w", err)
	}
	return &out, nil
}

func (ReportRepository) RequiredReportAtSubmit(ctx context.Context, tx pgx.Tx, in application.RequiredReportRequest, submittedAt time.Time) (bool, error) {
	var required bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM health.medical_report_requirement r
 WHERE r.tenant_id=$1 AND r.program_id=$2 AND r.service_definition_id=$3
   AND r.status='ACTIVE' AND r.required AND r.activated_at<=$5
   AND r.effective_from<=$4::date AND (r.effective_to IS NULL OR r.effective_to>=$4::date)
   AND NOT EXISTS(SELECT 1 FROM health.medical_report_requirement_supersession x
     WHERE x.tenant_id=r.tenant_id AND x.old_requirement_id=r.id
       AND x.cutoff_date<=$4::date AND x.activated_at<=$5))`,
		in.TenantID, in.ProgramID, in.ServiceDefinitionID, in.ServiceDate, submittedAt).Scan(&required)
	if err != nil {
		return false, fmt.Errorf("health: historical report requirement: %w", err)
	}
	return required, nil
}

func (ReportRepository) ReportRequirementCandidates(ctx context.Context, tx pgx.Tx, in application.RequiredReportRequest, requirement application.ReportRequirement, limit int) ([]application.ReportRequirementCandidate, error) {
	rows, err := tx.Query(ctx, `SELECT r.id,r.reference,r.version_no,r.valid_from,r.valid_to,
 ARRAY(SELECT o.id FROM document.link l JOIN document.object o ON o.tenant_id=l.tenant_id AND o.id=l.object_id
       WHERE l.tenant_id=r.tenant_id AND l.aggregate_type='MEDICAL_REPORT' AND l.aggregate_id=r.id
       AND l.document_type_code IN (r.report_type,'MEDICAL_REPORT') AND o.scan_status='CLEAN' AND o.purged_at IS NULL ORDER BY l.id)
 FROM health.medical_report r JOIN health.medical_report_service s ON s.tenant_id=r.tenant_id AND s.report_id=r.id
 WHERE r.tenant_id=$1 AND r.person_id=$2 AND r.case_id IS NOT DISTINCT FROM $3::uuid
   AND r.issuing_provider_organization_id IS NOT DISTINCT FROM $4::uuid
   AND s.service_definition_id=$5 AND r.status='APPROVED'
   AND r.report_type=$6 AND ($7::text IS NULL OR r.report_subtype IS NOT DISTINCT FROM $7::text)
   AND r.valid_from<=$8::date AND r.valid_to>=$8::date
   AND ($9::uuid IS NULL OR r.id=$9)
   AND EXISTS(SELECT 1 FROM document.link l JOIN document.object o ON o.tenant_id=l.tenant_id AND o.id=l.object_id
      WHERE l.tenant_id=r.tenant_id AND l.aggregate_type='MEDICAL_REPORT' AND l.aggregate_id=r.id
      AND l.document_type_code IN (r.report_type,'MEDICAL_REPORT') AND o.scan_status='CLEAN' AND o.purged_at IS NULL)
 ORDER BY r.created_at DESC,r.id DESC LIMIT $10 FOR SHARE OF r`, in.TenantID, in.PersonID, in.CaseID, in.ProviderOrganizationID, in.ServiceDefinitionID, requirement.ReportType, requirement.ReportSubtype, in.ServiceDate, in.SelectedReportID, limit)
	if err != nil {
		return nil, fmt.Errorf("health: report requirement candidates: %w", err)
	}
	defer rows.Close()
	out := make([]application.ReportRequirementCandidate, 0)
	for rows.Next() {
		var c application.ReportRequirementCandidate
		if err := rows.Scan(&c.ID, &c.Reference, &c.VersionNo, &c.ValidFrom, &c.ValidTo, &c.DocumentIDs); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Hold the exact clean evidence used in the frozen claim proof until the caller commits.
// A concurrent unlink, purge, or scan-status change must wait for this transaction.
func (ReportRepository) LockReportRequirementEvidence(ctx context.Context, tx pgx.Tx, tenantID, reportID uuid.UUID, reportType string) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT o.id FROM document.link l
 JOIN document.object o ON o.tenant_id=l.tenant_id AND o.id=l.object_id
 WHERE l.tenant_id=$1 AND l.aggregate_type='MEDICAL_REPORT' AND l.aggregate_id=$2
   AND l.document_type_code IN ($3,'MEDICAL_REPORT')
   AND o.scan_status='CLEAN' AND o.purged_at IS NULL
 ORDER BY l.id FOR SHARE OF l,o`, tenantID, reportID, reportType)
	if err != nil {
		return nil, fmt.Errorf("health: lock report evidence: %w", err)
	}
	defer rows.Close()
	ids := make([]uuid.UUID, 0)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
