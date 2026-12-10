package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

var (
	ErrBatchEligibilityAlreadyActive     = errors.New("healthfinancepolicy: batch eligibility already active")
	ErrBatchEligibilityActivationBlocked = errors.New("healthfinancepolicy: batch eligibility activation blocked")
	ErrBatchEligibilityReviewStale       = errors.New("healthfinancepolicy: batch eligibility review stale")
	ErrBatchEligibilityWriterUnsupported = errors.New("healthfinancepolicy: writer does not acknowledge current batch eligibility schema")
)

type BatchEligibilitySchedule struct {
	ID                uuid.UUID              `json:"id"`
	SchemaVersion     int                    `json:"schemaVersion"`
	BasePublicationID uuid.UUID              `json:"basePublicationId"`
	AuthorID          uuid.UUID              `json:"authorId"`
	ReasonCode        string                 `json:"reasonCode"`
	CreatedAt         time.Time              `json:"createdAt"`
	Published         bool                   `json:"published"`
	Rules             []BatchEligibilityRule `json:"rules"`
	SourceEvidence    []SourceEvidence       `json:"sourceEvidence"`
	SourceCoverage    string                 `json:"sourceCoverage"`
}

type BatchEligibilityScheduleSummary struct {
	ID                uuid.UUID `json:"id"`
	SchemaVersion     int       `json:"schemaVersion"`
	BasePublicationID uuid.UUID `json:"basePublicationId"`
	AuthorID          uuid.UUID `json:"authorId"`
	RuleCount         int       `json:"ruleCount"`
	CreatedAt         time.Time `json:"createdAt"`
	Published         bool      `json:"published"`
}

type BatchEligibilityHead struct {
	PublicationID, ScheduleID uuid.UUID
	Active                    bool
}
type CreateBatchEligibilitySchedule struct {
	ExpectedHeadID                                  uuid.UUID
	ReasonCode, Key                                 string
	Rules                                           []BatchEligibilityRule
	SourceEvidence                                  []SourceEvidence `json:"SourceEvidence,omitempty"`
	SupportedSourceEvidenceVersion                  *int             `json:"SupportedSourceEvidenceVersion,omitempty"`
	SupportedSchemaVersion                          *int
	SupportedMonthlyCountExceptionDefinitionVersion *string
}
type PublishBatchEligibilitySchedule struct {
	ScheduleID, ExpectedHeadID                      uuid.UUID
	ReasonCode, Key                                 string
	SupportedSourceEvidenceVersion                  *int `json:"SupportedSourceEvidenceVersion,omitempty"`
	SupportedSchemaVersion                          *int
	SupportedMonthlyCountExceptionDefinitionVersion *string
}

func ValidBatchEligibilityWriterCapability(schema *int, definition *string) bool {
	if schema == nil {
		return definition == nil
	}
	if *schema == 1 {
		return definition == nil
	}
	return *schema == 2 && definition != nil && *definition == MonthlyCountDefinitionVersion
}

func SupportsMonthlyBatchEligibility(schema *int, definition *string) bool {
	return schema != nil && *schema == 2 && definition != nil && *definition == MonthlyCountDefinitionVersion
}

type BatchEligibilityActivationPreview struct {
	Ready, Active                       bool
	Blockers                            []string
	CheckedPublicationID                uuid.UUID
	ReviewFingerprint, ValidatorVersion string
	RuleCount, GroupingEnabledCount     int
}
type ActivateBatchEligibility struct {
	ExpectedPublicationID                                   uuid.UUID
	ReviewFingerprint, AcknowledgementCode, ReasonCode, Key string
}
type BatchEligibilityAdminResult struct {
	ScheduleID, PublicationID, ActivationID uuid.UUID
	Replayed                                bool
}

type BatchEligibilityAdministration interface {
	GetBatchEligibilityHead(context.Context, identity.RequestContext) (BatchEligibilityHead, error)
	ListBatchEligibilitySchedules(context.Context, identity.RequestContext, uuid.UUID, int) (Page[BatchEligibilityScheduleSummary], error)
	ReadBatchEligibilitySchedule(context.Context, identity.RequestContext, uuid.UUID) (BatchEligibilitySchedule, error)
	PreviewBatchEligibilitySchedule(context.Context, identity.RequestContext, uuid.UUID, uuid.UUID, string, string) (BatchEligibilityDecision, error)
	CreateBatchEligibilitySchedule(context.Context, identity.RequestContext, CreateBatchEligibilitySchedule) (BatchEligibilityAdminResult, error)
	PublishBatchEligibilitySchedule(context.Context, identity.RequestContext, PublishBatchEligibilitySchedule) (BatchEligibilityAdminResult, error)
	PreviewBatchEligibilityActivation(context.Context, identity.RequestContext, uuid.UUID) (BatchEligibilityActivationPreview, error)
	GetBatchEligibilityActivation(context.Context, identity.RequestContext) (*BatchEligibilityAdminResult, error)
	ActivateBatchEligibility(context.Context, identity.RequestContext, ActivateBatchEligibility) (BatchEligibilityAdminResult, error)
}

