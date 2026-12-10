package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/telemetry"
)

// This opt-in acceptance test owns its database and server. The normal Go test run
// never starts k6 or writes business records to a configured application database.
func TestDisposableFiveFlowLoadSmoke(t *testing.T) {
	if os.Getenv("KAPSORA_RUN_LOAD_SMOKE_TEST") != "1" {
		t.Skip("set KAPSORA_RUN_LOAD_SMOKE_TEST=1 for the disposable five-flow smoke")
	}
	if os.Getenv(dbtest.AdminURLEnv) == "" {
		t.Skipf("%s is required for the disposable five-flow smoke", dbtest.AdminURLEnv)
	}
	h := dbtest.New(t)
	h.AdminExec(`GRANT SELECT ON public.schema_migrations TO kapsora_app`)
	t.Setenv("KAPSORA_FIELD_ENCRYPTION_ENABLED", "false")
	t.Setenv("KAPSORA_LOCAL_MASTER_KEY", "")
	const password = "PanelDemoInitialPassword2026!"
	cfg := config.Config{
		Environment: config.EnvProduction, DatabaseURL: h.AppURL, DBMaxConns: 4,
		TelemetryEnabled: true,
		Session: config.SessionConfig{CookieSecure: true, SigningKey: bytes.Repeat([]byte{0x4e}, 32),
			IdleTimeout: 30 * time.Minute, AbsoluteLifetime: 8 * time.Hour, StepUpWindow: 10 * time.Minute},
		Demo:        config.DemoConfig{Enabled: true, LoginMode: "password", InitialPassword: password},
		Invitations: config.InvitationConfig{LinkBase: "https://demo.example.test"},
		Documents: config.DocumentConfig{Backend: "local", Home: t.TempDir(),
			MaxUploadBytes: 50 << 20, StorageBudgetBytes: 1 << 30, ScannerMaxStreamBytes: 25 << 20,
			QuarantineBucket: "quarantine", SecureBucket: "secure", UploadURLTTL: 15 * time.Minute,
			DownloadURLTTL: 5 * time.Minute, EncryptionKeyRef: "objectstore:test"},
	}
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	_ = probe.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	var serverLogs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&serverLogs, nil))
	go func() { done <- Run(ctx, cfg, addr, logger) }()
	var telemetryReceiptPath string
	defer func() {
		if telemetryReceiptPath == "" {
			return
		}
		var records []json.RawMessage
		for _, line := range bytes.Split(bytes.TrimSpace(serverLogs.Bytes()), []byte("\n")) {
			var entry map[string]json.RawMessage
			if json.Unmarshal(line, &entry) != nil {
				continue
			}
			var message string
			if json.Unmarshal(entry["msg"], &message) != nil || message != "telemetry aggregate" {
				continue
			}
			var kind string
			_ = json.Unmarshal(entry["kind"], &kind)
			if kind == "interval" {
				// Whitelist only fixed aggregate fields; never persist general server logs.
				b, err := json.Marshal(map[string]json.RawMessage{
					"at": entry["at"], "durationBoundsMS": entry["duration_bounds_ms"],
					"http": entry["http"], "notificationMaterialization": entry["notification_materialization"],
				})
				if err == nil {
					records = append(records, b)
				}
			} else if raw, ok := entry["record"]; ok {
				var encoded string
				var sample telemetry.DBRecord
				if json.Unmarshal(raw, &encoded) == nil && json.Unmarshal([]byte(encoded), &sample) == nil {
					b, err := json.Marshal(sample)
					if err == nil {
						records = append(records, b)
					}
				}
			}
		}
		if len(records) == 0 {
			t.Error("no server-recorded telemetry aggregate")
			return
		}
		b, err := json.MarshalIndent(records, "", "  ")
		if err != nil {
			t.Error(err)
			return
		}
		if err := os.WriteFile(telemetryReceiptPath, append(b, '\n'), 0o600); err != nil {
			t.Error(err)
		}
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("disposable server stopped: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Error("disposable server shutdown timed out")
		}
	}()

	baseURL := "http://" + addr
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(5 * time.Minute)
	for {
		resp, err := client.Get(baseURL + "/api/v1/demo")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("disposable demo API never initialized")
		}
		select {
		case err := <-done:
			done <- err
			t.Fatal("disposable server stopped during initialization")
		case <-time.After(100 * time.Millisecond):
		}
	}

	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fixturePath := filepath.Join(t.TempDir(), "fixture.json")
	reportPath := filepath.Join(repo, "test-results", "load", "disposable-smoke-"+h.DBName+".json")
	telemetryReceiptPath = filepath.Join(repo, "test-results", "load", "telemetry-smoke-"+h.DBName+".json")
	if err := os.MkdirAll(filepath.Dir(reportPath), 0o700); err != nil {
		t.Fatal(err)
	}
	childEnv := make([]string, 0, len(os.Environ())+5)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "KAPSORA_") || strings.HasPrefix(name, "K6_") ||
			strings.Contains(strings.ToUpper(name), "DATABASE_URL") {
			continue
		}
		childEnv = append(childEnv, entry)
	}
	childEnv = append(childEnv,
		"KAPSORA_LOAD_BASE_URL="+baseURL,
		"KAPSORA_LOAD_PASSWORD="+password,
		"KAPSORA_LOAD_DISPOSABLE=1",
		"KAPSORA_LOAD_FIXTURE="+fixturePath,
		"KAPSORA_LOAD_OUTPUT="+reportPath,
	)
	applyRehearsal := os.Getenv("KAPSORA_RUN_LOAD_APPLY_TEST") == "1"
	if applyRehearsal {
		childEnv = append(childEnv, "KAPSORA_LOAD_IMPORT_APPLY_REHEARSAL=1", "KAPSORA_LOAD_TARGET_NAME=local-disposable-demo")
	}
	runNode := func(stage, script string, timeout time.Duration) {
		t.Helper()
		childCtx, stop := context.WithTimeout(context.Background(), timeout)
		defer stop()
		cmd := exec.CommandContext(childCtx, "node", script)
		cmd.Dir = repo
		cmd.Env = childEnv
		// Script output stays in memory: a future dependency must not leak a
		// password, cookie or connection URL into Go test logs.
		var output bytes.Buffer
		cmd.Stdout = &output
		cmd.Stderr = &output
		if err := cmd.Run(); err != nil {
			// Extract only harness-owned operation names, numeric statuses and
			// fixed problem codes. Never print raw k6 output or response bodies.
			diagnostic := regexp.MustCompile(`(?:session\.[a-z-]+|[a-z]+\.[a-z-]+) returned HTTP [0-9]{3}(?: \([A-Z_0-9]{1,80}\))?`).FindString(output.String())
			if diagnostic == "" {
				diagnostic = regexp.MustCompile(`Import counters: expected=(?:[0-9]+|invalid) rowCount=(?:[0-9]+|invalid) valid=(?:[0-9]+|invalid) invalid=(?:[0-9]+|invalid) conflict=(?:[0-9]+|invalid)`).FindString(output.String())
			}
			if diagnostic != "" {
				t.Logf("%s diagnostic: %s", stage, diagnostic)
			}
			if childCtx.Err() != nil {
				t.Fatalf("%s timed out", stage)
			}
			t.Fatalf("%s failed: %v", stage, err)
		}
	}
	runNode("disposable fixture preparation", filepath.Join("scripts", "load", "prepare-demo.mjs"), 2*time.Minute)
	runNode("disposable five-flow smoke", filepath.Join("scripts", "load", "run.mjs"), 6*time.Minute)

	encoded, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Mode                          string   `json:"mode"`
		Qualification                 string   `json:"qualification"`
		CoveredWorkloads              []string `json:"coveredWorkloads"`
		OmittedWorkloads              []string `json:"omittedWorkloads"`
		Environment                   string   `json:"environment"`
		ServerReadinessVerified       bool     `json:"serverReadinessVerified"`
		ProcessExitCode               int      `json:"processExitCode"`
		RunCompletedSuccessfully      bool     `json:"runCompletedSuccessfully"`
		FullCapacityAccepted          bool     `json:"fullCapacityAccepted"`
		ImportApplyRehearsalRequested bool     `json:"importApplyRehearsalRequested"`
	}
	if err := json.Unmarshal(encoded, &report); err != nil {
		t.Fatalf("decode aggregate report: %v", err)
	}
	if report.Mode != "smoke" || report.Qualification != "functional_smoke_only" ||
		report.Environment != "local-disposable-demo" || report.ServerReadinessVerified || report.ProcessExitCode != 0 ||
		!report.RunCompletedSuccessfully || report.FullCapacityAccepted || report.ImportApplyRehearsalRequested != applyRehearsal || len(report.OmittedWorkloads) != 0 ||
		strings.Join(report.CoveredWorkloads, ",") != "read,write,eligibility,hold,import" {
		t.Fatal("five-flow aggregate report does not show a complete successful functional smoke")
	}
	if applyRehearsal {
		t.Logf("disposable five-flow import apply rehearsal passed; aggregate report: %s", reportPath)
	} else {
		t.Logf("disposable five-flow functional smoke passed; aggregate report: %s", reportPath)
	}
}
