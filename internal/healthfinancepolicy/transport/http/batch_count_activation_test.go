package policyhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
)

type batchCountActivationStub struct {
	stubRepository
	get, preview, activate int
	command                application.ActivateBatchCountsCommand
}

func (s *batchCountActivationStub) GetBatchCountActivation(context.Context, identity.RequestContext) (*application.BatchCountActivationRecord, error) {
	s.get++
	return nil, nil
}
func (s *batchCountActivationStub) PreviewBatchCountActivation(_ context.Context, _ identity.RequestContext, in application.BatchCountActivationPreviewInput) (application.BatchCountActivationPreview, error) {
	s.preview++
	return application.BatchCountActivationPreview{CheckedScheduleRevisionID: in.ExpectedHeadID, Ready: true, Blockers: []string{}, CountPredicateParityProven: true, ValidatorVersion: application.BatchCountActivationValidatorVersion, ReviewFingerprint: strings.Repeat("a", 64)}, nil
}
func (s *batchCountActivationStub) ActivateBatchCounts(_ context.Context, _ identity.RequestContext, in application.ActivateBatchCountsCommand) (application.CommandResult, error) {
	s.activate++
	s.command = in
	return application.CommandResult{ActivationID: uuid.New(), HeadRevisionID: in.ExpectedHeadID}, nil
}

func TestBatchCountActivationHTTPAuthorityAndCommandShape(t *testing.T) {
	s := &batchCountActivationStub{}
	router := chi.NewRouter()
	NewHandler(application.NewService(s)).Routes(router)
	head := uuid.New().String()
	read := identityapp.PermissionHealthFinancePolicyRead
	publish := identityapp.PermissionHealthFinancePolicyPublish
	base := `{"expectedHeadRevisionId":"` + head + `","reviewFingerprint":"` + strings.Repeat("a", 64) + `","reasonCode":"OPERATING_REQUIREMENT"}`
	w := httptest.NewRecorder()
	router.ServeHTTP(w, request(http.MethodGet, "/batch-count-activation", "", read))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"active":false`) {
		t.Fatalf("inactive %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, request(http.MethodPost, "/batch-count-activation/preview", `{"expectedHeadRevisionId":"`+head+`"}`, read))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"countPredicateParityProven":true`) {
		t.Fatalf("preview %d %s", w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		name, body  string
		permissions []string
		etag        string
		want        int
	}{
		{"missing read", base, []string{publish}, `"` + head + `"`, 403},
		{"missing publish", base, []string{read}, `"` + head + `"`, 403},
		{"missing fingerprint", strings.Replace(base, `"reviewFingerprint":"`+strings.Repeat("a", 64)+`",`, "", 1), []string{read, publish}, `"` + head + `"`, 422},
		{"missing match", base, []string{read, publish}, "", 428},
		{"valid", base, []string{read, publish}, `"` + head + `"`, 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request(http.MethodPost, "/batch-count-activation", tc.body, tc.permissions...)
			if tc.etag != "" {
				req.Header.Set("If-Match", tc.etag)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
	if s.activate != 1 || s.command.ExpectedHeadID.String() != head {
		t.Fatalf("unexpected command %d %+v", s.activate, s.command)
	}
}
