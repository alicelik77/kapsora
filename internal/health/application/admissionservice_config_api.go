package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

var ErrAdmissionServiceStale = errors.New("health: admission service selector changed")
var ErrAdmissionServiceProgramNotFound = errors.New("health: admission service program not found")

// ProgramAdmissionService is the effective selector for one active program. ETag
// fingerprints the entire tenant selector map so a concurrent change to another
// program cannot be silently lost by a subsequent update.
type ProgramAdmissionService struct {
	ProgramID                  uuid.UUID `json:"programId"`
	ServiceCode                string    `json:"serviceCode"`
	Configured                 bool      `json:"configured"`
	DefaultServiceCode         string    `json:"defaultServiceCode"`
	RequireReportAdmissionDate bool      `json:"requireReportAdmissionDate"`
	ETag                       string    `json:"-"`
}

// AdmissionConfigAuthority locks the current session, membership, and correlated
// tenant grants in the same transaction as the selector read or write.
type AdmissionConfigAuthority interface {
	CheckTx(context.Context, pgx.Tx, identity.RequestContext, bool) error
}

// WithAdmissionConfigAuthority is for constructors that wire the identity port
// after creating the health service.
func (s *Service) WithAdmissionConfigAuthority(authority AdmissionConfigAuthority) *Service {
	s.admissionConfigAuthority = authority
	return s
}

func admissionConfigAllowed(rc identity.RequestContext) bool {
	if rc.App != identity.AppBackoffice || rc.TenantID == uuid.Nil || rc.Principal.ActorID == uuid.Nil ||
		!rc.Has("program.manage") || !rc.Has("platform.tenant_settings.manage") {
		return false
	}
	for _, permission := range []string{"program.manage", "platform.tenant_settings.manage"} {
		valid := false
		for _, scope := range rc.PermissionScopes[permission] {
			if scope.Type == "TENANT" && !scope.ID.Valid && scope.ID.UUID == uuid.Nil {
				valid = true
			}
		}
		if !valid {
			return false
		}
	}
	return true
}

func configETag(cfg admissionServiceConfiguration) (string, error) {
	canonical, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(canonical)
	return `"` + hex.EncodeToString(hash[:]) + `"`, nil
}

func (s *Service) admissionConfigTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, programID uuid.UUID) (ProgramAdmissionService, admissionServiceConfiguration, error) {
	view := ProgramAdmissionService{ProgramID: programID, ServiceCode: AdmissionServiceCode, DefaultServiceCode: AdmissionServiceCode}
	status, err := s.stayRepo.AdmissionServiceConfigProgram(ctx, tx, rc.TenantID, programID)
	if err != nil {
		return view, admissionServiceConfiguration{}, err
	}
	if status != "ACTIVE" {
		return view, admissionServiceConfiguration{}, ErrAdmissionServiceProgramNotFound
	}
	raw, exists, err := s.stayRepo.AdmissionServiceSetting(ctx, tx, rc.TenantID)
	if err != nil {
		return view, admissionServiceConfiguration{}, err
	}
	cfg := admissionServiceConfiguration{Programs: make(map[string]string)}
	if exists {
		cfg, err = parseAdmissionServiceConfiguration(raw)
		if err != nil {
			return view, cfg, err
		}
	}
	if code, ok := cfg.Programs[programID.String()]; ok {
		view.ServiceCode, view.Configured = code, true
	}
	view.RequireReportAdmissionDate = cfg.ReportAdmissionRequiredPrograms[programID.String()]
	view.ETag, err = configETag(cfg)
	return view, cfg, err
}

// ReadProgramAdmissionService returns a bounded, secret-free selector and the
// strong version of the whole tenant map. Both permissions require tenant grant
// provenance in the backoffice app.
func (s *Service) ReadProgramAdmissionService(ctx context.Context, rc identity.RequestContext, programID uuid.UUID) (ProgramAdmissionService, error) {
	if !admissionConfigAllowed(rc) {
		return ProgramAdmissionService{}, identity.ErrPermissionDenied
	}
	if programID == uuid.Nil || s.stayRepo == nil {
		return ProgramAdmissionService{}, ErrAdmissionServiceConfiguration
	}
	if s.admissionConfigAuthority == nil {
		return ProgramAdmissionService{}, identity.ErrPermissionDenied
	}
	var out ProgramAdmissionService
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, false); err != nil {
			return err
		}
		var err error
		out, _, err = s.admissionConfigTx(ctx, tx, rc, programID)
		return err
	})
	return out, err
}

