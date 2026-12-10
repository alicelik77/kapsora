package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestPanelStartupDemoSharedPasswordSessionAndTenant(t *testing.T) {
	h := dbtest.New(t)
	// dbtest migrates as its owner role and hands the runtime a least-privileged
	// application role. The panel startup must read the already current version.
	h.AdminExec(`GRANT SELECT ON public.schema_migrations TO kapsora_app`)
	t.Setenv("KAPSORA_FIELD_ENCRYPTION_ENABLED", "false")
	t.Setenv("KAPSORA_LOCAL_MASTER_KEY", "")
	const password = "PanelDemoInitialPassword2026!"
	cfg := config.Config{
		Environment: config.EnvProduction, DatabaseURL: h.AppURL, DBMaxConns: 4,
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
	client := &http.Client{Timeout: 5 * time.Second}
	base := "http://" + addr
	deadline := time.Now().Add(5 * time.Minute)
	for {
		resp, err := client.Get(base + "/api/v1/demo")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("panel demo never became ready")
		}
		select {
		case err := <-done:
			done <- err
			t.Fatalf("panel stopped during initialization: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
	}
	resp, err := client.Get(base + "/api/v1/demo")
	if err != nil {
		t.Fatal(err)
	}
	statusBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || strings.TrimSpace(string(statusBody)) != `{"enabled":true,"loginMode":"password"}` {
		t.Fatalf("demo status: %d %s", resp.StatusCode, statusBody)
	}
	login, err := client.Post(base+"/api/v1/session/login", "application/json",
		strings.NewReader(`{"username":"admin.a","password":"`+password+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = login.Body.Close() }()
	var session struct {
		ActorID            string `json:"actorId"`
		CSRFToken          string `json:"csrfToken"`
		MustChangePassword bool   `json:"mustChangePassword"`
	}
	if err := json.NewDecoder(login.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	if login.StatusCode != 200 || session.ActorID == "" || session.CSRFToken == "" || session.MustChangePassword || len(login.Cookies()) == 0 {
		t.Fatalf("login status %d session %+v", login.StatusCode, session)
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/api/v1/tenants", nil)
	req.AddCookie(login.Cookies()[0])
	tenants, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tenants.Body.Close() }()
	var listed struct {
		Items []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"items"`
	}
	if err := json.NewDecoder(tenants.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	if tenants.StatusCode != 200 || len(listed.Items) == 0 {
		t.Fatalf("tenant list status %d body %v", tenants.StatusCode, listed)
	}
	var demoTenant string
	for _, item := range listed.Items {
		if item.Code == "DEMO_A" {
			demoTenant = item.ID
		}
	}
	if demoTenant == "" {
		t.Fatalf("DEMO_A not visible in tenant list: %+v", listed.Items)
	}
	switchBody, _ := json.Marshal(map[string]string{"tenantId": demoTenant})
	req, _ = http.NewRequest(http.MethodPost, base+"/api/v1/session/switch-tenant", bytes.NewReader(switchBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", session.CSRFToken)
	req.Header.Set("X-Kapsora-App", "backoffice")
	req.AddCookie(login.Cookies()[0])
	switched, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = switched.Body.Close()
	if switched.StatusCode != 200 {
		t.Fatalf("switch tenant status %d", switched.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodGet, base+"/api/v1/session", nil)
	req.AddCookie(login.Cookies()[0])
	current, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = current.Body.Close() }()
	var sessionAfter struct {
		ActiveTenantID string `json:"activeTenantId"`
	}
	if err := json.NewDecoder(current.Body).Decode(&sessionAfter); err != nil {
		t.Fatal(err)
	}
	if current.StatusCode != 200 || sessionAfter.ActiveTenantID != demoTenant {
		t.Fatalf("active tenant status %d value %q", current.StatusCode, sessionAfter.ActiveTenantID)
	}
	req, _ = http.NewRequest(http.MethodGet, base+"/api/v1/organizations/", nil)
	req.Header.Set("X-Tenant-ID", demoTenant)
	req.Header.Set("X-Kapsora-App", "backoffice")
	req.AddCookie(login.Cookies()[0])
	protected, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = protected.Body.Close()
	if protected.StatusCode != 200 {
		t.Fatalf("protected tenant list status %d", protected.StatusCode)
	}
	for _, username := range []string{"provider.a", "member.a"} {
		body, _ := json.Marshal(map[string]string{"username": username, "password": password})
		other, err := client.Post(base+"/api/v1/session/login", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		var otherSession struct {
			ActorID            string `json:"actorId"`
			MustChangePassword bool   `json:"mustChangePassword"`
		}
		decodeErr := json.NewDecoder(other.Body).Decode(&otherSession)
		_ = other.Body.Close()
		if decodeErr != nil || other.StatusCode != 200 || otherSession.ActorID == "" || otherSession.MustChangePassword {
			t.Fatalf("shared password login for %s: status %d, session %+v, decode %v", username, other.StatusCode, otherSession, decodeErr)
		}
	}
}
