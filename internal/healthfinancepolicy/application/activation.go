package application

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

const ActivationValidatorVersion = "invoice-parity-v1"

var (
	ErrActivationBlocked = errors.New("healthfinancepolicy: invoice activation blocked")
	ErrAlreadyActive     = errors.New("healthfinancepolicy: invoice field already active")
	ErrReviewStale       = errors.New("healthfinancepolicy: invoice activation review stale")
)

var activationCurrency = regexp.MustCompile(`^[A-Z]{3}$`)
var activationFingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ActivationTuple identifies one independently activated invoice gate. Image's
// CheckingCurrency is proof context only and never part of its stored selector.
type ActivationTuple struct {
	FieldKey         domain.Key
	CurrencySelector string
	CheckingCurrency string
}

func (t ActivationTuple) Valid() bool {
	switch t.FieldKey {
	case domain.AllocationTolerance:
		return activationCurrency.MatchString(t.CurrencySelector) && t.CheckingCurrency == t.CurrencySelector
	case domain.InvoiceRequiresImage:
		return t.CurrencySelector == "" && activationCurrency.MatchString(t.CheckingCurrency)
	default:
		return false
	}
}

type ActivationPreviewInput struct {
	ActivationTuple
	ExpectedHeadID uuid.UUID
}

type ActivateInvoiceFieldCommand struct {
	ActivationPreviewInput
	ReviewFingerprint string
	Key               string
	ReasonCode        string
}

type ActivationSource struct {
	Status          InventoryStatus
	NormalizedValue string
	RowVersion      int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type ActivationPreview struct {
	ActivationTuple
	CheckedScheduleRevisionID uuid.UUID
	Ready                     bool
	Blockers                  []string
	LegacyValue               string
	LegacySource              ActivationSource
	CoverageDatePartitions    int
	CoveragePayerContexts     int
	ReviewFingerprint         string
}

type ActivationRecord struct {
	ActivationID              uuid.UUID
	FieldKey                  domain.Key
	CurrencySelector          string
	CheckedScheduleRevisionID uuid.UUID
	CreatedAt                 time.Time
}

type ActivationRepository interface {
	ListInvoiceActivations(context.Context, identity.RequestContext) ([]ActivationRecord, error)
	PreviewInvoiceActivation(context.Context, identity.RequestContext, ActivationPreviewInput) (ActivationPreview, error)
	ActivateInvoiceField(context.Context, identity.RequestContext, ActivateInvoiceFieldCommand) (CommandResult, error)
}

func (s *Service) activationRepository() (ActivationRepository, error) {
	r, ok := s.Repository.(ActivationRepository)
	if !ok {
		return nil, ErrInvalid
	}
	return r, nil
}

func (s *Service) ListInvoiceActivations(ctx context.Context, rc identity.RequestContext) ([]ActivationRecord, error) {
	r, err := s.activationRepository()
	if err != nil {
		return nil, err
	}
	return r.ListInvoiceActivations(ctx, rc)
}

func (s *Service) PreviewInvoiceActivation(ctx context.Context, rc identity.RequestContext, in ActivationPreviewInput) (ActivationPreview, error) {
	if !in.Valid() || in.ExpectedHeadID == uuid.Nil {
		return ActivationPreview{}, ErrInvalid
	}
	r, err := s.activationRepository()
	if err != nil {
		return ActivationPreview{}, err
	}
	return r.PreviewInvoiceActivation(ctx, rc, in)
}

func (s *Service) ActivateInvoiceField(ctx context.Context, rc identity.RequestContext, in ActivateInvoiceFieldCommand) (CommandResult, error) {
	if !in.Valid() || in.ExpectedHeadID == uuid.Nil || !activationFingerprint.MatchString(in.ReviewFingerprint) || !validCommon(in.Key, in.ReasonCode) {
		return CommandResult{}, ErrInvalid
	}
	r, err := s.activationRepository()
	if err != nil {
		return CommandResult{}, err
	}
	return r.ActivateInvoiceField(ctx, rc, in)
}
