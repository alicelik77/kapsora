package server

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

// TestLocalObservationFixture is an opt-in, private dbtest lock rehearsal for
// scripts/load/observe-local.mjs. Its marker files contain no query or session data.
func TestLocalObservationFixture(t *testing.T) {
	if os.Getenv("KAPSORA_LOCAL_OBSERVATION_FIXTURE") != "1" {
		t.Skip("explicit local observation opt-in required")
	}
	if os.Getenv(dbtest.AdminURLEnv) != "postgres://postgres@127.0.0.1:56432/postgres?sslmode=disable" {
		t.Fatal("private loopback dbtest cluster required")
	}
	current := dbtest.NewAtVersion(t, 1)
	other := dbtest.NewAtVersion(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	suffix := current.DBName[len("kapsora_test_"):]
	readerRole := "kapsora_observe_reader_" + suffix
	noinheritRole := "kapsora_observe_noinherit_" + suffix
	bypassRole := "kapsora_observe_bypass_" + suffix
	createdRoles := []string{}
	defer func() {
		for i := len(createdRoles) - 1; i >= 0; i-- {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, err := current.Admin.Exec(cleanupCtx, "DROP ROLE "+pgx.Identifier{createdRoles[i]}.Sanitize())
			cleanupCancel()
			if err != nil {
				t.Errorf("could not remove private rehearsal role: %v", err)
			}
		}
	}()
	for _, role := range []struct{ name, suffix string }{
		{readerRole, "NOLOGIN"}, {noinheritRole, "LOGIN NOINHERIT"}, {bypassRole, "LOGIN BYPASSRLS"},
	} {
		if _, err := current.Admin.Exec(ctx, "CREATE ROLE "+pgx.Identifier{role.name}.Sanitize()+" "+role.suffix); err != nil {
			t.Fatal(err)
		}
		createdRoles = append(createdRoles, role.name)
	}
	for _, statement := range []string{
		"GRANT pg_read_all_stats TO " + pgx.Identifier{readerRole}.Sanitize(),
		"GRANT " + pgx.Identifier{readerRole}.Sanitize() + " TO " + pgx.Identifier{noinheritRole}.Sanitize() + " WITH INHERIT FALSE",
	} {
		if _, err := current.Admin.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	roleURL := func(role string) string {
		u, err := url.Parse(current.AdminURL)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.User(role)
		return u.String()
	}
	noinheritURL := roleURL(noinheritRole)
	bypassURL := roleURL(bypassRole)
	noinheritConn, err := pgx.Connect(ctx, noinheritURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = noinheritConn.Close(context.Background()) }()
	var member, usage bool
	if err := noinheritConn.QueryRow(ctx, `SELECT pg_has_role(current_user,'pg_read_all_stats','MEMBER'), pg_has_role(current_user,'pg_read_all_stats','USAGE')`).Scan(&member, &usage); err != nil {
		t.Fatal(err)
	}
	if !member || usage {
		t.Fatal("NOINHERIT role did not isolate membership from effective stats usage")
	}
	bypassConn, err := pgx.Connect(ctx, bypassURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bypassConn.Close(context.Background()) }()
	var bypass, statsUsage bool
	if err := bypassConn.QueryRow(ctx, `SELECT rolbypassrls, pg_has_role(current_user,'pg_read_all_stats','USAGE') FROM pg_roles WHERE rolname=current_user`).Scan(&bypass, &statsUsage); err != nil {
		t.Fatal(err)
	}
	if !bypass || statsUsage {
		t.Fatal("BYPASSRLS role unexpectedly has stats usage")
	}
	currentHolder, err := pgx.Connect(ctx, current.AdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = currentHolder.Close(context.Background()) }()
	currentWaiter, err := pgx.Connect(ctx, current.AdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = currentWaiter.Close(context.Background()) }()
	otherHolder, err := pgx.Connect(ctx, other.AdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = otherHolder.Close(context.Background()) }()
	otherWaiter, err := pgx.Connect(ctx, other.AdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = otherWaiter.Close(context.Background()) }()
	const lockKey int64 = 427050305
	if _, err := currentHolder.Exec(ctx, `SELECT pg_advisory_lock($1)`, lockKey); err != nil {
		t.Fatal(err)
	}
	if _, err := otherHolder.Exec(ctx, `SELECT pg_advisory_lock($1)`, lockKey); err != nil {
		t.Fatal(err)
	}
	currentWaitCtx, cancelCurrentWait := context.WithCancel(context.Background())
	otherWaitCtx, cancelOtherWait := context.WithCancel(context.Background())
	defer cancelCurrentWait()
	defer cancelOtherWait()
	currentDone := make(chan error, 1)
	otherDone := make(chan error, 1)
	go func() {
		_, err := currentWaiter.Exec(currentWaitCtx, `SELECT pg_advisory_lock($1)`, lockKey)
		currentDone <- err
	}()
	go func() {
		_, err := otherWaiter.Exec(otherWaitCtx, `SELECT pg_advisory_lock($1)`, lockKey)
		otherDone <- err
	}()
	// The aggregate observer must see one current-DB waiter while a different
	// dbtest database also has one. No PID, query text, or client detail escapes.
	deadline := time.Now().Add(15 * time.Second)
	for {
		var n int
		if err := current.Admin.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname IN ($1,$2) AND wait_event_type='Lock'`, current.DBName, other.DBName).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("both private lock waits did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}
	dir := filepath.Join("..", "..", "..", "test-results", "load")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	release := filepath.Join(dir, "observation-release")
	stop := filepath.Join(dir, "observation-stop")
	manifest := filepath.Join(dir, "observation-native-runtime.secret.json")
	for _, path := range []string{release, stop, manifest} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	bytes, err := json.Marshal(map[string]string{"databaseURL": current.AdminURL, "databaseName": current.DBName,
		"noinheritURL": noinheritURL, "bypassURL": bypassURL})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, bytes, 0600); err != nil {
		t.Fatal(err)
	}
	// The manifest holds private connection URLs: a failed removal must be visible.
	defer func() {
		for _, path := range []string{stop, release, manifest} {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Errorf("could not remove private observation marker: %v", err)
			}
		}
	}()
	t.Log("private observation fixture ready; temporary manifest in test-results/load")
	timer := time.NewTimer(75 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	released := false
	for {
		select {
		case <-timer.C:
			t.Fatal("observation rehearsal timed out")
		case <-ticker.C:
			if !released {
				if _, err := os.Stat(release); err == nil {
					if _, err := currentHolder.Exec(ctx, `SELECT pg_advisory_unlock($1)`, lockKey); err != nil {
						t.Fatal(err)
					}
					released = true
					select {
					case <-currentDone:
					case <-time.After(3 * time.Second):
						t.Fatal("current waiter did not unblock")
					}
					if _, err := currentWaiter.Exec(ctx, `SELECT pg_advisory_unlock($1)`, lockKey); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := os.Stat(stop); err == nil {
				if !released {
					t.Fatal("current lock was never released")
				}
				var currentWaits, otherWaits int
				if err := current.Admin.QueryRow(ctx, `SELECT count(*) FILTER (WHERE datname=$1), count(*) FILTER (WHERE datname=$2) FROM pg_stat_activity WHERE wait_event_type='Lock'`, current.DBName, other.DBName).Scan(&currentWaits, &otherWaits); err != nil {
					t.Fatal(err)
				}
				if currentWaits != 0 || otherWaits < 1 {
					t.Fatal("release did not leave only the other private database waiting")
				}
				cancelOtherWait()
				select {
				case <-otherDone:
				case <-time.After(3 * time.Second):
					t.Fatal("other waiter did not cancel")
				}
				if _, err := otherHolder.Exec(ctx, `SELECT pg_advisory_unlock($1)`, lockKey); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
	}
}
