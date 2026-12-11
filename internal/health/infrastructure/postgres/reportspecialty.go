package healthpg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/health/application"
)

var _ application.ReportSpecialtyStore = (*ReportRepository)(nil)

func (ReportRepository) GetReportSpecialty(ctx context.Context, tx pgx.Tx, tenantID, reportID uuid.UUID) (application.ReportSpecialtyRecord, error) {
	var out application.ReportSpecialtyRecord
	var schemaID uuid.NullUUID
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT external_report_number, preparation_type, schema_id, specialty_details
        FROM health.medical_report_detail WHERE tenant_id=$1 AND report_id=$2`, tenantID, reportID).
		Scan(&out.ExternalReportNumber, &out.PreparationType, &schemaID, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("health: get report specialty: %w", err)
	}
	if schemaID.Valid {
		out.SchemaID = &schemaID.UUID
	}
	if len(raw) > 0 {
		var details application.SpecialtyDetails
		if err := json.Unmarshal(raw, &details); err != nil {
			return out, fmt.Errorf("health: decode report specialty: %w", err)
		}
		out.SpecialtyDetails = &details
	}
	return out, nil
}

func (ReportRepository) SaveReportSpecialty(ctx context.Context, tx pgx.Tx, tenantID, reportID uuid.UUID, in application.ReportSpecialtyRecord) error {
	var raw []byte
	var err error
	if in.SpecialtyDetails != nil {
		raw, err = json.Marshal(in.SpecialtyDetails)
		if err != nil {
			return fmt.Errorf("health: encode report specialty: %w", err)
		}
	}
	var schemaVersion *string
	if in.SchemaID != nil && in.SpecialtyDetails != nil {
		schemaVersion = &in.SpecialtyDetails.SchemaVersion
	}
	_, err = tx.Exec(ctx, `INSERT INTO health.medical_report_detail
        (tenant_id,report_id,external_report_number,preparation_type,schema_id,schema_version,specialty_details)
        VALUES ($1,$2,$3,$4,$5,$6,$7)
        ON CONFLICT (tenant_id,report_id) DO UPDATE SET external_report_number=EXCLUDED.external_report_number,
        preparation_type=EXCLUDED.preparation_type,schema_id=EXCLUDED.schema_id,
        schema_version=EXCLUDED.schema_version,specialty_details=EXCLUDED.specialty_details`,
		tenantID, reportID, in.ExternalReportNumber, in.PreparationType, in.SchemaID, schemaVersion, raw)
	if err != nil {
		return fmt.Errorf("health: save report specialty: %w", err)
	}
	return nil
}

func (ReportRepository) ActiveReportDetailSchema(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID,
	reportType string, subtype *string, issuedAt time.Time,
) (*application.ReportDetailSchema, error) {
	var out application.ReportDetailSchema
	err := tx.QueryRow(ctx, `SELECT id,report_type,report_subtype,schema_version,allowed_detail_keys,
        allowed_service_definition_ids,preparation_types,source_ref,effective_from
        FROM health.medical_report_detail_schema
        WHERE tenant_id=$1 AND report_type=$2 AND report_subtype IS NOT DISTINCT FROM $3::text
          AND status='ACTIVE' AND effective_from <= $4::date
        ORDER BY effective_from DESC,activated_at DESC,id DESC LIMIT 1`,
		tenantID, reportType, subtype, issuedAt).
		Scan(&out.ID, &out.ReportType, &out.ReportSubtype, &out.Version, &out.AllowedDetailKeys,
			&out.AllowedServiceDefinitionIDs, &out.PreparationTypes, &out.SourceRef, &out.EffectiveFrom)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("health: active report detail schema: %w", err)
	}
	return &out, nil
}

func (ReportRepository) ReportDetailSchemaByID(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (*application.ReportDetailSchema, error) {
	var out application.ReportDetailSchema
	err := tx.QueryRow(ctx, `SELECT id,report_type,report_subtype,schema_version,allowed_detail_keys,
        allowed_service_definition_ids,preparation_types,source_ref,effective_from
        FROM health.medical_report_detail_schema WHERE tenant_id=$1 AND id=$2`, tenantID, id).
		Scan(&out.ID, &out.ReportType, &out.ReportSubtype, &out.Version, &out.AllowedDetailKeys,
			&out.AllowedServiceDefinitionIDs, &out.PreparationTypes, &out.SourceRef, &out.EffectiveFrom)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (ReportRepository) ReportServiceDefinitionActive(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (bool, error) {
	var active bool
	err := tx.QueryRow(ctx, `SELECT active FROM catalog.service_definition WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("health: report service active: %w", err)
	}
	return active, nil
}

