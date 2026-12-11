package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

var admissionServiceCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)

type admissionServiceConfiguration struct {
	Programs                        map[string]string `json:"programs"`
	ReportAdmissionRequiredPrograms map[string]bool   `json:"reportAdmissionRequiredPrograms,omitempty"`
}

func parseAdmissionServiceConfiguration(raw []byte) (admissionServiceConfiguration, error) {
	cfg := admissionServiceConfiguration{Programs: make(map[string]string)}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return cfg, ErrAdmissionServiceConfiguration
	}
	if !decoder.More() {
		return cfg, ErrAdmissionServiceConfiguration
	}
	key, err := decoder.Token()
	if err != nil || key != "programs" {
		return cfg, ErrAdmissionServiceConfiguration
	}
	start, err = decoder.Token()
	if err != nil || start != json.Delim('{') {
		return cfg, ErrAdmissionServiceConfiguration
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return cfg, ErrAdmissionServiceConfiguration
		}
		programID, ok := key.(string)
		if !ok {
			return cfg, ErrAdmissionServiceConfiguration
		}
		if _, duplicate := cfg.Programs[programID]; duplicate {
			return cfg, ErrAdmissionServiceConfiguration
		}
		value, err := decoder.Token()
		if err != nil {
			return cfg, ErrAdmissionServiceConfiguration
		}
		code, ok := value.(string)
		if !ok {
			return cfg, ErrAdmissionServiceConfiguration
		}
		cfg.Programs[programID] = code
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return cfg, ErrAdmissionServiceConfiguration
	}
	if decoder.More() {
		key, err := decoder.Token()
		if err != nil || key != "reportAdmissionRequiredPrograms" {
			return cfg, ErrAdmissionServiceConfiguration
		}
		start, err := decoder.Token()
		if err != nil || start != json.Delim('{') {
			return cfg, ErrAdmissionServiceConfiguration
		}
		cfg.ReportAdmissionRequiredPrograms = make(map[string]bool)
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return cfg, ErrAdmissionServiceConfiguration
			}
			programID, ok := key.(string)
			if !ok || cfg.ReportAdmissionRequiredPrograms[programID] {
				return cfg, ErrAdmissionServiceConfiguration
			}
			value, err := decoder.Token()
			if err != nil || value != true {
				return cfg, ErrAdmissionServiceConfiguration
			}
			cfg.ReportAdmissionRequiredPrograms[programID] = true
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return cfg, ErrAdmissionServiceConfiguration
		}
		if decoder.More() {
			return cfg, ErrAdmissionServiceConfiguration
		}
	}
	end, err = decoder.Token()
	if err != nil || end != json.Delim('}') {
		return cfg, ErrAdmissionServiceConfiguration
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return cfg, ErrAdmissionServiceConfiguration
	}
	for key, code := range cfg.Programs {
		id, err := uuid.Parse(key)
		if err != nil || id.String() != key || !admissionServiceCodePattern.MatchString(code) {
			return cfg, ErrAdmissionServiceConfiguration
		}
	}
	for key := range cfg.ReportAdmissionRequiredPrograms {
		id, err := uuid.Parse(key)
		if err != nil || id.String() != key {
			return cfg, ErrAdmissionServiceConfiguration
		}
	}
	return cfg, nil
}

// resolveAdmissionService is called only after a scoped case has been read. It accepts the
// trusted case's program/enrollment, never a request-supplied service. No setting or no
// program entry follows the historical INPATIENT_DAY lookup and validation order.
func (s *Service) resolveAdmissionService(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, episode StayCaseRecord, admissionAt time.Time) (AdmissionServiceRecord, error) {
	raw, exists, err := s.stayRepo.AdmissionServiceSetting(ctx, tx, tenantID)
	if err != nil {
		return AdmissionServiceRecord{}, err
	}
	if !exists {
		return s.stayRepo.GetAdmissionService(ctx, tx, tenantID, AdmissionServiceCode)
	}
	cfg, err := parseAdmissionServiceConfiguration(raw)
	if err != nil {
		return AdmissionServiceRecord{}, err
	}
	code, configured := cfg.Programs[episode.ProgramID.String()]
	if !configured {
		return s.stayRepo.GetAdmissionService(ctx, tx, tenantID, AdmissionServiceCode)
	}
	service, err := s.stayRepo.GetConfiguredAdmissionService(ctx, tx, tenantID, code)
	if err != nil {
		return AdmissionServiceRecord{}, err
	}
	if !service.Active || !service.CategoryActive || service.CategoryDomain != "HEALTH" || !service.RequiresProvider ||
		service.DefaultUnitType != "NIGHT" || service.FulfillmentMode != "DIRECT" {
		return AdmissionServiceRecord{}, ErrAdmissionServiceConfiguration
	}
	count, err := s.stayRepo.CountAdmissionMappings(ctx, tx, tenantID, episode.EnrollmentID, episode.ProgramID, service.ID, admissionAt)
	if err != nil {
		return AdmissionServiceRecord{}, err
	}
	if count != 1 {
		return AdmissionServiceRecord{}, ErrAdmissionServiceConfiguration
	}
	return service, nil
}

