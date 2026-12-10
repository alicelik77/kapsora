package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SpecialtyDetails is clinical content. Pointer booleans distinguish unknown from false.
// A detail snapshot always names the configuration version used to validate it.
type SpecialtyDetails struct {
	SchemaVersion               string     `json:"schemaVersion"`
	AttemptCount                *int       `json:"attemptCount,omitempty"`
	FactorCode                  *string    `json:"factorCode,omitempty"`
	FemaleDiagnosisCode         *string    `json:"femaleDiagnosisCode,omitempty"`
	MaleDiagnosisCode           *string    `json:"maleDiagnosisCode,omitempty"`
	SharedChild                 *bool      `json:"sharedChild,omitempty"`
	StemCellTreatment           *bool      `json:"stemCellTreatment,omitempty"`
	DiagnosisExplanation        *string    `json:"diagnosisExplanation,omitempty"`
	SelectedServiceDefinitionID *uuid.UUID `json:"selectedServiceDefinitionId,omitempty"`
	PlannedAdmissionDate        *string    `json:"plannedAdmissionDate,omitempty"`
}

type ReportSpecialtyRecord struct {
	ExternalReportNumber *string
	PreparationType      *string
	SchemaID             *uuid.UUID
	SpecialtyDetails     *SpecialtyDetails
}

type ReportDetailSchema struct {
	ID                          uuid.UUID
	ReportType                  string
	ReportSubtype               *string
	Version                     string
	AllowedDetailKeys           []string
	AllowedServiceDefinitionIDs []uuid.UUID
	PreparationTypes            []string
	SourceRef                   string
	EffectiveFrom               time.Time
	Status                      string
	CreatedAt                   time.Time
	CreatedBy                   *uuid.UUID
	ActivatedAt                 *time.Time
	RowVersion                  int64
}

// ReportSpecialtyStore is optional for legacy mock repositories. Production repository
// implements it; a request carrying new detail data fails closed without the store.
type ReportSpecialtyStore interface {
	GetReportSpecialty(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) (ReportSpecialtyRecord, error)
	SaveReportSpecialty(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, ReportSpecialtyRecord) error
	ActiveReportDetailSchema(context.Context, pgx.Tx, uuid.UUID, string, *string, time.Time) (*ReportDetailSchema, error)
	ReportDetailSchemaByID(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) (*ReportDetailSchema, error)
	ReportServiceDefinitionActive(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) (bool, error)
	ListReportDetailSchemas(context.Context, pgx.Tx, uuid.UUID, string, *string, bool) ([]ReportDetailSchema, error)
	CreateReportDetailSchema(context.Context, pgx.Tx, uuid.UUID, ReportDetailSchema) (ReportDetailSchema, error)
	ActivateReportDetailSchema(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, uuid.UUID, int64) (ReportDetailSchema, error)
}

var ErrReportDetailSchemaUnavailable = errors.New("health: report detail schema unavailable")

func reportSpecialtyStore(repo ReportRepository) ReportSpecialtyStore {
	store, _ := repo.(ReportSpecialtyStore)
	return store
}

