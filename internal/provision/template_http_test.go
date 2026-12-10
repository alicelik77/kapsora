package provision

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestTemplatePolicyDateOnlyJSONAndRequiredDischargeFlag(t *testing.T) {
	encoded, err := json.Marshal(TemplatePolicy{ID: uuid.New(), EffectiveFrom: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil || !strings.Contains(string(encoded), `"effectiveFrom":"2026-11-01"`) {
		t.Fatalf("date-only policy JSON: %s %v", encoded, err)
	}
	program := uuid.New()
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"effectiveFrom":"2026-11-01","sourceRef":"decision"}`, 422},
		{`{"effectiveFrom":"2026-11-01","requiresDischarge":false,"sourceRef":"decision"} {}`, 400},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/programs/"+program.String()+"/provision-templates", strings.NewReader(tc.body))
		route := chi.NewRouteContext()
		route.URLParams.Add("programId", program.String())
		req = req.WithContext(identity.WithRequestContext(context.WithValue(req.Context(), chi.RouteCtxKey, route), identity.RequestContext{
			Permissions: map[string]struct{}{"program.manage": {}},
		}))
		rec := httptest.NewRecorder()
		(Handler{}).createTemplate(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s: status %d want %d", tc.body, rec.Code, tc.status)
		}
	}
}
