package healthhttp_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/health/application"
	healthhttp "github.com/celikbros/kapsora/internal/health/transport/http"
	"github.com/celikbros/kapsora/internal/identity"
)

// The route must refuse a flat audit permission without tenant provenance
// before revealing whether query parameters are valid. A nil service also
// proves that the refusal never enters the application read.
func TestHealthAccessLogRefusesScopedAuditBeforeQueryParsing(t *testing.T) {
	denier := &denyRecorder{}
	handler := healthhttp.NewHandler(nil, denier, nil)
	rc := identity.RequestContext{
		TenantID:    uuid.New(),
		Permissions: map[string]struct{}{application.PermissionAuditRead: {}},
		PermissionScopes: map[string][]identity.Scope{
			application.PermissionAuditRead: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}}},
		},
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/health-access-log?personId=invalid&cursor=tampered", nil)
	r = r.WithContext(identity.WithRequestContext(r.Context(), rc))
	w := httptest.NewRecorder()

	handler.ListHealthAccessLog(w, r)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"PERMISSION_DENIED"`) {
		t.Fatalf("response = %d %s, want PERMISSION_DENIED before query parsing", w.Code, w.Body.String())
	}
	if len(denier.permissions) != 1 || denier.permissions[0] != application.PermissionAuditRead {
		t.Fatalf("denier permissions = %v, want one audit.read denial", denier.permissions)
	}
}