const reportDetailSchemaColumns = `id,report_type,report_subtype,schema_version,allowed_detail_keys,
    allowed_service_definition_ids,preparation_types,source_ref,effective_from,status,created_at,
    created_by,activated_at,row_version`

func scanReportDetailSchema(row pgx.Row) (application.ReportDetailSchema, error) {
	var out application.ReportDetailSchema
	var creator uuid.NullUUID
	err := row.Scan(&out.ID, &out.ReportType, &out.ReportSubtype, &out.Version, &out.AllowedDetailKeys,
		&out.AllowedServiceDefinitionIDs, &out.PreparationTypes, &out.SourceRef, &out.EffectiveFrom,
		&out.Status, &out.CreatedAt, &creator, &out.ActivatedAt, &out.RowVersion)
	if creator.Valid {
		out.CreatedBy = &creator.UUID
	}
	return out, err
}

func (ReportRepository) ListReportDetailSchemas(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID,
	reportType string, subtype *string, includeInactive bool,
) ([]application.ReportDetailSchema, error) {
	rows, err := tx.Query(ctx, `SELECT `+reportDetailSchemaColumns+` FROM health.medical_report_detail_schema
        WHERE tenant_id=$1 AND ($2='' OR report_type=$2)
          AND ($3::text IS NULL OR report_subtype IS NOT DISTINCT FROM $3::text)
          AND ($4 OR status='ACTIVE')
        ORDER BY report_type,report_subtype,effective_from DESC,schema_version DESC LIMIT 200`,
		tenantID, reportType, subtype, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("health: list report detail schemas: %w", err)
	}
	defer rows.Close()
	out := make([]application.ReportDetailSchema, 0)
	for rows.Next() {
		item, err := scanReportDetailSchema(rows)
		if err != nil {
			return nil, fmt.Errorf("health: scan report detail schema: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (ReportRepository) CreateReportDetailSchema(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID,
	in application.ReportDetailSchema,
) (application.ReportDetailSchema, error) {
	row := tx.QueryRow(ctx, `INSERT INTO health.medical_report_detail_schema
        (tenant_id,report_type,report_subtype,schema_version,allowed_detail_keys,
        allowed_service_definition_ids,preparation_types,source_ref,effective_from,created_by)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
        RETURNING `+reportDetailSchemaColumns, tenantID, in.ReportType, in.ReportSubtype, in.Version,
		in.AllowedDetailKeys, in.AllowedServiceDefinitionIDs, in.PreparationTypes, in.SourceRef, in.EffectiveFrom, in.CreatedBy)
	out, err := scanReportDetailSchema(row)
	if err != nil {
		return out, fmt.Errorf("health: create report detail schema: %w", err)
	}
	return out, nil
}

func (ReportRepository) ActivateReportDetailSchema(ctx context.Context, tx pgx.Tx, tenantID, id, actorID uuid.UUID,
	expected int64,
) (application.ReportDetailSchema, error) {
	row := tx.QueryRow(ctx, `UPDATE health.medical_report_detail_schema
        SET status='ACTIVE',activated_at=clock_timestamp(),activated_by=$4
        WHERE tenant_id=$1 AND id=$2 AND status='DRAFT' AND row_version=$3
          AND created_by IS DISTINCT FROM $4
        RETURNING `+reportDetailSchemaColumns, tenantID, id, expected, actorID)
	out, err := scanReportDetailSchema(row)
	if err != nil {
		return out, err
	}
	return out, nil
}
