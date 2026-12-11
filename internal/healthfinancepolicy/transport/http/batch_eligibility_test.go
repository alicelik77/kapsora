package policyhttp

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
)

type batchHeadStub struct {
	*stubRepository
	publication uuid.UUID
}

func (s *batchHeadStub) GetBatchEligibilityHead(context.Context, identity.RequestContext) (application.BatchEligibilityHead, error) {
	return application.BatchEligibilityHead{PublicationID: s.publication, Active: false}, nil
}
func (s *batchHeadStub) ListBatchEligibilitySchedules(context.Context, identity.RequestContext, uuid.UUID, int) (application.Page[application.BatchEligibilityScheduleSummary], error) {
	return application.Page[application.BatchEligibilityScheduleSummary]{}, nil
}
func (s *batchHeadStub) ReadBatchEligibilitySchedule(context.Context, identity.RequestContext, uuid.UUID) (application.BatchEligibilitySchedule, error) {
	return application.BatchEligibilitySchedule{}, application.ErrNotFound
}
func (s *batchHeadStub) PreviewBatchEligibilitySchedule(context.Context, identity.RequestContext, uuid.UUID, uuid.UUID, string, string) (application.BatchEligibilityDecision, error) {
	return application.BatchEligibilityDecision{}, application.ErrNotFound
}
func (s *batchHeadStub) CreateBatchEligibilitySchedule(context.Context, identity.RequestContext, application.CreateBatchEligibilitySchedule) (application.BatchEligibilityAdminResult, error) {
	return application.BatchEligibilityAdminResult{}, nil
}
func (s *batchHeadStub) PublishBatchEligibilitySchedule(context.Context, identity.RequestContext, application.PublishBatchEligibilitySchedule) (application.BatchEligibilityAdminResult, error) {
	return application.BatchEligibilityAdminResult{}, nil
}
func (s *batchHeadStub) PreviewBatchEligibilityActivation(context.Context, identity.RequestContext, uuid.UUID) (application.BatchEligibilityActivationPreview, error) {
	return application.BatchEligibilityActivationPreview{}, nil
}
func (s *batchHeadStub) GetBatchEligibilityActivation(context.Context, identity.RequestContext) (*application.BatchEligibilityAdminResult, error) {
	return nil, nil
}
func (s *batchHeadStub) ActivateBatchEligibility(context.Context, identity.RequestContext, application.ActivateBatchEligibility) (application.BatchEligibilityAdminResult, error) {
	return application.BatchEligibilityAdminResult{}, nil
}

func TestBatchEligibilityHeadETag(t *testing.T) {
	s := &batchHeadStub{stubRepository: &stubRepository{}}
	router := chi.NewRouter()
	NewHandler(application.NewService(s)).Routes(router)
	for _, tc := range []struct {
		publication uuid.UUID
		etag        string
	}{{uuid.Nil, `"none"`}, {uuid.New(), ""}} {
		s.publication = tc.publication
		if tc.publication != uuid.Nil {
			tc.etag = `"` + tc.publication.String() + `"`
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, request("GET", "/batch-eligibility/head", "", identityapp.PermissionHealthFinancePolicyRead))
		if w.Code != 200 || w.Header().Get("ETag") != tc.etag {
			t.Fatalf("head ETag = %q status %d, want %q", w.Header().Get("ETag"), w.Code, tc.etag)
		}
	}
}