func (s *Service) validateSpecialty(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID,
	reportType string, subtype *string, issuedAt time.Time, detail ReportSpecialtyRecord,
) (ReportSpecialtyRecord, error) {
	if detail.ExternalReportNumber != nil {
		value := strings.TrimSpace(*detail.ExternalReportNumber)
		if value == "" || utf8.RuneCountInString(value) > 128 {
			return detail, fieldError("externalReportNumber", "LENGTH", "1-128 karakter")
		}
		detail.ExternalReportNumber = &value
	}
	if detail.PreparationType != nil {
		value := strings.TrimSpace(*detail.PreparationType)
		if value == "" || len(value) > 64 || !reportCodePatternForSpecialty(value) {
			return detail, fieldError("preparationType", "FORMAT", "geçerli hazırlama türü kodu gerekli")
		}
		detail.PreparationType = &value
	}
	store := reportSpecialtyStore(s.reports)
	if store == nil {
		if detail.ExternalReportNumber != nil || detail.PreparationType != nil || detail.SpecialtyDetails != nil {
			return detail, ErrReportDetailSchemaUnavailable
		}
		return detail, nil
	}
	schema, err := store.ActiveReportDetailSchema(ctx, tx, tenantID, reportType, subtype, issuedAt)
	if err != nil {
		return detail, err
	}
	if schema == nil {
		if detail.SpecialtyDetails != nil || detail.PreparationType != nil {
			return detail, ErrReportDetailSchemaUnavailable
		}
		return detail, nil
	}
	if detail.PreparationType != nil {
		found := false
		for _, code := range schema.PreparationTypes {
			if code == *detail.PreparationType {
				found = true
				break
			}
		}
		if !found {
			return detail, fieldError("preparationType", "NOT_ALLOWED", "hazırlama türü etkin şemada tanımlı değil")
		}
	}
	if detail.SpecialtyDetails == nil {
		return detail, nil
	}
	d := detail.SpecialtyDetails
	if d.SchemaVersion != schema.Version {
		return detail, fieldError("specialtyDetails.schemaVersion", "MISMATCH", "etkin şema sürümü gerekli")
	}
	present := make(map[string]bool)
	if d.AttemptCount != nil {
		present["attemptCount"] = true
		if *d.AttemptCount < 0 || *d.AttemptCount > 1000 {
			return detail, fieldError("specialtyDetails.attemptCount", "RANGE", "0-1000 gerekli")
		}
	}
	for _, item := range []struct {
		key   string
		value *string
		max   int
	}{
		{"factorCode", d.FactorCode, 128},
		{"femaleDiagnosisCode", d.FemaleDiagnosisCode, 128},
		{"maleDiagnosisCode", d.MaleDiagnosisCode, 128},
		{"diagnosisExplanation", d.DiagnosisExplanation, 4000},
	} {
		if item.value != nil {
			present[item.key] = true
			if strings.TrimSpace(*item.value) == "" || utf8.RuneCountInString(*item.value) > item.max {
				return detail, fieldError("specialtyDetails."+item.key, "LENGTH", "değer boş veya fazla uzun")
			}
		}
	}
	if d.SharedChild != nil {
		present["sharedChild"] = true
	}
	if d.StemCellTreatment != nil {
		present["stemCellTreatment"] = true
	}
	if d.SelectedServiceDefinitionID != nil {
		present["selectedServiceDefinitionId"] = true
	}
	if d.PlannedAdmissionDate != nil {
		present["plannedAdmissionDate"] = true
		parsed, err := time.Parse("2006-01-02", *d.PlannedAdmissionDate)
		if err != nil || parsed.Format("2006-01-02") != *d.PlannedAdmissionDate {
			return detail, fieldError("specialtyDetails.plannedAdmissionDate", "FORMAT", "geçerli yatış tarihi gerekli")
		}
	}
	allowed := make(map[string]bool, len(schema.AllowedDetailKeys))
	for _, key := range schema.AllowedDetailKeys {
		allowed[key] = true
	}
	for key := range present {
		if !allowed[key] {
			return detail, fieldError("specialtyDetails."+key, "NOT_ALLOWED", "alan bu rapor türünde tanımlı değil")
		}
	}
	if id := d.SelectedServiceDefinitionID; id != nil {
		found := false
		for _, allowedID := range schema.AllowedServiceDefinitionIDs {
			if allowedID == *id {
				found = true
				break
			}
		}
		if !found {
			return detail, fieldError("specialtyDetails.selectedServiceDefinitionId", "NOT_ALLOWED", "hizmet etkin şemada tanımlı değil")
		}
		active, err := store.ReportServiceDefinitionActive(ctx, tx, tenantID, *id)
		if err != nil {
			return detail, err
		}
		if !active {
			return detail, fieldError("specialtyDetails.selectedServiceDefinitionId", "NOT_ALLOWED", "hizmet etkin değil")
		}
	}
	detail.SchemaID = &schema.ID
	return detail, nil
}

func validatePinnedSpecialtyHeader(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, store ReportSpecialtyStore,
	detail ReportSpecialtyRecord) (ReportSpecialtyRecord, error) {
	if detail.ExternalReportNumber != nil {
		v := strings.TrimSpace(*detail.ExternalReportNumber)
		if v == "" || utf8.RuneCountInString(v) > 128 {
			return detail, fieldError("externalReportNumber", "LENGTH", "1-128 karakter")
		}
		detail.ExternalReportNumber = &v
	}
	if detail.PreparationType != nil {
		v := strings.TrimSpace(*detail.PreparationType)
		if v == "" || len(v) > 64 || !reportCodePatternForSpecialty(v) {
			return detail, fieldError("preparationType", "FORMAT", "geçerli hazırlama türü kodu gerekli")
		}
		detail.PreparationType = &v
		if detail.SchemaID == nil {
			return detail, ErrReportDetailSchemaUnavailable
		}
		schema, err := store.ReportDetailSchemaByID(ctx, tx, tenantID, *detail.SchemaID)
		if err != nil {
			return detail, err
		}
		if schema == nil {
			return detail, ErrReportDetailSchemaUnavailable
		}
		allowed := false
		for _, code := range schema.PreparationTypes {
			if code == v {
				allowed = true
				break
			}
		}
		if !allowed {
			return detail, fieldError("preparationType", "NOT_ALLOWED", "hazırlama türü kayıtlı şemada tanımlı değil")
		}
	}
	return detail, nil
}

func reportCodePatternForSpecialty(s string) bool {
	if s == "" || s[0] < 'A' || s[0] > 'Z' {
		return false
	}
	for _, c := range s[1:] {
		if c < 'A' || c > 'Z' {
			if c < '0' || c > '9' {
				if c != '_' && c != '-' && c != '.' {
					return false
				}
			}
		}
	}
	return true
}

func sameOptionalString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (d *SpecialtyDetails) clone() (*SpecialtyDetails, error) {
	if d == nil {
		return nil, nil
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	var out SpecialtyDetails
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
