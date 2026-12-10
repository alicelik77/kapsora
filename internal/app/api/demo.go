package api

import (
	"encoding/json"
	"net/http"

	"github.com/celikbros/kapsora/internal/platform/config"
)

func demoStatusHandler(cfg config.DemoConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		mode := "password"
		if cfg.Enabled && cfg.LoginMode == "direct" {
			mode = "direct"
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			Enabled   bool   `json:"enabled"`
			LoginMode string `json:"loginMode"`
		}{cfg.Enabled, mode})
	}
}
