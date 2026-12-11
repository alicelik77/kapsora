package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

var ErrReportDetailSchemaInvalid = errors.New("health: invalid report detail schema")
var ErrReportDetailSchemaStale = errors.New("health: stale report detail schema")

var reportDetailKeys = map[string]bool{
	"attemptCount": true, "factorCode": true, "femaleDiagnosisCode": true, "maleDiagnosisCode": true,
	"sharedChild": true, "stemCellTreatment": true, "diagnosisExplanation": true,
	"selectedServiceDefinitionId": true,
	"plannedAdmissionDate":        true,
}

func validateReportDetailSchema(in ReportDetailSchema) error {
	if !reportCodePatternForSpecialty(in.ReportType) || len(in.ReportType) > 64 ||
		(in.ReportSubtype != nil && (!reportCodePatternForSpecialty(*in.ReportSubtype) || len(*in.ReportSubtype) > 64)) ||
		strings.TrimSpace(in.Version) == "" || len(in.Version) > 64 ||
		strings.TrimSpace(in.SourceRef) == "" || len(in.SourceRef) > 500 || in.EffectiveFrom.IsZero() ||
		len(in.AllowedDetailKeys) > 9 || len(in.AllowedServiceDefinitionIDs) > 50 || len(in.PreparationTypes) > 50 {
		return ErrReportDetailSchemaInvalid
	}
	seen := map[string]bool{}
	for _, key := range in.AllowedDetailKeys {
		if !reportDetailKeys[key] || seen[key] {
			return ErrReportDetailSchemaInvalid
		}
		seen[key] = true
	}
	seen = map[string]bool{}
	for _, code := range in.PreparationTypes {
		if !reportCodePatternForSpecialty(code) || len(code) > 64 || seen[code] {
			return ErrReportDetailSchemaInvalid
		}
		seen[code] = true
	}
	seenIDs := map[uuid.UUID]bool{}
	for _, id := range in.AllowedServiceDefinitionIDs {
		if id == uuid.Nil || seenIDs[id] {
			return ErrReportDetailSchemaInvalid
		}
		seenIDs[id] = true
	}
	if len(in.AllowedServiceDefinitionIDs) > 0 && !seen["selectedServiceDefinitionId"] {
		// Allowed service list is meaningful only when the detail key can be sent.
		found := false
		for _, key := range in.AllowedDetailKeys {
			if key == "selectedServiceDefinitionId" {
				found = true
			}
		}
		if !found {
			return ErrReportDetailSchemaInvalid
		}
	}
	return nil
}

func (s *Service) ListReportDetailSchemas(ctx context.Context, rc identity.RequestContext,
	reportType string, subtype *string, includeInactive bool,
) ([]ReportDetailSchema, error) {
	admin := admissionConfigAllowed(rc)
	if !admin && (includeInactive || (!rc.Has(PermissionReportManage) && !rc.Has(PermissionReportReview))) {
		return nil, identity.ErrPermissionDenied
	}
	store := reportSpecialtyStore(s.reports)
	if store == nil {
		return nil, ErrReportDetailSchemaUnavailable
	}
	var out []ReportDetailSchema
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if admin {
			if s.admissionConfigAuthority == nil {
				return identity.ErrPermissionDenied
			}
			if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, false); err != nil {
				return err
			}
		}
		var err error
		out, err = store.ListReportDetailSchemas(ctx, tx, rc.TenantID, reportType, subtype, includeInactive)
		return err
	})
	return out, err
}

func (s *Service) CreateReportDetailSchema(ctx context.Context, rc identity.RequestContext,
	in ReportDetailSchema,
) (ReportDetailSchema, error) {
	if !admissionConfigAllowed(rc) {
		return ReportDetailSchema{}, identity.ErrPermissionDenied
	}
	if !rc.StepUpValid {
		return ReportDetailSchema{}, identity.ErrStepUpRequired
	}
	if err := validateReportDetailSchema(in); err != nil {
		return ReportDetailSchema{}, err
	}
	store := reportSpecialtyStore(s.reports)
	if store == nil || s.admissionConfigAuthority == nil {
		return ReportDetailSchema{}, identity.ErrPermissionDenied
	}
	var out ReportDetailSchema
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true); err != nil {
			return err
		}
		for _, id := range in.AllowedServiceDefinitionIDs {
			active, err := store.ReportServiceDefinitionActive(ctx, tx, rc.TenantID, id)
			if err != nil {
				return err
			}
			if !active {
				return ErrReportDetailSchemaInvalid
			}
		}
		actor := rc.Principal.ActorID
		in.CreatedBy = &actor
		var err error
		out, err = store.CreateReportDetailSchema(ctx, tx, rc.TenantID, in)
		if err != nil {
			return err
		}
		return s.record(ctx, tx, rc, "medical_report.detail_schema.create", "MEDICAL_REPORT_DETAIL_SCHEMA", out.ID,
			map[string]any{"schema_id": out.ID, "source_ref": out.SourceRef, "version": out.Version})
	})
	return out, err
}

func (s *Service) ActivateReportDetailSchema(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID, expected int64,
) (ReportDetailSchema, error) {
	if !admissionConfigAllowed(rc) {
		return ReportDetailSchema{}, identity.ErrPermissionDenied
	}
	if !rc.StepUpValid {
		return ReportDetailSchema{}, identity.ErrStepUpRequired
	}
	if id == uuid.Nil || expected < 1 {
		return ReportDetailSchema{}, ErrReportDetailSchemaInvalid
	}
	store := reportSpecialtyStore(s.reports)
	if store == nil || s.admissionConfigAuthority == nil {
		return ReportDetailSchema{}, identity.ErrPermissionDenied
	}
	var out ReportDetailSchema
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true); err != nil {
			return err
		}
		var err error
		out, err = store.ActivateReportDetailSchema(ctx, tx, rc.TenantID, id, rc.Principal.ActorID, expected)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrReportDetailSchemaStale
		}
		if err != nil {
			return err
		}
		return s.record(ctx, tx, rc, "medical_report.detail_schema.activate", "MEDICAL_REPORT_DETAIL_SCHEMA", out.ID,
			map[string]any{"schema_id": out.ID, "version": out.Version})
	})
	return out, err
}

func (s *Service) ValidateReportDetailSchemaReplay(ctx context.Context, rc identity.RequestContext) error {
	if !admissionConfigAllowed(rc) {
		return identity.ErrPermissionDenied
	}
	if !rc.StepUpValid {
		return identity.ErrStepUpRequired
	}
	if s.admissionConfigAuthority == nil {
		return identity.ErrPermissionDenied
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		return s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true)
	})
}
