package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

// TestComposedBrowserFixture is an opt-in disposable, loopback-only browser fixture.
// The manifest contains only synthetic local credentials and is removed on shutdown.
func TestComposedBrowserFixture(t *testing.T) {
	if os.Getenv("KAPSORA_COMPOSED_BROWSER_FIXTURE") != "1" {
		t.Skip("explicit local browser fixture opt-in required")
	}
	if os.Getenv(dbtest.AdminURLEnv) != "postgres://postgres@127.0.0.1:56432/postgres?sslmode=disable" {
		t.Fatal("isolated loopback test cluster required")
	}
	h := dbtest.New(t)
	// dbtest migrates as its owner role and hands the runtime a least-privileged
	// application role. The panel startup must read the already current version.
	h.AdminExec(`GRANT SELECT ON public.schema_migrations TO kapsora_app`)
	t.Setenv("KAPSORA_FIELD_ENCRYPTION_ENABLED", "false")
	t.Setenv("KAPSORA_LOCAL_MASTER_KEY", "")
	const password = "PanelDemoInitialPassword2026!"
	cfg := config.Config{
		Environment: config.EnvProduction, DatabaseURL: h.AppURL, DBMaxConns: 4,
		Session: config.SessionConfig{CookieSecure: false, SigningKey: bytes.Repeat([]byte{0x4e}, 32),
			IdleTimeout: 30 * time.Minute, AbsoluteLifetime: 8 * time.Hour, StepUpWindow: 10 * time.Minute},
		Demo:        config.DemoConfig{Enabled: true, LoginMode: "password", InitialPassword: password},
		Invitations: config.InvitationConfig{LinkBase: "http://127.0.0.1:58781"},
		Documents: config.DocumentConfig{Backend: "local", Home: t.TempDir(),
			MaxUploadBytes: 50 << 20, StorageBudgetBytes: 1 << 30, ScannerMaxStreamBytes: 25 << 20,
			QuarantineBucket: "quarantine", SecureBucket: "secure", UploadURLTTL: 15 * time.Minute,
			DownloadURLTTL: 5 * time.Minute, EncryptionKeyRef: "objectstore:test"},
	}
	probe, err := net.Listen("tcp", "127.0.0.1:58781")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	_ = probe.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, addr, slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("server stopped: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Error("server shutdown timed out")
		}
	}()

	directory := filepath.Join("..", "..", "..", "tmp", "composed-browser-fixture")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(directory, "runtime.secret.json")
	data, err := json.Marshal(map[string]string{"origin": baseForFixture(addr), "adminURL": h.AdminURL, "appURL": h.AppURL, "password": password, "home": cfg.Documents.Home})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, data, 0600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(manifest) }()
	t.Log("isolated browser fixture ready on 127.0.0.1:58781; manifest in tmp/composed-browser-fixture")
	timer := time.NewTimer(50 * time.Minute)
	defer timer.Stop()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-timer.C:
			t.Fatal("browser fixture timed out")
		case err := <-done:
			done <- err
			t.Fatalf("fixture stopped: %v", err)
		case <-ticker.C:
			if _, err := os.Stat(filepath.Join(directory, "stop")); err == nil {
				return
			}
		}
	}
}
func baseForFixture(addr string) string { return "http://" + addr }
