package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

const BatchCountActivationValidatorVersion = "batch-count-parity-v1"

var (
	ErrBatchCountsAlreadyActive    = errors.New("healthfinancepolicy: batch counts already active")
	ErrBatchCountActivationBlocked = errors.New("healthfinancepolicy: batch count activation blocked")
	ErrBatchCountReviewStale       = errors.New("healthfinancepolicy: batch count review stale")
)

type BatchCountActivationPreviewInput struct{ ExpectedHeadID uuid.UUID }

type ActivateBatchCountsCommand struct {
	BatchCountActivationPreviewInput
	ReviewFingerprint string
	Key               string
	ReasonCode        string
}

type BatchCountActivationPreview struct {
	CheckedScheduleRevisionID  uuid.UUID
	Active                     bool
	Ready                      bool
	Blockers                   []string
	CountPredicateParityProven bool
	MinimumSource              ActivationSource
	MaximumSource              ActivationSource
	LegacyMinimum              *int
	LegacyMaximum              *int
	CoverageDatePartitions     int
	CoveragePayerContexts      int
	ValidatorVersion           string
	ReviewFingerprint          string
}

type BatchCountActivationRecord struct {
	ActivationID              uuid.UUID
	CheckedScheduleRevisionID uuid.UUID
	CreatedAt                 time.Time
}

type BatchCountActivationRepository interface {
	GetBatchCountActivation(context.Context, identity.RequestContext) (*BatchCountActivationRecord, error)
	PreviewBatchCountActivation(context.Context, identity.RequestContext, BatchCountActivationPreviewInput) (BatchCountActivationPreview, error)
	ActivateBatchCounts(context.Context, identity.RequestContext, ActivateBatchCountsCommand) (CommandResult, error)
}

func (s *Service) batchCountActivationRepository() (BatchCountActivationRepository, error) {
	r, ok := s.Repository.(BatchCountActivationRepository)
	if !ok {
		return nil, ErrInvalid
	}
	return r, nil
}

func (s *Service) GetBatchCountActivation(ctx context.Context, rc identity.RequestContext) (*BatchCountActivationRecord, error) {
	r, e := s.batchCountActivationRepository()
	if e != nil {
		return nil, e
	}
	return r.GetBatchCountActivation(ctx, rc)
}

func (s *Service) PreviewBatchCountActivation(ctx context.Context, rc identity.RequestContext, in BatchCountActivationPreviewInput) (BatchCountActivationPreview, error) {
	if in.ExpectedHeadID == uuid.Nil {
		return BatchCountActivationPreview{}, ErrInvalid
	}
	r, e := s.batchCountActivationRepository()
	if e != nil {
		return BatchCountActivationPreview{}, e
	}
	return r.PreviewBatchCountActivation(ctx, rc, in)
}

func (s *Service) ActivateBatchCounts(ctx context.Context, rc identity.RequestContext, in ActivateBatchCountsCommand) (CommandResult, error) {
	if in.ExpectedHeadID == uuid.Nil || !activationFingerprint.MatchString(in.ReviewFingerprint) || !validCommon(in.Key, in.ReasonCode) {
		return CommandResult{}, ErrInvalid
	}
	r, e := s.batchCountActivationRepository()
	if e != nil {
		return CommandResult{}, e
	}
	return r.ActivateBatchCounts(ctx, rc, in)
}
