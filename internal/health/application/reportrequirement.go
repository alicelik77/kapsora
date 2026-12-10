package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

var ErrReportRequirementInvalid = errors.New("health: invalid report requirement")
var ErrReportRequirementStale = errors.New("health: stale report requirement")

type ReportRequirement struct {
	ID                      uuid.UUID  `json:"id"`
	ProgramID               uuid.UUID  `json:"programId"`
	ServiceDefinitionID     uuid.UUID  `json:"serviceDefinitionId"`
	SupersedesRequirementID *uuid.UUID `json:"supersedesRequirementId"`
	SchemaVersion           string     `json:"schemaVersion"`
	Required                bool       `json:"required"`
	ReportType              string     `json:"reportType"`
	ReportSubtype           *string    `json:"reportSubtype"`
	EffectiveFrom           time.Time  `json:"effectiveFrom"`
	EffectiveTo             *time.Time `json:"effectiveTo"`
	SourceRef               string     `json:"sourceRef"`
	Status                  string     `json:"status"`
	CreatedAt               time.Time  `json:"createdAt"`
	CreatedBy               uuid.UUID  `json:"-"`
	ActivatedAt             *time.Time `json:"activatedAt"`
	RowVersion              int64      `json:"rowVersion"`
}

type RequiredReportRequest struct {
	TenantID               uuid.UUID
	ProgramID              uuid.UUID
	PersonID               uuid.UUID
	ServiceDefinitionID    uuid.UUID
	ServiceDate            time.Time
	CaseID                 *uuid.UUID
	ProviderOrganizationID *uuid.UUID
	SelectedReportID       *uuid.UUID
}

type RequiredReportResolution struct {
	Required               bool
	RequirementID          *uuid.UUID
	RequirementVersion     string
	RequirementSourceRef   string
	RequirementActivatedAt *time.Time
	ReportID               *uuid.UUID
	ReportVersionNo        int
	ReportDocumentIDs      []uuid.UUID
	ReasonCode             string
	Ambiguous              bool
}

const (
	RequiredReportMissing   = "REQUIRED_REPORT_MISSING"
	RequiredReportAmbiguous = "REQUIRED_REPORT_AMBIGUOUS"
	RequiredReportInvalid   = "REQUIRED_REPORT_INVALID"
)

type ReportRequirementCandidate struct {
	ID          uuid.UUID   `json:"id"`
	Reference   string      `json:"reference"`
	VersionNo   int         `json:"versionNo"`
	ValidFrom   time.Time   `json:"validFrom"`
	ValidTo     time.Time   `json:"validTo"`
	DocumentIDs []uuid.UUID `json:"-"`
}

type reportRequirementStore interface {
	ListReportRequirements(context.Context, pgx.Tx, uuid.UUID, *uuid.UUID, *uuid.UUID, bool) ([]ReportRequirement, error)
	CreateReportRequirement(context.Context, pgx.Tx, uuid.UUID, ReportRequirement) (ReportRequirement, error)
	ActivateReportRequirement(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, uuid.UUID, int64) (ReportRequirement, error)
	ActiveReportRequirement(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, uuid.UUID, time.Time) (*ReportRequirement, error)
	RequiredReportAtSubmit(context.Context, pgx.Tx, RequiredReportRequest, time.Time) (bool, error)
	ReportRequirementCandidates(context.Context, pgx.Tx, RequiredReportRequest, ReportRequirement, int) ([]ReportRequirementCandidate, error)
	LockReportRequirementEvidence(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) ([]uuid.UUID, error)
}

func (s *Service) requirementStore() reportRequirementStore {
	store, _ := s.reports.(reportRequirementStore)
	return store
}

