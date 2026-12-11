package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/celikbros/kapsora/internal/platform/config"
)

// Construct the complete production route tree without a database or listener.
// Module-level handler tests cannot detect overlapping router mounts at startup.
func TestRouterStartupAndManagementRoutes(t *testing.T) {
	router := newRouter(routerDeps{
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		cfg: config.Config{Invitations: config.InvitationConfig{
			LinkBase: "http://127.0.0.1:5181",
		}},
	})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health/live", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("liveness status = %d, want 200", response.Code)
	}

	routes := make(map[string]bool)
	if err := chi.Walk(router.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes[method+" "+route] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{
		"GET /api/v1/admin/tenant-settings/accommodation",
		"PUT /api/v1/admin/tenant-settings/accommodation",
		"GET /api/v1/admin/users/",
		"GET /api/v1/admin/role-assignment-options",
		"GET /api/v1/admin/role-change-requests",
		"GET /api/v1/admin/invitations/",
		"GET /api/v1/admin/health-finance-policy/registry",
		"GET /api/v1/admin/health-finance-policy/head",
		"GET /api/v1/admin/health-finance-policy/schedules",
		"GET /api/v1/admin/health-finance-policy/schedules/{scheduleId}",
		"GET /api/v1/admin/health-finance-policy/schedules/{scheduleId}/preview",
		"POST /api/v1/admin/health-finance-policy/schedules",
		"POST /api/v1/admin/health-finance-policy/schedules/{scheduleId}/publish",
		"GET /api/v1/admin/health-finance-policy/contents",
		"GET /api/v1/admin/health-finance-policy/contents/{contentId}",
		"POST /api/v1/admin/health-finance-policy/contents",
		"GET /api/v1/admin/health-finance-policy/payers",
		"GET /api/v1/admin/health-finance-policy/batch-count-activation",
		"POST /api/v1/admin/health-finance-policy/batch-count-activation/preview",
		"POST /api/v1/admin/health-finance-policy/batch-count-activation",
		"GET /api/v1/admin/health-finance-policy/finance-activations",
		"POST /api/v1/admin/health-finance-policy/finance-activations/preview",
		"POST /api/v1/admin/health-finance-policy/finance-activations",
		"GET /api/v1/admin/health-finance-policy/batch-eligibility/head",
		"GET /api/v1/admin/health-finance-policy/batch-eligibility/schedules",
		"POST /api/v1/admin/health-finance-policy/batch-eligibility/schedules",
		"GET /api/v1/admin/health-finance-policy/batch-eligibility/schedules/{scheduleId}",
		"POST /api/v1/admin/health-finance-policy/batch-eligibility/schedules/{scheduleId}/publish",
		"POST /api/v1/admin/health-finance-policy/batch-eligibility/preview",
		"GET /api/v1/admin/health-finance-policy/batch-eligibility/activation",
		"POST /api/v1/admin/health-finance-policy/batch-eligibility/activation/preview",
		"POST /api/v1/admin/health-finance-policy/batch-eligibility/activation",
		"GET /api/v1/batches/{batchId}/invoice-candidates",
	} {
		if !routes[route] {
			t.Errorf("missing management route %s", route)
		}
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/admin/health-finance-policy/head"},
		{http.MethodPost, "/api/v1/admin/health-finance-policy/contents"},
		{http.MethodGet, "/api/v1/admin/health-finance-policy/batch-count-activation"},
		{http.MethodPost, "/api/v1/admin/health-finance-policy/batch-count-activation/preview"},
		{http.MethodPost, "/api/v1/admin/health-finance-policy/batch-count-activation"},
		{http.MethodGet, "/api/v1/admin/health-finance-policy/finance-activations"},
		{http.MethodPost, "/api/v1/admin/health-finance-policy/finance-activations/preview"},
		{http.MethodPost, "/api/v1/admin/health-finance-policy/finance-activations"},
		{http.MethodGet, "/api/v1/admin/health-finance-policy/batch-eligibility/head"},
		{http.MethodPost, "/api/v1/admin/health-finance-policy/batch-eligibility/activation"},
		{http.MethodGet, "/api/v1/batches/00000000-0000-0000-0000-000000000001/invoice-candidates"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
		if response.Code != http.StatusUnauthorized || response.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("unauthenticated %s %s: status=%d cache=%q", tc.method, tc.path, response.Code, response.Header().Get("Cache-Control"))
		}
	}
}
