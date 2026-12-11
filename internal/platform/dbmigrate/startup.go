package dbmigrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/db/migrations"
)

// Startup applies embedded migrations using the same owner connection as runtime.
// The session advisory lock serializes starts; each SQL file and its version update
// commit together, so a killed process leaves either the old or the new version.
func Startup(ctx context.Context, pool *pgxpool.Pool) (Status, error) {
	files, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return Status{}, err
	}
	type migration struct {
		version uint
		name    string
	}
	var pending []migration
	for _, file := range files {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".up.sql") {
			continue
		}
		prefix, _, ok := strings.Cut(file.Name(), "_")
		v, e := strconv.ParseUint(prefix, 10, 32)
		if !ok || e != nil || v == 0 {
			return Status{}, fmt.Errorf("invalid migration name %q", file.Name())
		}
		pending = append(pending, migration{uint(v), file.Name()})
	}
	if len(pending) == 0 {
		return Status{}, errors.New("no embedded migrations")
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].version < pending[j].version })
	for i := 1; i < len(pending); i++ {
		if pending[i].version == pending[i-1].version {
			return Status{}, errors.New("duplicate migration version")
		}
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return Status{}, err
	}
	defer conn.Release()
	// A fixed pair of signed int32 keys avoids depending on application schema state.
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock(1263682386, 1)`); err != nil {
		return Status{}, err
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(1263682386, 1)`) }()
	var exists bool
	if err = conn.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return Status{}, err
	}
	var current uint
	if exists {
		var version int64
		var dirty bool
		err = conn.QueryRow(ctx, `SELECT version, dirty FROM public.schema_migrations`).Scan(&version, &dirty)
		if err != nil {
			return Status{}, fmt.Errorf("read schema version: %w", err)
		}
		if dirty {
			return Status{}, fmt.Errorf("schema migration %d is dirty; manual recovery required", version)
		}
		if version < 0 {
			return Status{}, errors.New("negative schema version")
		}
		current = uint(version)
	}
	latest := pending[len(pending)-1].version
	if current > latest {
		return Status{}, fmt.Errorf("database schema version %d is newer than binary %d", current, latest)
	}
	for _, item := range pending {
		if item.version <= current {
			continue
		}
		body, e := fs.ReadFile(migrations.FS, item.name)
		if e != nil {
			return Status{}, e
		}
		tx, e := conn.Begin(ctx)
		if e != nil {
			return Status{}, e
		}
		// The panel has only the existing owner user. Legacy SQL grants to a
		// separate app role remain available to the old CLI, but are skipped here.
		_, e = tx.Exec(ctx, `SELECT set_config('kapsora.skip_legacy_grants','on',true)`)
		if e == nil && !exists {
			_, e = tx.Exec(ctx, `CREATE TABLE public.schema_migrations (version bigint NOT NULL PRIMARY KEY, dirty boolean NOT NULL)`)
			if e == nil {
				exists = true
			}
		}
		if e == nil {
			_, e = tx.Exec(ctx, string(body), pgx.QueryExecModeSimpleProtocol)
		}
		if e == nil {
			_, e = tx.Exec(ctx, `DELETE FROM public.schema_migrations`)
		}
		if e == nil {
			_, e = tx.Exec(ctx, `INSERT INTO public.schema_migrations(version,dirty) VALUES($1,false)`, item.version)
		}
		if e != nil {
			_ = tx.Rollback(ctx)
			return Status{}, fmt.Errorf("migration %s: %w", item.name, e)
		}
		if e = tx.Commit(ctx); e != nil {
			return Status{}, fmt.Errorf("commit migration %s: %w", item.name, e)
		}
		current = item.version
	}
	return Status{Version: current}, nil
}
