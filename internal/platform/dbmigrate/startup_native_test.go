package dbmigrate_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/panel"
)

// This exercises the panel's one-owner path on a disposable native PostgreSQL
// database. The administrative URL is read only to create and remove test objects.
func TestStartupNativeOneOwner(t *testing.T) {
	adminURL := testAdminURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect test administrator: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	suffix := randomHex(t, 5)
	role := "kapsora_owner_test_" + suffix
	database := "kapsora_owner_test_" + suffix
	password := randomHex(t, 24)
	roleSQL := pgx.Identifier{role}.Sanitize()
	dbSQL := pgx.Identifier{database}.Sanitize()
	if _, err := admin.Exec(ctx, fmt.Sprintf("CREATE ROLE %s LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE PASSWORD '%s'", roleSQL, password)); err != nil {
		t.Fatalf("create disposable owner: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		_, _ = admin.Exec(cleanupCtx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", dbSQL))
		_, _ = admin.Exec(cleanupCtx, fmt.Sprintf("DROP ROLE IF EXISTS %s", roleSQL))
	})
	if _, err := admin.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s OWNER %s", dbSQL, roleSQL)); err != nil {
		t.Fatalf("create disposable database: %v", err)
	}
	parsed, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal("invalid test administrator URL")
	}
	parsed.Path = "/" + database
	parsed.User = url.UserPassword(role, password)
	ownerURL := parsed.String()
	pool, err := pgxpool.New(ctx, ownerURL)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("connect disposable owner: %v", err)
	}
	if err := panel.CheckRuntimeRole(ctx, pool); err != nil {
		t.Fatalf("non-privileged owner rejected while other global roles exist: %v", err)
	}

	// A failed SQL file must roll back its schema and version update together.
	if _, err := pool.Exec(ctx, `CREATE SCHEMA platform; CREATE TABLE platform.tenant (collision integer)`); err != nil {
		t.Fatal(err)
	}
	if _, err := dbmigrate.Startup(ctx, pool); err == nil {
		t.Fatal("expected first migration collision")
	}
	var versionTableExists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&versionTableExists); err != nil {
		t.Fatal(err)
	}
	if versionTableExists {
		t.Fatal("failed migration committed its version table")
	}
	if _, err := pool.Exec(ctx, `DROP TABLE platform.tenant; DROP SCHEMA platform`); err != nil {
		t.Fatal(err)
	}

	var results [2]dbmigrate.Status
	var failures [2]error
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], failures[i] = dbmigrate.Startup(ctx, pool)
		}(i)
	}
	wg.Wait()
	for i := range results {
		if failures[i] != nil || results[i].Dirty || results[i].Version == 0 {
			t.Fatalf("concurrent startup %d: %+v, %v", i, results[i], failures[i])
		}
	}
	if results[0].Version != results[1].Version {
		t.Fatalf("concurrent versions differ: %d and %d", results[0].Version, results[1].Version)
	}
	st, err := dbmigrate.Startup(ctx, pool)
	if err != nil || st != results[0] {
		t.Fatalf("repeat startup: %+v, %v", st, err)
	}
	var super, bypass bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&super, &bypass); err != nil || super || bypass {
		t.Fatalf("owner role attributes: super=%t bypass=%t err=%v", super, bypass, err)
	}
	var forced int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='party' AND c.relforcerowsecurity`).Scan(&forced); err != nil || forced == 0 {
		t.Fatalf("migrated schema has no forced RLS: count=%d err=%v", forced, err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE platform.owner_rls_probe(tenant_id uuid NOT NULL, value text NOT NULL); SELECT platform.enable_tenant_rls('platform.owner_rls_probe')`); err != nil {
		t.Fatal(err)
	}
	const tenantA = "11111111-1111-1111-1111-111111111111"
	const tenantB = "22222222-2222-2222-2222-222222222222"
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SET LOCAL app.tenant_id = '`+tenantA+`'; INSERT INTO platform.owner_rls_probe VALUES ('`+tenantA+`','visible')`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM platform.owner_rls_probe`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("owner bypassed RLS without tenant: count=%d err=%v", count, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO platform.owner_rls_probe VALUES ('`+tenantB+`','denied')`); err == nil {
		t.Fatal("owner inserted row without tenant context")
	}
	if _, err := pool.Exec(ctx, `UPDATE public.schema_migrations SET dirty=true`); err != nil {
		t.Fatal(err)
	}
	if _, err := dbmigrate.Startup(ctx, pool); err == nil || !strings.Contains(err.Error(), "dirty") {
		t.Fatalf("dirty version not rejected: %v", err)
	}
}

func testAdminURL(t *testing.T) string {
	t.Helper()
	if value := os.Getenv("KAPSORA_TEST_ADMIN_DATABASE_URL"); value != "" {
		return value
	}
	// Local test runs use .env. Never print its contents or the resulting URL.
	data, err := os.ReadFile("../../../.env")
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
			if ok && key == "KAPSORA_TEST_ADMIN_DATABASE_URL" {
				return strings.Trim(strings.TrimSpace(value), "\"'\r")
			}
		}
	}
	t.Skip("native PostgreSQL test administrator URL unavailable")
	return ""
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	buffer := make([]byte, n)
	if _, err := rand.Read(buffer); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buffer)
}
