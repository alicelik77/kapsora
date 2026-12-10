package demo

import (
	"context"
	"encoding/hex"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/crypto/fieldcrypto"
	"github.com/celikbros/kapsora/internal/platform/crypto/fieldcryptostate"
	"github.com/celikbros/kapsora/internal/platform/crypto/localkey"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

func panelTestConfig() config.Config {
	return config.Config{Documents: config.DocumentConfig{
		QuarantineBucket: "quarantine", SecureBucket: "secure",
		UploadURLTTL: 15 * time.Minute, DownloadURLTTL: 5 * time.Minute,
		EncryptionKeyRef: "objectstore:test",
	}}
}

func TestPanelDemoPasswordPolicyCoversHiddenFixtures(t *testing.T) {
	if err := validatePanelOptions(PanelOptions{InitialPassword: "reviewer.a long sample password"}); err == nil {
		t.Fatal("hidden fixture username in initial password passed validation")
	}
	if err := validatePanelOptions(PanelOptions{DirectLogin: true, InitialPassword: "unexpected"}); err == nil {
		t.Fatal("direct login accepted an initial password")
	}
	if err := validatePanelOptions(PanelOptions{InitialPassword: "<private-initial-password-at-least-12-characters>"}); err == nil {
		t.Fatal("documentation placeholder accepted as a shared password")
	}
}

func TestPanelDemoRefusesPopulatedUnownedDatabase(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	if _, err := h.Admin.Exec(ctx, `INSERT INTO iam.actor (identity_subject, identity_issuer, actor_type, display_name)
		VALUES ('existing', 'kapsora', 'HUMAN', 'Existing')`); err != nil {
		t.Fatal(err)
	}
	err := InitializePanelDemo(ctx, h.App, panelTestConfig(), nil, objectstore.NewMemory(), PanelOptions{DirectLogin: true})
	if err == nil || !strings.Contains(err.Error(), "existing tenants, actors or organizations") {
		t.Fatalf("guard: %v", err)
	}
	var count int
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.panel_demo_installation`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("ownership marker written to populated database")
	}
}

func TestPanelDemoCompletesOnceAndPreservesLaterChanges(t *testing.T) {
	h := dbtest.New(t)
	t.Setenv(localkey.MasterKeyEnv, hex.EncodeToString(testMasterKey))
	t.Setenv("KAPSORA_FIELD_ENCRYPTION_ENABLED", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	store, err := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close object store: %v", err)
		}
	})
	start := func() error {
		return InitializePanelDemo(ctx, h.App, panelTestConfig(), logger, store, PanelOptions{DirectLogin: true})
	}
	if err := start(); err != nil {
		t.Fatal(err)
	}
	for _, username := range []string{"admin.a", "member.a", "staff.member"} {
		allowed, err := IsPanelDemoActor(ctx, h.App, username)
		if err != nil || !allowed {
			t.Fatalf("%s selectable: %v, %v", username, allowed, err)
		}
	}
	if allowed, err := IsPanelDemoActor(ctx, h.App, "unknown"); err != nil || allowed {
		t.Fatalf("unknown selectable: %v, %v", allowed, err)
	}
	var before string
	if err := h.Admin.QueryRow(ctx, `SELECT password_hash FROM iam.credential c JOIN iam.actor a ON a.id = c.actor_id
		WHERE a.identity_issuer = 'kapsora' AND a.identity_subject = 'admin.a'`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Admin.Exec(ctx, `UPDATE iam.credential SET must_change_password = true WHERE actor_id = (
		SELECT id FROM iam.actor WHERE identity_issuer = 'kapsora' AND identity_subject = 'admin.a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Admin.Exec(ctx, `UPDATE iam.access_grant SET valid_period = tstzrange(lower(valid_period), clock_timestamp(), '[)') WHERE id = (
		SELECT g.id FROM iam.access_grant g JOIN iam.tenant_membership m ON m.id = g.tenant_membership_id
		JOIN iam.actor a ON a.id = m.actor_id
		WHERE a.identity_subject = 'admin.a' LIMIT 1)`); err != nil {
		t.Fatal(err)
	}
	if err := start(); err != nil {
		t.Fatal(err)
	}
	var after string
	var mustChange bool
	if err := h.Admin.QueryRow(ctx, `SELECT password_hash, must_change_password FROM iam.credential c JOIN iam.actor a ON a.id = c.actor_id
		WHERE a.identity_issuer = 'kapsora' AND a.identity_subject = 'admin.a'`).Scan(&after, &mustChange); err != nil {
		t.Fatal(err)
	}
	if before != after || !mustChange {
		t.Fatalf("restart altered account credential state")
	}
	var revoked int
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.access_grant g JOIN iam.tenant_membership m ON m.id = g.tenant_membership_id
		JOIN iam.actor a ON a.id = m.actor_id
		WHERE a.identity_subject = 'admin.a' AND upper(g.valid_period) IS NOT NULL`).Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	if revoked != 1 {
		t.Fatalf("restart changed revoked grant: %d", revoked)
	}
	// The direct-login permission belongs to the seeded actor ID, not merely its
	// replaceable username.
	if _, err := h.Admin.Exec(ctx, `UPDATE iam.actor SET identity_subject = 'renamed.admin.a'
		WHERE identity_issuer = 'kapsora' AND identity_subject = 'admin.a'`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Admin.Exec(ctx, `INSERT INTO iam.actor(identity_subject, identity_issuer, actor_type, display_name)
		VALUES ('admin.a', 'kapsora', 'HUMAN', 'Replacement')`); err != nil {
		t.Fatal(err)
	}
	if allowed, err := IsPanelDemoActor(ctx, h.App, "admin.a"); err != nil || allowed {
		t.Fatalf("replacement actor inherited demo login: %v, %v", allowed, err)
	}
}

func TestPanelDemoResumesOwnedPartialInstallation(t *testing.T) {
	h := dbtest.New(t)
	t.Setenv(localkey.MasterKeyEnv, hex.EncodeToString(testMasterKey))
	t.Setenv("KAPSORA_FIELD_ENCRYPTION_ENABLED", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	keys, err := fieldcrypto.NewFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if err := fieldcryptostate.Ensure(ctx, h.App, keys); err != nil {
		t.Fatal(err)
	}
	var startedAt time.Time
	if err := h.App.QueryRow(ctx, `INSERT INTO platform.panel_demo_installation(singleton, fixture_version, status, started_at)
		VALUES(true, $1, 'INITIALIZING', clock_timestamp() - interval '2 days') RETURNING started_at`, panelFixtureVersion).Scan(&startedAt); err != nil {
		t.Fatal(err)
	}
	s := newDemoSeeder(t, h.App)
	s.panelMode = true
	if _, err := s.ensureTenant(ctx, "DEMO_A", "Demo Kurum A", "Demo Kurum A"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ensureAccount(ctx, "admin.a", "Demo Admin", "admin.a@demo.test", "one-time passphrase 2026"); err != nil {
		t.Fatal(err)
	}
	store, err := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close object store: %v", err)
		}
	})
	if err := InitializePanelDemo(ctx, h.App, panelTestConfig(), nil, store,
		PanelOptions{InitialPassword: "different initial phrase 2026"}); err == nil || !strings.Contains(err.Error(), "differs from an interrupted installation") {
		t.Fatalf("changed password on resume: %v", err)
	}
	if err := InitializePanelDemo(ctx, h.App, panelTestConfig(), nil, store,
		PanelOptions{InitialPassword: "one-time passphrase 2026"}); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := h.App.QueryRow(ctx, `SELECT status FROM platform.panel_demo_installation WHERE singleton`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "COMPLETE" {
		t.Fatalf("resumed installation status = %s", status)
	}
	var oldDayRun bool
	// The reconciliation days are counted back from the installation day (a week before it is
	// the day the demo member's icmal fell due), so a run on that day proves which day was used.
	if err := h.Admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM billing.reconciliation_run WHERE period_from = $1::date)`, day(startedAt).AddDate(0, 0, -7)).Scan(&oldDayRun); err != nil {
		t.Fatal(err)
	}
	if !oldDayRun {
		t.Fatal("resumed fixture did not use the persisted installation day")
	}
	var forcedChanges int
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.credential c
		JOIN iam.actor a ON a.id = c.actor_id
		WHERE a.identity_issuer = 'kapsora' AND c.must_change_password`).Scan(&forcedChanges); err != nil {
		t.Fatal(err)
	}
	if forcedChanges != 0 {
		t.Fatalf("%d panel demo accounts unexpectedly require password change", forcedChanges)
	}
	if err := InitializePanelDemo(ctx, h.App, panelTestConfig(), nil, store, PanelOptions{}); err != nil {
		t.Fatalf("completed startup required initial password again: %v", err)
	}
}
