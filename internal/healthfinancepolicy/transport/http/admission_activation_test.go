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

type admissionActivationStub struct {
	stubRepository
	get, preview, activate int
	command                application.ActivateAdmissionCommand
}

func (s *admissionActivationStub) GetAdmissionActivation(context.Context, identity.RequestContext) (*application.AdmissionActivationRecord, error) {
	s.get++
	return nil, nil
}
func (s *admissionActivationStub) PreviewAdmissionActivation(_ context.Context, _ identity.RequestContext, in application.AdmissionActivationPreviewInput) (application.AdmissionActivationPreview, error) {
	s.preview++
	return application.AdmissionActivationPreview{CheckedScheduleRevisionID: in.ExpectedHeadID, Ready: true, Blockers: []string{}, LegacyDateBasis: application.AdmissionLegacyDateBasis, DateBasis: application.AdmissionDateBasis, TenantZone: "UTC", NumericParityProven: true, ReviewFingerprint: strings.Repeat("a", 64)}, nil
}
func (s *admissionActivationStub) ActivateAdmission(_ context.Context, _ identity.RequestContext, in application.ActivateAdmissionCommand) (application.CommandResult, error) {
	s.activate++
	s.command = in
	return application.CommandResult{ActivationID: uuid.New(), HeadRevisionID: in.ExpectedHeadID}, nil
}

func TestAdmissionActivationHTTPAcknowledgementAndAuthority(t *testing.T) {
	s := &admissionActivationStub{}
	router := chi.NewRouter()
	NewHandler(application.NewService(s)).Routes(router)
	head := uuid.New().String()
	read := identityapp.PermissionHealthFinancePolicyRead
	publish := identityapp.PermissionHealthFinancePolicyPublish
	previewBody := `{"expectedHeadRevisionId":"` + head + `"}`
	w := httptest.NewRecorder()
	router.ServeHTTP(w, request(http.MethodGet, "/admission-activation", "", read))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"active":false`) {
		t.Fatalf("inactive %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, request(http.MethodPost, "/admission-activation/preview", previewBody, read))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"outcomeParityProven":false`) {
		t.Fatalf("preview %d %s", w.Code, w.Body.String())
	}
	base := `{"expectedHeadRevisionId":"` + head + `","reviewFingerprint":"` + strings.Repeat("a", 64) + `","tenantZone":"UTC","dateBasis":"tenant_calendar_day","dateTransitionAck":"utc_to_tenant_calendar_day_v1","reasonCode":"OPERATING_REQUIREMENT"}`
	for _, tc := range []struct {
		name, body  string
		permissions []string
		etag        string
		want        int
	}{
		{"missing read", base, []string{publish}, `"` + head + `"`, 403},
		{"missing publish", base, []string{read}, `"` + head + `"`, 403},
		{"missing ack", strings.Replace(base, `"dateTransitionAck":"utc_to_tenant_calendar_day_v1",`, "", 1), []string{read, publish}, `"` + head + `"`, 422},
		{"wrong ack", strings.Replace(base, "utc_to_tenant_calendar_day_v1", "unknown", 1), []string{read, publish}, `"` + head + `"`, 422},
		{"wrong zone", strings.Replace(base, `"tenantZone":"UTC"`, `"tenantZone":""`, 1), []string{read, publish}, `"` + head + `"`, 422},
		{"missing match", base, []string{read, publish}, "", 428},
		{"valid", base, []string{read, publish}, `"` + head + `"`, 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request(http.MethodPost, "/admission-activation", tc.body, tc.permissions...)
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
	if s.activate != 1 || s.command.DateTransitionAck != application.AdmissionDateTransitionAck {
		t.Fatalf("unexpected activate %d %+v", s.activate, s.command)
	}
}