func (s *Service) ResolveRequiredReport(ctx context.Context, tx pgx.Tx, in RequiredReportRequest) (RequiredReportResolution, error) {
	store := s.requirementStore()
	if store == nil {
		return RequiredReportResolution{}, ErrReportRequirementInvalid
	}
	if in.TenantID == uuid.Nil || in.ProgramID == uuid.Nil || in.PersonID == uuid.Nil || in.ServiceDefinitionID == uuid.Nil || in.ServiceDate.IsZero() {
		return RequiredReportResolution{}, ErrReportRequirementInvalid
	}
	requirement, err := store.ActiveReportRequirement(ctx, tx, in.TenantID, in.ProgramID, in.ServiceDefinitionID, in.ServiceDate)
	if err != nil {
		return RequiredReportResolution{}, err
	}
	if requirement == nil || !requirement.Required {
		return RequiredReportResolution{}, nil
	}
	id := requirement.ID
	out := RequiredReportResolution{Required: true, RequirementID: &id, RequirementVersion: requirement.SchemaVersion, RequirementSourceRef: requirement.SourceRef, RequirementActivatedAt: requirement.ActivatedAt, ReasonCode: RequiredReportMissing}
	candidates, err := store.ReportRequirementCandidates(ctx, tx, in, *requirement, 2)
	if err != nil {
		return RequiredReportResolution{}, err
	}
	if in.SelectedReportID != nil {
		out.ReasonCode = RequiredReportInvalid
		for _, candidate := range candidates {
			if candidate.ID == *in.SelectedReportID {
				return resolveLockedReport(ctx, tx, store, in.TenantID, *requirement, out, candidate)
			}
		}
		return out, nil
	}
	if len(candidates) == 0 {
		return out, nil
	}
	if len(candidates) > 1 {
		out.ReasonCode = RequiredReportAmbiguous
		out.Ambiguous = true
		return out, nil
	}
	return resolveLockedReport(ctx, tx, store, in.TenantID, *requirement, out, candidates[0])
}

// RequiredReportAtSubmit checks the publication history for a legacy claim
// snapshot. A later supersession cannot erase a requirement that applied when
// the version was submitted, while a later publication cannot reach backward.
func (s *Service) RequiredReportAtSubmit(ctx context.Context, tx pgx.Tx, in RequiredReportRequest, submittedAt time.Time) (bool, error) {
	store := s.requirementStore()
	if store == nil || in.TenantID == uuid.Nil || in.ProgramID == uuid.Nil || in.ServiceDefinitionID == uuid.Nil || in.ServiceDate.IsZero() || submittedAt.IsZero() {
		return false, ErrReportRequirementInvalid
	}
	return store.RequiredReportAtSubmit(ctx, tx, in, submittedAt)
}

func resolveLockedReport(ctx context.Context, tx pgx.Tx, store reportRequirementStore, tenantID uuid.UUID, requirement ReportRequirement, out RequiredReportResolution, c ReportRequirementCandidate) (RequiredReportResolution, error) {
	ids, err := store.LockReportRequirementEvidence(ctx, tx, tenantID, c.ID, requirement.ReportType)
	if err != nil {
		return RequiredReportResolution{}, err
	}
	if len(ids) == 0 {
		if out.ReasonCode == RequiredReportMissing {
			out.ReasonCode = RequiredReportInvalid
		}
		return out, nil
	}
	id := c.ID
	out.ReportID = &id
	out.ReportVersionNo = c.VersionNo
	out.ReportDocumentIDs = ids
	out.ReasonCode = ""
	return out, nil
}

func validateReportRequirement(in ReportRequirement) error {
	if in.ProgramID == uuid.Nil || in.ServiceDefinitionID == uuid.Nil || len(in.SchemaVersion) < 1 || len(in.SchemaVersion) > 64 || !reportCodePatternForSpecialty(in.ReportType) || (in.ReportSubtype != nil && !reportCodePatternForSpecialty(*in.ReportSubtype)) || len(strings.TrimSpace(in.SourceRef)) < 1 || len(in.SourceRef) > 500 || in.EffectiveFrom.IsZero() || (in.EffectiveTo != nil && in.EffectiveTo.Before(in.EffectiveFrom)) {
		return ErrReportRequirementInvalid
	}
	return nil
}

func (s *Service) ListReportRequirements(ctx context.Context, rc identity.RequestContext, programID, serviceID *uuid.UUID, includeInactive bool) ([]ReportRequirement, error) {
	if !admissionConfigAllowed(rc) {
		return nil, identity.ErrPermissionDenied
	}
	store := s.requirementStore()
	if store == nil || s.admissionConfigAuthority == nil {
		return nil, identity.ErrPermissionDenied
	}
	var out []ReportRequirement
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, false); err != nil {
			return err
		}
		var err error
		out, err = store.ListReportRequirements(ctx, tx, rc.TenantID, programID, serviceID, includeInactive)
		return err
	})
	return out, err
}

