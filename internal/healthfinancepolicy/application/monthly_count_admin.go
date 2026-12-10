package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

var (
	ErrMonthlyCountAlreadyActive     = errors.New("healthfinancepolicy: monthly count already active")
	ErrMonthlyCountActivationBlocked = errors.New("healthfinancepolicy: monthly count activation blocked")
	ErrMonthlyCountReviewStale       = errors.New("healthfinancepolicy: monthly count review stale")
)

type MonthlyCountActivation struct {
	ID                              uuid.UUID `json:"id"`
	CheckedCountScheduleID          uuid.UUID `json:"checkedCountScheduleId"`
	CheckedCountActivationID        uuid.UUID `json:"checkedCountActivationId"`
	CheckedEligibilityPublicationID uuid.UUID `json:"checkedEligibilityPublicationId"`
	CheckedEligibilityActivationID  uuid.UUID `json:"checkedEligibilityActivationId"`
	CapturedZone                    string    `json:"capturedZone"`
	CreatedAt                       time.Time `json:"createdAt"`
}
type MonthlyCountActivationPreview struct {
	Ready                           bool      `json:"ready"`
	Active                          bool      `json:"active"`
	Blockers                        []string  `json:"blockers"`
	CheckedCountScheduleID          uuid.UUID `json:"checkedCountScheduleId"`
	CheckedCountActivationID        uuid.UUID `json:"checkedCountActivationId"`
	CheckedEligibilityPublicationID uuid.UUID `json:"checkedEligibilityPublicationId"`
	CheckedEligibilityActivationID  uuid.UUID `json:"checkedEligibilityActivationId"`
	CapturedZone                    string    `json:"capturedZone"`
	ExceptionRuleCount              int       `json:"exceptionRuleCount"`
	ReviewFingerprint               string    `json:"reviewFingerprint"`
	ValidatorVersion                string    `json:"validatorVersion"`
}
type ActivateMonthlyCount struct {
	ExpectedEligibilityPublicationID                        uuid.UUID
	ReviewFingerprint, AcknowledgementCode, ReasonCode, Key string
}
type MonthlyCountActivationResult struct {
	ActivationID             uuid.UUID `json:"activationId"`
	EligibilityPublicationID uuid.UUID `json:"eligibilityPublicationId"`
	Replayed                 bool      `json:"-"`
}
type MonthlyCountAdministration interface {
	GetMonthlyCountActivation(context.Context, identity.RequestContext) (*MonthlyCountActivation, error)
	PreviewMonthlyCountActivation(context.Context, identity.RequestContext, uuid.UUID) (MonthlyCountActivationPreview, error)
	ActivateMonthlyCount(context.Context, identity.RequestContext, ActivateMonthlyCount) (MonthlyCountActivationResult, error)
	PreviewMonthlyCount(context.Context, identity.RequestContext, uuid.UUID) (MonthlyCountFactualPreview, error)
}

type MonthlyCountFactualPreview struct {
	MonthlyCountEvaluation
	Definition      *MonthlyCountException
	PopulationKnown bool
}

func (s *Service) monthlyCountAdmin() (MonthlyCountAdministration, error) {
	if s == nil || s.Repository == nil {
		return nil, ErrInvalid
	}
	r, ok := s.Repository.(MonthlyCountAdministration)
	if !ok {
		return nil, ErrInvalid
	}
	return r, nil
}
func (s *Service) GetMonthlyCountActivation(ctx context.Context, rc identity.RequestContext) (*MonthlyCountActivation, error) {
	r, e := s.monthlyCountAdmin()
	if e != nil {
		return nil, e
	}
	return r.GetMonthlyCountActivation(ctx, rc)
}
func (s *Service) PreviewMonthlyCountActivation(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (MonthlyCountActivationPreview, error) {
	r, e := s.monthlyCountAdmin()
	if e != nil {
		return MonthlyCountActivationPreview{}, e
	}
	if id == uuid.Nil {
		return MonthlyCountActivationPreview{}, ErrInvalid
	}
	return r.PreviewMonthlyCountActivation(ctx, rc, id)
}
func (s *Service) ActivateMonthlyCount(ctx context.Context, rc identity.RequestContext, in ActivateMonthlyCount) (MonthlyCountActivationResult, error) {
	r, e := s.monthlyCountAdmin()
	if e != nil {
		return MonthlyCountActivationResult{}, e
	}
	if in.ExpectedEligibilityPublicationID == uuid.Nil || in.AcknowledgementCode != MonthlyCountAcknowledgement || !activationFingerprint.MatchString(in.ReviewFingerprint) || !validBatchEligibilityCommand(in.Key, in.ReasonCode) {
		return MonthlyCountActivationResult{}, ErrInvalid
	}
	return r.ActivateMonthlyCount(ctx, rc, in)
}

func (s *Service) PreviewMonthlyCount(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (MonthlyCountFactualPreview, error) {
	r, e := s.monthlyCountAdmin()
	if e != nil {
		return MonthlyCountFactualPreview{}, e
	}
	if id == uuid.Nil {
		return MonthlyCountFactualPreview{}, ErrInvalid
	}
	return r.PreviewMonthlyCount(ctx, rc, id)
}