func (s *Service) batchEligibilityAdministration() (BatchEligibilityAdministration, error) {
	if s == nil || s.Repository == nil {
		return nil, ErrInvalid
	}
	v, ok := s.Repository.(BatchEligibilityAdministration)
	if !ok {
		return nil, ErrInvalid
	}
	return v, nil
}
func (s *Service) GetBatchEligibilityHead(ctx context.Context, rc identity.RequestContext) (BatchEligibilityHead, error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return BatchEligibilityHead{}, e
	}
	return r.GetBatchEligibilityHead(ctx, rc)
}
func (s *Service) ListBatchEligibilitySchedules(ctx context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (Page[BatchEligibilityScheduleSummary], error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return Page[BatchEligibilityScheduleSummary]{}, e
	}
	if limit < 1 || limit > 100 {
		return Page[BatchEligibilityScheduleSummary]{}, ErrInvalid
	}
	return r.ListBatchEligibilitySchedules(ctx, rc, before, limit)
}
func (s *Service) ReadBatchEligibilitySchedule(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (BatchEligibilitySchedule, error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return BatchEligibilitySchedule{}, e
	}
	if id == uuid.Nil {
		return BatchEligibilitySchedule{}, ErrInvalid
	}
	return r.ReadBatchEligibilitySchedule(ctx, rc, id)
}
func (s *Service) PreviewBatchEligibilitySchedule(ctx context.Context, rc identity.RequestContext, id, payer uuid.UUID, day, domain string) (BatchEligibilityDecision, error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return BatchEligibilityDecision{}, e
	}
	if id == uuid.Nil || !BatchCivilDate(day) || !ValidBatchEligibilityDomain(domain) {
		return BatchEligibilityDecision{}, ErrInvalid
	}
	return r.PreviewBatchEligibilitySchedule(ctx, rc, id, payer, day, domain)
}
func (s *Service) CreateBatchEligibilitySchedule(ctx context.Context, rc identity.RequestContext, in CreateBatchEligibilitySchedule) (BatchEligibilityAdminResult, error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return BatchEligibilityAdminResult{}, e
	}
	if !validBatchEligibilityCommand(in.Key, in.ReasonCode) || ValidateBatchEligibilityRules(in.Rules) != nil || !ValidBatchEligibilityWriterCapability(in.SupportedSchemaVersion, in.SupportedMonthlyCountExceptionDefinitionVersion) || !ValidSourceEvidenceVersion(in.SupportedSourceEvidenceVersion) || len(in.SourceEvidence) > 0 && !SourceEvidenceAcknowledged(in.SupportedSourceEvidenceVersion) {
		return BatchEligibilityAdminResult{}, ErrInvalid
	}
	ruleIDs := make(map[uuid.UUID]struct{}, len(in.Rules))
	for _, rule := range in.Rules {
		if rule.RuleID != uuid.Nil {
			if _, exists := ruleIDs[rule.RuleID]; exists {
				return BatchEligibilityAdminResult{}, ErrInvalid
			}
			ruleIDs[rule.RuleID] = struct{}{}
		}
	}
	if _, err := CanonicalSourceEvidence(in.SourceEvidence, ruleIDs); err != nil {
		return BatchEligibilityAdminResult{}, ErrInvalid
	}
	return r.CreateBatchEligibilitySchedule(ctx, rc, in)
}
func (s *Service) PublishBatchEligibilitySchedule(ctx context.Context, rc identity.RequestContext, in PublishBatchEligibilitySchedule) (BatchEligibilityAdminResult, error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return BatchEligibilityAdminResult{}, e
	}
	if in.ScheduleID == uuid.Nil || !validBatchEligibilityCommand(in.Key, in.ReasonCode) || !ValidBatchEligibilityWriterCapability(in.SupportedSchemaVersion, in.SupportedMonthlyCountExceptionDefinitionVersion) || !ValidSourceEvidenceVersion(in.SupportedSourceEvidenceVersion) {
		return BatchEligibilityAdminResult{}, ErrInvalid
	}
	return r.PublishBatchEligibilitySchedule(ctx, rc, in)
}
func (s *Service) PreviewBatchEligibilityActivation(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (BatchEligibilityActivationPreview, error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return BatchEligibilityActivationPreview{}, e
	}
	if id == uuid.Nil {
		return BatchEligibilityActivationPreview{}, ErrInvalid
	}
	return r.PreviewBatchEligibilityActivation(ctx, rc, id)
}
func (s *Service) GetBatchEligibilityActivation(ctx context.Context, rc identity.RequestContext) (*BatchEligibilityAdminResult, error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return nil, e
	}
	return r.GetBatchEligibilityActivation(ctx, rc)
}
func (s *Service) ActivateBatchEligibility(ctx context.Context, rc identity.RequestContext, in ActivateBatchEligibility) (BatchEligibilityAdminResult, error) {
	r, e := s.batchEligibilityAdministration()
	if e != nil {
		return BatchEligibilityAdminResult{}, e
	}
	if in.ExpectedPublicationID == uuid.Nil || in.AcknowledgementCode != BatchEligibilityAcknowledgement || !activationFingerprint.MatchString(in.ReviewFingerprint) || !validBatchEligibilityCommand(in.Key, in.ReasonCode) {
		return BatchEligibilityAdminResult{}, ErrInvalid
	}
	return r.ActivateBatchEligibility(ctx, rc, in)
}

func validBatchEligibilityCommand(key, reason string) bool {
	return validCommon(key, reason)
}