// ConfigureAdmissionService is the narrow audited application command for an explicit
// program override. It merges one entry under a tenant lock and preserves all other
// entries. A malformed existing value is never silently repaired.
func (s *Service) ConfigureAdmissionService(ctx context.Context, rc identity.RequestContext, programID uuid.UUID, code string) error {
	if !rc.Has("program.manage") || !rc.Has("platform.tenant_settings.manage") || len(rc.Scopes) != 0 {
		return identity.ErrPermissionDenied
	}
	if programID == uuid.Nil || !admissionServiceCodePattern.MatchString(code) {
		return ErrAdmissionServiceConfiguration
	}
	if s.stayRepo == nil {
		return ErrAdmissionServiceConfiguration
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.stayRepo.LockAdmissionServiceConfigTenant(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		status, err := s.stayRepo.AdmissionServiceConfigProgram(ctx, tx, rc.TenantID, programID)
		if err != nil || status != "ACTIVE" {
			return ErrAdmissionServiceConfiguration
		}
		service, err := s.stayRepo.GetConfiguredAdmissionService(ctx, tx, rc.TenantID, code)
		if err != nil {
			return err
		}
		if !service.Active || !service.CategoryActive || service.CategoryDomain != "HEALTH" || !service.RequiresProvider ||
			service.DefaultUnitType != "NIGHT" || service.FulfillmentMode != "DIRECT" {
			return ErrAdmissionServiceConfiguration
		}
		raw, exists, err := s.stayRepo.AdmissionServiceSetting(ctx, tx, rc.TenantID)
		if err != nil {
			return err
		}
		cfg := admissionServiceConfiguration{Programs: make(map[string]string)}
		if exists {
			cfg, err = parseAdmissionServiceConfiguration(raw)
			if err != nil {
				return err
			}
		}
		if cfg.Programs[programID.String()] == code {
			return nil
		}
		cfg.Programs[programID.String()] = code
		value, err := json.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("encode admission service setting: %w", err)
		}
		if err := s.stayRepo.PutAdmissionServiceSetting(ctx, tx, rc.TenantID, value); err != nil {
			return err
		}
		return s.record(ctx, tx, rc, "health.admission_service.configure", "program", programID,
			map[string]any{"program_id": programID, "service_code": code})
	})
}

func (s *Service) originalAdmissionService(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, current StayRecord, episode StayCaseRecord) (uuid.UUID, error) {
	lines, err := s.stayRepo.OriginalAdmissionRequestLines(ctx, tx, tenantID, current.ServiceRequestID)
	if err != nil {
		return uuid.Nil, err
	}
	if len(lines) != 1 {
		return uuid.Nil, ErrAdmissionRequestLineage
	}
	line := lines[0]
	if line.PersonID != episode.PersonID || line.EnrollmentID != episode.EnrollmentID || line.ProgramID != episode.ProgramID ||
		!line.ProviderOrganizationID.Valid || line.ProviderOrganizationID.UUID != current.ProviderOrganizationID ||
		line.RequestType != "PREAUTHORIZATION" || line.VersionStatus != "SUBMITTED" || line.ServiceDefinitionID == uuid.Nil || line.UnitType != "NIGHT" {
		return uuid.Nil, ErrAdmissionRequestLineage
	}
	return line.ServiceDefinitionID, nil
}
