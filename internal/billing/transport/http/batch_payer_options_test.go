package billinghttp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

type payerOptionsDenier struct{}

func (payerOptionsDenier) Deny(w http.ResponseWriter, _ *http.Request, _ error, permission string) {
	if permission != application.PermissionBatchCreate {
		panic("payer options checked the wrong permission")
	}
	w.WriteHeader(http.StatusForbidden)
}

func TestBatchPayerOptionsRequiresBatchCreate(t *testing.T) {
	h := NewHandler(nil, payerOptionsDenier{}, nil)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/batches/payer-options?providerOrganizationId="+uuid.NewString(), nil)
	request = request.WithContext(identity.WithRequestContext(request.Context(), identity.RequestContext{
		TenantID: uuid.New(), Permissions: map[string]struct{}{application.PermissionRead: {}},
	}))
	w := httptest.NewRecorder()
	h.ListBatchPayerOptions(w, request)
	if w.Code != http.StatusForbidden {
		t.Fatalf("invoice.read-only caller status = %d, want 403", w.Code)
	}
}
