package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

const FinanceActivationValidatorVersion = "finance-field-parity-v1"

var (
	ErrFinanceAlreadyActive     = errors.New("healthfinancepolicy: finance field already active")
	ErrFinanceActivationBlocked = errors.New("healthfinancepolicy: finance field activation blocked")
	ErrFinanceReviewStale       = errors.New("healthfinancepolicy: finance activation review stale")
)

type FinanceActivationTuple struct {
	FieldKey         domain.Key
	CurrencySelector string
}

func (t FinanceActivationTuple) Valid() bool {
	switch t.FieldKey {
	case domain.BatchDecisionThreshold, domain.SettlementCheckerThreshold:
		return activationCurrency.MatchString(t.CurrencySelector)
	case domain.ReimbursementDuplicateWindowDays:
		return t.CurrencySelector == ""
	default:
		return false
	}
}

type FinanceActivationPreviewInput struct {
	FinanceActivationTuple
	ExpectedHeadID uuid.UUID
}

type ActivateFinanceFieldCommand struct {
	FinanceActivationPreviewInput
	ReviewFingerprint string
	Key               string
	ReasonCode        string
}

type FinanceActivationPreview struct {
	FinanceActivationTuple
	CheckedScheduleRevisionID uuid.UUID
	Active                    bool
	Ready                     bool
	Blockers                  []string
	LegacyValue               string
	LegacySource              ActivationSource
	CoverageDatePartitions    int
	CoveragePayerContexts     int
	ValidatorVersion          string
	ReviewFingerprint         string
}

type FinanceActivationRecord struct {
	ActivationID              uuid.UUID
	FieldKey                  domain.Key
	CurrencySelector          string
	CheckedScheduleRevisionID uuid.UUID
	CreatedAt                 time.Time
}

type FinanceActivationRepository interface {
	ListFinanceActivations(context.Context, identity.RequestContext) ([]FinanceActivationRecord, error)
	PreviewFinanceActivation(context.Context, identity.RequestContext, FinanceActivationPreviewInput) (FinanceActivationPreview, error)
	ActivateFinanceField(context.Context, identity.RequestContext, ActivateFinanceFieldCommand) (CommandResult, error)
}

func (s *Service) financeActivationRepository() (FinanceActivationRepository, error) {
	r, ok := s.Repository.(FinanceActivationRepository)
	if !ok {
		return nil, ErrInvalid
	}
	return r, nil
}

func (s *Service) ListFinanceActivations(ctx context.Context, rc identity.RequestContext) ([]FinanceActivationRecord, error) {
	r, err := s.financeActivationRepository()
	if err != nil {
		return nil, err
	}
	return r.ListFinanceActivations(ctx, rc)
}

func (s *Service) PreviewFinanceActivation(ctx context.Context, rc identity.RequestContext, in FinanceActivationPreviewInput) (FinanceActivationPreview, error) {
	if !in.Valid() || in.ExpectedHeadID == uuid.Nil {
		return FinanceActivationPreview{}, ErrInvalid
	}
	r, err := s.financeActivationRepository()
	if err != nil {
		return FinanceActivationPreview{}, err
	}
	return r.PreviewFinanceActivation(ctx, rc, in)
}

func (s *Service) ActivateFinanceField(ctx context.Context, rc identity.RequestContext, in ActivateFinanceFieldCommand) (CommandResult, error) {
	if !in.Valid() || in.ExpectedHeadID == uuid.Nil || !activationFingerprint.MatchString(in.ReviewFingerprint) || !validCommon(in.Key, in.ReasonCode) {
		return CommandResult{}, ErrInvalid
	}
	r, err := s.financeActivationRepository()
	if err != nil {
		return CommandResult{}, err
	}
	return r.ActivateFinanceField(ctx, rc, in)
}
