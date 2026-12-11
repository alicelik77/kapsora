package billinghttp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

type graphDenyRecorder struct{ permission string }

func (d *graphDenyRecorder) Deny(w http.ResponseWriter, _ *http.Request, _ error, permission string) {
	d.permission = permission
	w.WriteHeader(http.StatusForbidden)
}

func TestGraphWaitRevocationUsesPermissionDenial(t *testing.T) {
	for _, tc := range []struct{ path, permission string }{
		{"/api/v1/invoices", application.PermissionManage},
		{"/api/v1/reimbursements", application.PermissionServiceRequestCreate},
	} {
		d := &graphDenyRecorder{}
		w := httptest.NewRecorder()
		(&Handler{deny: d}).writeError(w, httptest.NewRequest(http.MethodPost, tc.path, nil),
			identity.ErrPermissionDenied)
		if w.Code != http.StatusForbidden || d.permission != tc.permission {
			t.Fatalf("%s denial = %d/%s, want 403/%s", tc.path, w.Code, d.permission, tc.permission)
		}
	}
}
