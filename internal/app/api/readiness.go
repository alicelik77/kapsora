package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/platform/antivirus"
	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/health"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

// newReadiness probes the same document dependencies the API and worker require.
// The scanner is only pinged here; scanning remains exclusively in the worker.
func newReadiness(postgres health.Check, cfg config.DocumentConfig) (*health.Checker, error) {
	checker := health.NewChecker(2*time.Second).Add("postgresql", postgres)
	if cfg.Backend == "local" {
		for _, bucket := range []string{"quarantine", "secure"} {
			name := bucket
			checker.Add("objectstore."+name, func(ctx context.Context) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				info, err := os.Lstat(filepath.Join(cfg.Home, "storage", name))
				if err != nil {
					return err
				}
				if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					return errors.New("unsafe storage directory")
				}
				return nil
			})
		}
	} else {
		store, err := objectstore.NewS3(objectstore.S3Options{
			Endpoint: cfg.Endpoint, Region: cfg.Region,
			AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey,
		})
		if err != nil {
			return nil, err
		}
		checker.Add("objectstore.quarantine", func(ctx context.Context) error { return store.CheckBucket(ctx, cfg.QuarantineBucket) }).
			Add("objectstore.secure", func(ctx context.Context) error { return store.CheckBucket(ctx, cfg.SecureBucket) })
	}
	clamOptions := antivirus.ClamdOptions{Timeout: cfg.ScannerTimeout,
		MaxStreamBytes: cfg.ScannerMaxStreamBytes}
	if cfg.Backend == "local" {
		clamOptions.Socket = cfg.ScannerSocket
	} else {
		clamOptions.Address = cfg.ScannerAddr
	}
	scanner, err := antivirus.NewClamd(clamOptions)
	if err != nil {
		return nil, err
	}
	return checker.Add("clamd", scanner.Ping), nil
}

// ReadinessChecker probes the shared database and document dependencies.
func ReadinessChecker(pool *pgxpool.Pool, cfg config.DocumentConfig) (*health.Checker, error) {
	return newReadiness(health.PostgresCheck(pool), cfg)
}
