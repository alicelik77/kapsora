package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

var (
	ErrAdmissionAlreadyActive     = errors.New("healthfinancepolicy: admission policy already active")
	ErrAdmissionActivationBlocked = errors.New("healthfinancepolicy: admission activation blocked")
	ErrAdmissionReviewStale       = errors.New("healthfinancepolicy: admission activation review stale")
)

const (
	AdmissionActivationValidatorVersion = "admission-parity-v1"
	AdmissionDateBasis                  = "tenant_calendar_day"
	AdmissionLegacyDateBasis            = "utc_calendar_day"
	AdmissionDateTransitionAck          = "utc_to_tenant_calendar_day_v1"
)

type AdmissionActivationPreviewInput struct{ ExpectedHeadID uuid.UUID }

type ActivateAdmissionCommand struct {
	AdmissionActivationPreviewInput
	ReviewFingerprint string
	TenantZone        string
	DateBasis         string
	DateTransitionAck string
	Key               string
	ReasonCode        string
}

type AdmissionActivationPreview struct {
	CheckedScheduleRevisionID uuid.UUID
	Ready                     bool
	Blockers                  []string
	LegacyDateBasis           string
	DateBasis                 string
	TenantZone                string
	OutcomeParityProven       bool
	NumericParityProven       bool
	BackdateSource            ActivationSource
	FutureSource              ActivationSource
	LegacyBackdateDays        *int
	LegacyFutureDays          *int
	CoverageDatePartitions    int
	ReviewFingerprint         string
}

type AdmissionActivationRecord struct {
	ActivationID              uuid.UUID
	CheckedScheduleRevisionID uuid.UUID
	TenantZone                string
	DateBasis                 string
	DateTransitionAck         string
	CreatedAt                 time.Time
}

type AdmissionActivationRepository interface {
	GetAdmissionActivation(context.Context, identity.RequestContext) (*AdmissionActivationRecord, error)
	PreviewAdmissionActivation(context.Context, identity.RequestContext, AdmissionActivationPreviewInput) (AdmissionActivationPreview, error)
	ActivateAdmission(context.Context, identity.RequestContext, ActivateAdmissionCommand) (CommandResult, error)
}

func (s *Service) admissionActivationRepository() (AdmissionActivationRepository, error) {
	r, ok := s.Repository.(AdmissionActivationRepository)
	if !ok {
		return nil, ErrInvalid
	}
	return r, nil
}

func (s *Service) GetAdmissionActivation(ctx context.Context, rc identity.RequestContext) (*AdmissionActivationRecord, error) {
	r, e := s.admissionActivationRepository()
	if e != nil {
		return nil, e
	}
	return r.GetAdmissionActivation(ctx, rc)
}

func (s *Service) PreviewAdmissionActivation(ctx context.Context, rc identity.RequestContext, in AdmissionActivationPreviewInput) (AdmissionActivationPreview, error) {
	if in.ExpectedHeadID == uuid.Nil {
		return AdmissionActivationPreview{}, ErrInvalid
	}
	r, e := s.admissionActivationRepository()
	if e != nil {
		return AdmissionActivationPreview{}, e
	}
	return r.PreviewAdmissionActivation(ctx, rc, in)
}

func (s *Service) ActivateAdmission(ctx context.Context, rc identity.RequestContext, in ActivateAdmissionCommand) (CommandResult, error) {
	if in.ExpectedHeadID == uuid.Nil || !activationFingerprint.MatchString(in.ReviewFingerprint) || in.TenantZone == "" || in.DateBasis != AdmissionDateBasis || in.DateTransitionAck != AdmissionDateTransitionAck || !validCommon(in.Key, in.ReasonCode) {
		return CommandResult{}, ErrInvalid
	}
	r, e := s.admissionActivationRepository()
	if e != nil {
		return CommandResult{}, e
	}
	return r.ActivateAdmission(ctx, rc, in)
}
