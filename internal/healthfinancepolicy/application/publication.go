package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

var (
	ErrInvalid          = errors.New("healthfinancepolicy: invalid command")
	ErrNotFound         = errors.New("healthfinancepolicy: not found")
	ErrStale            = errors.New("healthfinancepolicy: stale head")
	ErrKeyReused        = errors.New("healthfinancepolicy: command key reused")
	ErrMakerCheckerSame = errors.New("healthfinancepolicy: maker and checker must differ")
)

type ContentInput struct {
	Key             domain.Key
	Scope           domain.Scope
	PayerID         uuid.UUID
	Currency, Value string
	SourceEvidence  []SourceEvidence `json:"SourceEvidence,omitempty"`
}
type IntervalInput struct {
	ContentVersionID uuid.UUID
	From, To         string
}
type CreateContentCommand struct {
	Content                          ContentInput
	Key, ReasonCode                  string
	SupportedSourceEvidenceVersion   *int `json:"SupportedSourceEvidenceVersion,omitempty"`
	SupportedAdmissionContextVersion *int `json:"SupportedAdmissionContextVersion,omitempty"`
}
type SubmitScheduleCommand struct {
	ExpectedHeadID                   uuid.UUID
	Entries                          []IntervalInput
	Key, ReasonCode                  string
	SupportedAdmissionContextVersion *int `json:"SupportedAdmissionContextVersion,omitempty"`
}
type PublishScheduleCommand struct {
	ScheduleID, ExpectedHeadID       uuid.UUID
	Key, ReasonCode                  string
	SupportedSourceEvidenceVersion   *int `json:"SupportedSourceEvidenceVersion,omitempty"`
	SupportedAdmissionContextVersion *int `json:"SupportedAdmissionContextVersion,omitempty"`
}
type CommandResult struct {
	ContentVersionID, ScheduleRevisionID, HeadRevisionID, ActivationID uuid.UUID
	Replayed                                                           bool
}
type ScheduleView struct {
	Schedule                       domain.Schedule
	ExpectedHeadID, HeadRevisionID uuid.UUID
	AuthorID                       uuid.UUID
	Published                      bool
	ContentAuthors                 []uuid.UUID
	ContentEvidence                [][]SourceEvidence
}

type Repository interface {
	CreateContent(context.Context, identity.RequestContext, CreateContentCommand) (CommandResult, error)
	SubmitSchedule(context.Context, identity.RequestContext, SubmitScheduleCommand) (CommandResult, error)
	PublishSchedule(context.Context, identity.RequestContext, PublishScheduleCommand) (CommandResult, error)
	ReadHead(context.Context, identity.RequestContext) (ScheduleView, error)
	ReadSchedule(context.Context, identity.RequestContext, uuid.UUID) (ScheduleView, error)
}

type Service struct{ Repository Repository }

func NewService(r Repository) *Service { return &Service{Repository: r} }

func validCommon(key, reason string) bool {
	return len(key) >= 16 && len(key) <= 128 && strings.TrimSpace(key) == key &&
		(reason == "OPERATING_REQUIREMENT" || reason == "CORRECT_CONFIGURATION")
}

func ValidAdmissionContextVersion(v *int) bool { return v == nil || *v == 1 }
func AdmissionContextAcknowledged(v *int) bool { return v != nil && *v == 1 }
func IsPayerAdmissionRecord(r domain.Record) bool {
	return r.Scope == domain.Payer && (r.Key == domain.BackdateDays || r.Key == domain.FutureDays)
}
func IsPayerAdmissionContent(c ContentInput) bool {
	return c.Scope == domain.Payer && (c.Key == domain.BackdateDays || c.Key == domain.FutureDays)
}

func ValidateContent(in ContentInput) (domain.Value, error) {
	if _, err := CanonicalSourceEvidence(in.SourceEvidence, nil); err != nil {
		return domain.Value{}, ErrInvalid
	}
	f, ok := domain.Lookup(in.Key)
	if !ok {
		return domain.Value{}, ErrInvalid
	}
	admitted := false
	for _, s := range f.Scopes {
		if s == in.Scope {
			admitted = true
		}
	}
	if !admitted || (in.Scope == domain.Tenant && in.PayerID != uuid.Nil) || (in.Scope == domain.Payer && in.PayerID == uuid.Nil) {
		return domain.Value{}, ErrInvalid
	}
	v, err := domain.ParseValue(f, in.Value, in.Currency)
	if err != nil {
		return domain.Value{}, ErrInvalid
	}
	if f.Kind != domain.Money && in.Currency != "" {
		return domain.Value{}, ErrInvalid
	}
	return v, nil
}
func validDate(raw string) bool {
	if len(raw) != 10 {
		return false
	}
	d, e := time.Parse("2006-01-02", raw)
	return e == nil && d.Year() >= 1 && d.Format("2006-01-02") == raw
}

func (s *Service) CreateContent(ctx context.Context, rc identity.RequestContext, c CreateContentCommand) (CommandResult, error) {
	if s == nil || s.Repository == nil || !validCommon(c.Key, c.ReasonCode) || !ValidSourceEvidenceVersion(c.SupportedSourceEvidenceVersion) || !ValidAdmissionContextVersion(c.SupportedAdmissionContextVersion) || IsPayerAdmissionContent(c.Content) && !AdmissionContextAcknowledged(c.SupportedAdmissionContextVersion) || len(c.Content.SourceEvidence) > 0 && !SourceEvidenceAcknowledged(c.SupportedSourceEvidenceVersion) {
		return CommandResult{}, ErrInvalid
	}
	if _, err := ValidateContent(c.Content); err != nil {
		return CommandResult{}, err
	}
	return s.Repository.CreateContent(ctx, rc, c)
}
func (s *Service) SubmitSchedule(ctx context.Context, rc identity.RequestContext, c SubmitScheduleCommand) (CommandResult, error) {
	if s == nil || s.Repository == nil || !validCommon(c.Key, c.ReasonCode) || !ValidAdmissionContextVersion(c.SupportedAdmissionContextVersion) || len(c.Entries) > 1000 {
		return CommandResult{}, ErrInvalid
	}
	for _, e := range c.Entries {
		if e.ContentVersionID == uuid.Nil || !validDate(e.From) || (e.To != "" && (!validDate(e.To) || e.To <= e.From)) {
			return CommandResult{}, ErrInvalid
		}
	}
	return s.Repository.SubmitSchedule(ctx, rc, c)
}
func (s *Service) PublishSchedule(ctx context.Context, rc identity.RequestContext, c PublishScheduleCommand) (CommandResult, error) {
	if s == nil || s.Repository == nil || !validCommon(c.Key, c.ReasonCode) || c.ScheduleID == uuid.Nil || !ValidSourceEvidenceVersion(c.SupportedSourceEvidenceVersion) || !ValidAdmissionContextVersion(c.SupportedAdmissionContextVersion) {
		return CommandResult{}, ErrInvalid
	}
	return s.Repository.PublishSchedule(ctx, rc, c)
}
func (s *Service) ReadHead(ctx context.Context, rc identity.RequestContext) (ScheduleView, error) {
	if s == nil || s.Repository == nil {
		return ScheduleView{}, ErrInvalid
	}
	return s.Repository.ReadHead(ctx, rc)
}
func (s *Service) ReadSchedule(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (ScheduleView, error) {
	if s == nil || s.Repository == nil || id == uuid.Nil {
		return ScheduleView{}, ErrInvalid
	}
	return s.Repository.ReadSchedule(ctx, rc, id)
}
