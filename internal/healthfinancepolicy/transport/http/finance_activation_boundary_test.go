package policyhttp

import (
	"context"
	"encoding/json"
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

type financeBoundaryRepository struct {
	stubRepository
	commands []application.ActivateFinanceFieldCommand
}

func (*financeBoundaryRepository) ListFinanceActivations(context.Context, identity.RequestContext) ([]application.FinanceActivationRecord, error) {
	return []application.FinanceActivationRecord{}, nil
}

func (*financeBoundaryRepository) PreviewFinanceActivation(context.Context, identity.RequestContext, application.FinanceActivationPreviewInput) (application.FinanceActivationPreview, error) {
	return application.FinanceActivationPreview{}, nil
}

func (s *financeBoundaryRepository) ActivateFinanceField(_ context.Context, _ identity.RequestContext, command application.ActivateFinanceFieldCommand) (application.CommandResult, error) {
	s.commands = append(s.commands, command)
	return application.CommandResult{ActivationID: uuid.New(), HeadRevisionID: command.ExpectedHeadID}, nil
}

func TestFinanceActivationHTTPRejectsUnauthorizedAndMalformedTuples(t *testing.T) {
	s := &financeBoundaryRepository{}
	router := chi.NewRouter()
	NewHandler(application.NewService(s)).Routes(router)
	head := uuid.New().String()
	read, publish := identityapp.PermissionHealthFinancePolicyRead, identityapp.PermissionHealthFinancePolicyPublish
	for _, tc := range []struct {
		name, key, currency string
		permissions         []string
		stepUp              bool
		status              int
	}{
		{"missing read", "billing.batch_decision_threshold", "TRY", []string{publish}, true, 403},
		{"missing publisher", "billing.batch_decision_threshold", "TRY", []string{read}, true, 403},
		{"fresh authentication required", "billing.batch_decision_threshold", "TRY", []string{read, publish}, false, 403},
		{"missing money selector", "billing.batch_decision_threshold", "", []string{read, publish}, true, 422},
		{"malformed money selector", "billing.settlement_checker_threshold", "try", []string{read, publish}, true, 422},
		{"currency is forbidden for days", "billing.reimbursement_duplicate_window_days", "TRY", []string{read, publish}, true, 422},
		{"other activation family", "billing.invoice_requires_image", "", []string{read, publish}, true, 422},
		{"money tuple", "billing.batch_decision_threshold", "EUR", []string{read, publish}, true, 201},
		{"days tuple", "billing.reimbursement_duplicate_window_days", "", []string{read, publish}, true, 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"fieldKey": tc.key, "currencySelector": tc.currency, "expectedHeadRevisionId": head, "reviewFingerprint": strings.Repeat("a", 64), "reasonCode": "OPERATING_REQUIREMENT"})
			if err != nil {
				t.Fatal(err)
			}
			r := request(http.MethodPost, "/finance-activations", string(body), tc.permissions...)
			r.Header.Set("If-Match", `"`+head+`"`)
			permissions := make(map[string]struct{}, len(tc.permissions))
			for _, permission := range tc.permissions {
				permissions[permission] = struct{}{}
			}
			rc := identity.RequestContext{TenantID: uuid.New(), MembershipID: uuid.New(), Principal: identity.Principal{ActorID: uuid.New(), ActorType: identity.ActorHuman}, Permissions: permissions, StepUpValid: tc.stepUp}
			r = r.WithContext(identity.WithRequestContext(r.Context(), rc))
			before := len(s.commands)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d want=%d cache=%q body=%s", w.Code, tc.status, w.Header().Get("Cache-Control"), w.Body.String())
			}
			if tc.status != 201 && len(s.commands) != before {
				t.Fatal("denied request reached activation command")
			}
			if tc.status == 201 && (len(s.commands) != before+1 || s.commands[before].CurrencySelector != tc.currency || string(s.commands[before].FieldKey) != tc.key) {
				t.Fatal("admitted selector changed at the transport boundary")
			}
		})
	}
}
