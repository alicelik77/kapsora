package billinghttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

func TestFinanceConfigurationErrorIsSafeConflict(t *testing.T) {
	w := httptest.NewRecorder()
	(&Handler{}).writeError(w, httptest.NewRequest(http.MethodPost, "/batches/id/submit", nil), policyapp.ErrFinanceConfiguration)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "FINANCE_POLICY_CONFIGURATION_INVALID") || strings.Contains(w.Body.String(), "activation_id") {
		t.Fatalf("finance configuration response %d %s", w.Code, w.Body.String())
	}
}
