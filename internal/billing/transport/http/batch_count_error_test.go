package billinghttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

func TestBatchCountConfigurationProblemIsStableAndSafe(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/batches/example/submit", nil)
	if !writeBatchError(w, r, policyapp.ErrBatchCountConfiguration) {
		t.Fatal("error not handled")
	}
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"BATCH_COUNT_POLICY_CONFIGURATION_INVALID"`) ||
		strings.Contains(w.Body.String(), "healthfinancepolicy:") {
		t.Fatalf("problem %d %s", w.Code, w.Body.String())
	}
}
