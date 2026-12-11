package server

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/celikbros/kapsora/internal/platform/config"
)

func TestHealthAvailableBeforeInitialization(t *testing.T) {
	s := &state{admission: newAdmissionGate(1, 1, time.Second)}
	for _, tc := range []struct {
		path string
		want int
	}{{"/health", 200}, {"/health/ready", 503}, {"/api/v1/session", 503}} {
		w := httptest.NewRecorder()
		s.serve(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.want {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
	}
}

func TestStaticSPARoutes(t *testing.T) {
	content := fstest.MapFS{
		"assets/backoffice/index.html":      &fstest.MapFile{Data: []byte("admin")},
		"assets/provider/index.html":        &fstest.MapFile{Data: []byte("provider")},
		"assets/member/index.html":          &fstest.MapFile{Data: []byte("member")},
		"assets/provider/assets/app-abc.js": &fstest.MapFile{Data: []byte("asset")},
	}
	var _ fs.FS = content
	h := staticHandlerFS(content)
	for _, tc := range []struct {
		path, body string
		status     int
	}{{"/", "admin", 200}, {"/patients/123", "admin", 200}, {"/portal/", "provider", 200}, {"/portal/patients/123", "provider", 200}, {"/uye/", "member", 200}, {"/uye/profile", "member", 200}, {"/portal/assets/app-abc.js", "asset", 200}, {"/portal/assets/missing.js", "", 404}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.status || (tc.body != "" && w.Body.String() != tc.body) {
			t.Fatalf("%s: %d %q", tc.path, w.Code, w.Body.String())
		}
	}
}

func TestEmbeddedSPAsWhenBuilt(t *testing.T) {
	if _, err := fs.Stat(assets, "assets/backoffice/index.html"); err != nil {
		t.Skip("release assets not built")
	}
	h := staticHandler()
	for _, path := range []string{"/", "/admin/deep-link", "/portal/", "/portal/patients", "/uye/", "/uye/profile"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatalf("%s: %d, %d bytes", path, w.Code, w.Body.Len())
		}
	}
}

func TestCombinedServerRejectsSingleConnection(t *testing.T) {
	err := Run(context.Background(), config.Config{DBMaxConns: 1}, "invalid-address", slog.Default())
	if err == nil || err.Error() != "KAPSORA_DB_MAX_CONNS must be at least 2 for the combined server" {
		t.Fatalf("expected pool configuration error before opening listener, got %v", err)
	}
}

func TestListenerStartsBeforeDatabaseAndClosesOnShutdown(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	_ = probe.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, config.Config{DatabaseURL: "postgres://none:none@127.0.0.1:1/none", DBMaxConns: 2}, addr, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	client := http.Client{Timeout: 500 * time.Millisecond}
	var live bool
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		resp, e := client.Get("http://" + addr + "/health")
		if e != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == 200 {
			live = true
			break
		}
	}
	if !live {
		cancel()
		t.Fatal("liveness never started")
	}
	resp, err := client.Get("http://" + addr + "/health/ready")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 503 {
		cancel()
		t.Fatalf("readiness %d", resp.StatusCode)
	}
	resp, err = client.Get("http://" + addr + "/api/v1/session")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 503 {
		cancel()
		t.Fatalf("API %d", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown timed out")
	}
	if conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond); err == nil {
		_ = conn.Close()
		t.Fatal("listener remains open")
	}
}
