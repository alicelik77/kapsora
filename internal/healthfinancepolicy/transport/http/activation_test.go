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
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
)

type activationStub struct {
	stubRepository
	listCalls, previewCalls, activateCalls int
	lastCommand                            application.ActivateInvoiceFieldCommand
}

func (s *activationStub) ListInvoiceActivations(context.Context, identity.RequestContext) ([]application.ActivationRecord, error) {
	s.listCalls++
	return []application.ActivationRecord{}, nil
}
func (s *activationStub) PreviewInvoiceActivation(_ context.Context, _ identity.RequestContext, in application.ActivationPreviewInput) (application.ActivationPreview, error) {
	s.previewCalls++
	return application.ActivationPreview{ActivationTuple: in.ActivationTuple, CheckedScheduleRevisionID: in.ExpectedHeadID, Ready: true, Blockers: []string{}, LegacyValue: "true", LegacySource: application.ActivationSource{Status: application.Absent}, CoverageDatePartitions: 1, CoveragePayerContexts: 1, ReviewFingerprint: strings.Repeat("a", 64)}, nil
}
func (s *activationStub) ActivateInvoiceField(_ context.Context, _ identity.RequestContext, in application.ActivateInvoiceFieldCommand) (application.CommandResult, error) {
	s.activateCalls++
	s.lastCommand = in
	return application.CommandResult{ActivationID: uuid.New(), HeadRevisionID: in.ExpectedHeadID}, nil
}

func TestInvoiceActivationHTTPAuthorityAndContract(t *testing.T) {
	s := &activationStub{}
	router := chi.NewRouter()
	NewHandler(application.NewService(s)).Routes(router)
	head := uuid.New().String()
	read := identityapp.PermissionHealthFinancePolicyRead
	publish := identityapp.PermissionHealthFinancePolicyPublish
	body := `{"fieldKey":"billing.invoice_requires_image","currencySelector":null,"checkingCurrency":"TRY","expectedHeadRevisionId":"` + head + `"}`
	w := httptest.NewRecorder()
	router.ServeHTTP(w, request(http.MethodGet, "/invoice-activations", ""))
	if w.Code != 403 || s.listCalls != 0 {
		t.Fatalf("read permission: %d calls %d", w.Code, s.listCalls)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, request(http.MethodGet, "/invoice-activations", "", read))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"supportedFields"`) || s.listCalls != 1 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, request(http.MethodPost, "/invoice-activations/preview", body, read))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"reviewFingerprint"`) || s.previewCalls != 1 {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}
	activateBody := `{"fieldKey":"billing.invoice_requires_image","currencySelector":null,"checkingCurrency":"TRY","expectedHeadRevisionId":"` + head + `","reviewFingerprint":"` + strings.Repeat("a", 64) + `","reasonCode":"OPERATING_REQUIREMENT"}`
	req := request(http.MethodPost, "/invoice-activations", activateBody, read, publish)
	req.Header.Set("If-Match", `"`+head+`"`)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 201 || s.activateCalls != 1 || s.lastCommand.FieldKey != domain.InvoiceRequiresImage || s.lastCommand.CurrencySelector != "" || s.lastCommand.CheckingCurrency != "TRY" {
		t.Fatalf("activate: %d %s %+v", w.Code, w.Body.String(), s.lastCommand)
	}
	for _, tc := range []struct {
		name        string
		permissions []string
		etag        string
		body        string
		want        int
	}{
		{"missing publish", []string{read}, `"` + head + `"`, activateBody, 403},
		{"missing read", []string{publish}, `"` + head + `"`, activateBody, 403},
		{"missing If-Match", []string{read, publish}, "", activateBody, 428},
		{"wrong If-Match", []string{read, publish}, `"` + uuid.New().String() + `"`, activateBody, 422},
		{"missing review", []string{read, publish}, `"` + head + `"`, body, 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request(http.MethodPost, "/invoice-activations", tc.body, tc.permissions...)
			if tc.etag != "" {
				req.Header.Set("If-Match", tc.etag)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("%d want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
	if s.activateCalls != 1 {
		t.Fatalf("denied calls reached service: %d", s.activateCalls)
	}
}