func (s *Service) CreateReportRequirement(ctx context.Context, rc identity.RequestContext, in ReportRequirement) (ReportRequirement, error) {
	if !admissionConfigAllowed(rc) {
		return ReportRequirement{}, identity.ErrPermissionDenied
	}
	if !rc.StepUpValid {
		return ReportRequirement{}, identity.ErrStepUpRequired
	}
	if err := validateReportRequirement(in); err != nil {
		return ReportRequirement{}, err
	}
	store := s.requirementStore()
	if store == nil || s.admissionConfigAuthority == nil {
		return ReportRequirement{}, identity.ErrPermissionDenied
	}
	var out ReportRequirement
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true); err != nil {
			return err
		}
		in.CreatedBy = rc.Principal.ActorID
		var err error
		out, err = store.CreateReportRequirement(ctx, tx, rc.TenantID, in)
		if err != nil {
			return err
		}
		return s.record(ctx, tx, rc, "medical_report.requirement.create", "MEDICAL_REPORT_REQUIREMENT", out.ID, map[string]any{"requirement_id": out.ID, "version": out.SchemaVersion})
	})
	return out, err
}

func (s *Service) ActivateReportRequirement(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64) (ReportRequirement, error) {
	if !admissionConfigAllowed(rc) {
		return ReportRequirement{}, identity.ErrPermissionDenied
	}
	if !rc.StepUpValid {
		return ReportRequirement{}, identity.ErrStepUpRequired
	}
	if id == uuid.Nil || expected < 1 {
		return ReportRequirement{}, ErrReportRequirementInvalid
	}
	store := s.requirementStore()
	if store == nil || s.admissionConfigAuthority == nil {
		return ReportRequirement{}, identity.ErrPermissionDenied
	}
	var out ReportRequirement
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.admissionConfigAuthority.CheckTx(ctx, tx, rc, true); err != nil {
			return err
		}
		var err error
		out, err = store.ActivateReportRequirement(ctx, tx, rc.TenantID, id, rc.Principal.ActorID, expected)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrReportRequirementStale
		}
		if err != nil {
			return err
		}
		return s.record(ctx, tx, rc, "medical_report.requirement.activate", "MEDICAL_REPORT_REQUIREMENT", out.ID, map[string]any{"requirement_id": out.ID, "version": out.SchemaVersion})
	})
	return out, err
}

func (s *Service) ValidateReportRequirementReplay(ctx context.Context, rc identity.RequestContext) error {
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

// ListRequiredReportCandidates exposes only report identifiers and dates after clinical
// permission, provider scope and sensitive-purpose checks. A financial caller sees none.
func (s *Service) ListRequiredReportCandidates(ctx context.Context, rc identity.RequestContext, in RequiredReportRequest, access AccessRequest) ([]ReportRequirementCandidate, error) {
	if !rc.Has(PermissionCaseRead) || !rc.Has(PermissionClinicalRead) || access.FinancialOnly || in.TenantID != rc.TenantID {
		return nil, identity.ErrPermissionDenied
	}
	store := s.requirementStore()
	if store == nil {
		return nil, ErrReportRequirementInvalid
	}
	var out []ReportRequirementCandidate
	var denied *ReportRequirementCandidate
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.validateAccess(ctx, tx, access); err != nil {
			return err
		}
		requirement, err := store.ActiveReportRequirement(ctx, tx, in.TenantID, in.ProgramID, in.ServiceDefinitionID, in.ServiceDate)
		if err != nil || requirement == nil || !requirement.Required {
			return err
		}
		candidates, err := store.ReportRequirementCandidates(ctx, tx, in, *requirement, 50)
		if err != nil {
			return err
		}
		out = make([]ReportRequirementCandidate, 0, len(candidates))
		for _, c := range candidates {
			report, err := s.reports.GetReport(ctx, tx, rc.TenantID, c.ID, healthPermissionScopeFor(rc, PermissionCaseRead))
			if errors.Is(err, ErrReportNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			decision, err := decide(rc, report.CaseSensitivity, access, ClinicalResource{PersonID: report.PersonID, ProviderOrganizationID: report.IssuingProviderOrganizationID})
			if errors.Is(err, ErrAccessPurposeRequired) {
				denied = &c
				return err
			}
			if err != nil {
				return err
			}
			if decision.projection != ProjectionClinical {
				continue
			}
			if err := s.recordAccess(ctx, tx, rc, report.PersonID, domain.AggregateMedicalReport, c.ID, audit.AccessSearch, access, audit.OutcomeSuccess); err != nil {
				return err
			}
			c.DocumentIDs = nil
			out = append(out, c)
		}
		return nil
	})
	if errors.Is(err, ErrAccessPurposeRequired) && denied != nil {
		_ = s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
			return s.recordAccess(ctx, tx, rc, in.PersonID, domain.AggregateMedicalReport, denied.ID, audit.AccessSearch, access, audit.OutcomeDenied)
		})
	}
	return out, err
}
