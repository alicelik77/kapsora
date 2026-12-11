package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/celikbros/kapsora/internal/platform/config"
)

func TestDemoStatusHandler(t *testing.T) {
	for _, tc := range []struct {
		cfg  config.DemoConfig
		body string
	}{
		{config.DemoConfig{}, `{"enabled":false,"loginMode":"password"}`},
		{config.DemoConfig{Enabled: true, LoginMode: "password"}, `{"enabled":true,"loginMode":"password"}`},
		{config.DemoConfig{Enabled: true, LoginMode: "direct"}, `{"enabled":true,"loginMode":"direct"}`},
	} {
		w := httptest.NewRecorder()
		demoStatusHandler(tc.cfg)(w, httptest.NewRequest(http.MethodGet, "/api/v1/demo", nil))
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != tc.body || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d body %q headers %v", w.Code, w.Body.String(), w.Header())
		}
	}
}
