package application

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

type ContentView struct {
	Record         domain.Record
	AuthorID       uuid.UUID
	SourceEvidence []SourceEvidence
	SourceCoverage string
}

type ScheduleSummary struct {
	ID, ExpectedHeadID, AuthorID uuid.UUID
	Published                    bool
	EntryCount                   int
	CreatedAt                    time.Time
}

type PayerOption struct {
	ID          uuid.UUID
	DisplayName string
}

type Page[T any] struct {
	Items      []T
	NextCursor uuid.UUID
}

type AdministrationRepository interface {
	ReadContent(context.Context, identity.RequestContext, uuid.UUID) (ContentView, error)
	ListContents(context.Context, identity.RequestContext, uuid.UUID, int) (Page[ContentView], error)
	ListSchedules(context.Context, identity.RequestContext, uuid.UUID, int) (Page[ScheduleSummary], error)
	ListPayers(context.Context, identity.RequestContext, uuid.UUID, int) (Page[PayerOption], error)
	PreviewSchedule(context.Context, identity.RequestContext, uuid.UUID, domain.Context) ([]domain.Decision, error)
}

func (s *Service) PreviewSchedule(ctx context.Context, rc identity.RequestContext, id uuid.UUID, c domain.Context) ([]domain.Decision, error) {
	r, err := s.administration()
	if err != nil || id == uuid.Nil || c.TenantID != rc.TenantID || !validDate(c.BusinessDate) {
		return nil, ErrInvalid
	}
	return r.PreviewSchedule(ctx, rc, id, c)
}

func (s *Service) administration() (AdministrationRepository, error) {
	if s == nil || s.Repository == nil {
		return nil, ErrInvalid
	}
	r, ok := s.Repository.(AdministrationRepository)
	if !ok {
		return nil, ErrInvalid
	}
	return r, nil
}

func (s *Service) ReadContent(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (ContentView, error) {
	r, err := s.administration()
	if err != nil || id == uuid.Nil {
		return ContentView{}, ErrInvalid
	}
	return r.ReadContent(ctx, rc, id)
}

func (s *Service) ListContents(ctx context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (Page[ContentView], error) {
	r, err := s.administration()
	if err != nil || limit < 1 || limit > 100 {
		return Page[ContentView]{}, ErrInvalid
	}
	return r.ListContents(ctx, rc, before, limit)
}

func (s *Service) ListSchedules(ctx context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (Page[ScheduleSummary], error) {
	r, err := s.administration()
	if err != nil || limit < 1 || limit > 100 {
		return Page[ScheduleSummary]{}, ErrInvalid
	}
	return r.ListSchedules(ctx, rc, before, limit)
}

func (s *Service) ListPayers(ctx context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (Page[PayerOption], error) {
	r, err := s.administration()
	if err != nil || limit < 1 || limit > 100 {
		return Page[PayerOption]{}, ErrInvalid
	}
	return r.ListPayers(ctx, rc, before, limit)
}