// ConfigureProgramAdmissionService checks If-Match after taking the same tenant
// lock as all selector writes. A stale request cannot erase another program's
// entry. The existing application command remains for trusted seed callers.
func (s *Service) ConfigureProgramAdmissionService(ctx context.Context, rc identity.RequestContext, programID uuid.UUID, code, expectedETag string, requireReportAdmissionDate ...bool) (ProgramAdmissionService, error) {
	if !admissionConfigAllowed(rc) {
		return ProgramAdmissionService{}, identity.ErrPermissionDenied
	}
	if !rc.StepUpValid {
		return ProgramAdmissionService{}, identity.ErrStepUpRequired
	}
	if programID == uuid.Nil || !admissionServiceCodePattern.MatchString(code) || s.stayRepo == nil {
		return ProgramAdmissionService{}, ErrAdmissionServiceConfiguration
	}
	if s.admissionConfigAuthority == nil {
		return ProgramAdmissionService{}, identity.ErrPermissionDenied
	}
	var out ProgramAdmissionService
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.stayRepo.LockAdmissionServiceConfigTenant(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true); err != nil {
			return err
		}
		current, cfg, err := s.admissionConfigTx(ctx, tx, rc, programID)
		if err != nil {
			return err
		}
		if expectedETag != current.ETag {
			return ErrAdmissionServiceStale
		}
		service, err := s.stayRepo.GetConfiguredAdmissionService(ctx, tx, rc.TenantID, code)
		if err != nil {
			return err
		}
		if !service.Active || !service.CategoryActive || service.CategoryDomain != "HEALTH" || !service.RequiresProvider ||
			service.DefaultUnitType != "NIGHT" || service.FulfillmentMode != "DIRECT" {
			return ErrAdmissionServiceConfiguration
		}
		requireReport := current.RequireReportAdmissionDate
		if len(requireReportAdmissionDate) > 0 {
			requireReport = requireReportAdmissionDate[0]
		}
		if cfg.Programs[programID.String()] != code || current.RequireReportAdmissionDate != requireReport {
			cfg.Programs[programID.String()] = code
			if cfg.ReportAdmissionRequiredPrograms == nil {
				cfg.ReportAdmissionRequiredPrograms = make(map[string]bool)
			}
			if requireReport {
				cfg.ReportAdmissionRequiredPrograms[programID.String()] = true
			} else {
				delete(cfg.ReportAdmissionRequiredPrograms, programID.String())
			}
			value, err := json.Marshal(cfg)
			if err != nil {
				return fmt.Errorf("encode admission service selector: %w", err)
			}
			if err := s.stayRepo.PutAdmissionServiceSetting(ctx, tx, rc.TenantID, value); err != nil {
				return err
			}
			if err := s.record(ctx, tx, rc, "health.admission_service.configure", "program", programID,
				map[string]any{"program_id": programID, "service_code": code, "require_report_admission_date": requireReport}); err != nil {
				return err
			}
		}
		out = ProgramAdmissionService{ProgramID: programID, ServiceCode: code, Configured: true,
			DefaultServiceCode: AdmissionServiceCode, RequireReportAdmissionDate: requireReport}
		out.ETag, err = configETag(cfg)
		return err
	})
	return out, err
}

// ValidateProgramAdmissionServiceReplay protects a stored successful PUT after
// generic idempotency has waited on its receipt lock.
func (s *Service) ValidateProgramAdmissionServiceReplay(ctx context.Context, rc identity.RequestContext, programID uuid.UUID) error {
	if !admissionConfigAllowed(rc) {
		return identity.ErrPermissionDenied
	}
	if s.admissionConfigAuthority == nil {
		return identity.ErrPermissionDenied
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true); err != nil {
			return err
		}
		_, _, err := s.admissionConfigTx(ctx, tx, rc, programID)
		return err
	})
}
