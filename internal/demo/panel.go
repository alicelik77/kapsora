package demo

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	benefitapp "github.com/celikbros/kapsora/internal/benefit/application"
	catalogapp "github.com/celikbros/kapsora/internal/catalog/application"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	notificationapp "github.com/celikbros/kapsora/internal/notification/application"
	partyapp "github.com/celikbros/kapsora/internal/party/application"
	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/crypto/fieldcrypto"
	"github.com/celikbros/kapsora/internal/platform/crypto/fieldcryptostate"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

// panelFixtureVersion 4: the story is dated in one order (each icmal bills the month before
// the one it was decided in, and every record and work item carries the moment its step
// happened), the receipt of the member's reimbursement is attached to its request, and the
// administrator and the clinic desk carry the names their login cards show. The balances are
// those of version 3.
//
// panelFixtureVersion 3: a claim on the health budget draws what the payer pays (the
// visit's 1 200 of 1 500) rather than the tariff, so the seeded balances changed.
const panelFixtureVersion = 4

// PanelOptions controls how the first installation creates demo credentials.
// DirectLogin creates unrevealed random passwords; the explicit demo login endpoint
// uses its own actor whitelist. Password mode requires an operator supplied initial
// password that testers can use immediately. A completed installation never
// rewrites a password that a tester later changes.
type PanelOptions struct {
	DirectLogin     bool
	InitialPassword string
}

// InitializePanelDemo installs the full scenario once on a new database. The marker
// owns an interrupted installation so service-level writes can be resumed safely.
// The caller must opt into demo mode explicitly before calling this function.
func InitializePanelDemo(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, logger *slog.Logger, store objectstore.Store, opts PanelOptions) error {
	if pool == nil || store == nil {
		return errors.New("panel demo needs a database pool and object store")
	}
	if logger == nil {
		logger = slog.Default()
	}

	// Hold a session advisory lock, not a transaction, while normal service methods
	// commit their own transactions and write documents through the supplied store.
	lock, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer lock.Release()
	if _, err = lock.Exec(ctx, `SELECT pg_advisory_lock(1514756946, 1)`); err != nil {
		return err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var unlocked bool
		if err := lock.QueryRow(unlockCtx, `SELECT pg_advisory_unlock(1514756946, 1)`).Scan(&unlocked); err != nil || !unlocked {
			// A session lock must never return to the shared pool still held.
			conn := lock.Hijack()
			_ = conn.Close(context.Background())
		}
	}()

	var status string
	var version int
	var startedAt time.Time
	err = lock.QueryRow(ctx, `SELECT status, fixture_version, started_at FROM platform.panel_demo_installation WHERE singleton`).Scan(&status, &version, &startedAt)
	switch {
	case err == nil:
		if version != panelFixtureVersion {
			return fmt.Errorf("panel demo fixture version %d is unsupported", version)
		}
		if status == "COMPLETE" {
			return ensurePanelFiscalExtension(ctx, pool, cfg.Demo.Enabled, logger)
		}
		if status != "INITIALIZING" {
			return fmt.Errorf("panel demo installation has unexpected status %q", status)
		}
	case errors.Is(err, pgx.ErrNoRows):
		if err := validatePanelOptions(opts); err != nil {
			return err
		}
		var occupied bool
		if err = lock.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.tenant) OR EXISTS(SELECT 1 FROM iam.actor) OR EXISTS(SELECT 1 FROM directory.organization)`).Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			return errors.New("panel demo refuses a database with existing tenants, actors or organizations")
		}
		if err = lock.QueryRow(ctx, `INSERT INTO platform.panel_demo_installation (singleton, fixture_version, status) VALUES (true, $1, 'INITIALIZING') RETURNING started_at`, panelFixtureVersion).Scan(&startedAt); err != nil {
			return err
		}
	default:
		return err
	}
	if err := validatePanelOptions(opts); err != nil {
		return err
	}
	if !opts.DirectLogin {
		for _, username := range panelFixtureUsernames {
			var hash string
			err := lock.QueryRow(ctx, `SELECT c.password_hash FROM iam.actor a JOIN iam.credential c ON c.actor_id = a.id
				WHERE a.identity_issuer = 'kapsora' AND a.identity_subject = $1`, username).Scan(&hash)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			matches, _, verifyErr := domain.VerifyPassword(opts.InitialPassword, hash, domain.DefaultPasswordParams())
			if verifyErr != nil || !matches {
				return errors.New("panel demo initial password differs from an interrupted installation")
			}
		}
	}

	keys, err := fieldcrypto.NewFromEnv()
	if err != nil {
		return err
	}
	if err = fieldcryptostate.Ensure(ctx, pool, keys); err != nil {
		return err
	}
	clock := &seedClock{at: startedAt.UTC()}
	_, localStore := store.(*objectstore.Local)
	deps := seedDeps{Pool: pool, Keys: keys, Store: store, Logger: logger, Clock: clock,
		Storage: documentapp.Storage{
			Local:            localStore,
			QuarantineBucket: cfg.Documents.QuarantineBucket,
			SecureBucket:     cfg.Documents.SecureBucket,
			UploadTTL:        cfg.Documents.UploadURLTTL,
			DownloadTTL:      cfg.Documents.DownloadURLTTL,
			EncryptionKeyRef: cfg.Documents.EncryptionKeyRef,
		},
	}
	var catalogSvc *catalogapp.Service
	var notificationSvc *notificationapp.Service
	var benefitSvc *benefitapp.Service
	var partySvc *partyapp.Service
	catalogSvc, notificationSvc, benefitSvc, partySvc, err = newReferenceServices(deps)
	if err != nil {
		return err
	}
	sink := identitypg.NewAuditSink(pool, auditpg.New(), logger)
	credentials := identitypg.NewCredentialRepository(pool)
	svc, err := application.New(application.Deps{
		Credentials: credentials, Sessions: identitypg.NewSessionStore(pool), Audit: sink,
		Policy: domain.DefaultPolicy(), Lockout: domain.DefaultLockout(),
	})
	if err != nil {
		return err
	}
	verticals, err := newVerticals(deps)
	if err != nil {
		return err
	}
	s := &seeder{panelMode: true, demoPassword: opts.InitialPassword,
		panelStartedAt: startedAt.UTC(),
		pool:           pool, svc: svc, credentials: credentials,
		provisioner: application.NewProvisioner(identitypg.NewProvisioningRepository(pool), sink),
		catalog:     catalogSvc, notifications: notificationSvc, benefits: benefitSvc,
		party: partySvc, keys: keys, clock: clock, biz: verticals,
	}
	if err = s.demo(ctx); err != nil {
		return fmt.Errorf("panel demo initialization: %w", err)
	}
	// Persist the exact fixture actors before COMPLETE is visible to demo login.
	for username := range panelDemoUsernames {
		var actorID string
		if err = lock.QueryRow(ctx, `SELECT id FROM iam.actor WHERE identity_issuer = 'kapsora' AND identity_subject = $1`, username).Scan(&actorID); err != nil {
			return fmt.Errorf("panel demo actor %s: %w", username, err)
		}
		tag, insertErr := lock.Exec(ctx, `INSERT INTO platform.panel_demo_actor (username, actor_id) VALUES ($1, $2)
			ON CONFLICT (username) DO UPDATE SET actor_id = EXCLUDED.actor_id
			WHERE platform.panel_demo_actor.actor_id = EXCLUDED.actor_id`, username, actorID)
		if insertErr != nil {
			return insertErr
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("panel demo actor %s no longer matches installation ownership", username)
		}
	}
	if _, err = lock.Exec(ctx, `UPDATE platform.panel_demo_installation SET status = 'COMPLETE', completed_at = clock_timestamp() WHERE singleton AND fixture_version = $1 AND status = 'INITIALIZING'`, panelFixtureVersion); err != nil {
		return err
	}
	logger.Info("panel demo fixture initialized", "version", panelFixtureVersion)
	return ensurePanelFiscalExtension(ctx, pool, cfg.Demo.Enabled, logger)
}

var panelDemoUsernames = map[string]bool{
	"admin.a": true, "provider.a": true,
	"financial.reviewer": true, "payer.approver": true,
	"doctor.a": true, "sponsor.hr": true, "billing.a": true,
	"reservation.a": true, "member.a": true, "staff.member": true,
}

var panelFixtureUsernames = []string{
	"admin.a", "reviewer.a", "provider.a", "admin.b", "both.ab",
	"financial.reviewer", "payer.approver", "doctor.a", "sponsor.hr",
	"billing.a", "reservation.a", "member.a", "staff.member",
}

// IsPanelDemoActor permits only a listed fixture actor after installation completes.
// The demo login route must also be gated by its explicit server configuration.
func IsPanelDemoActor(ctx context.Context, pool *pgxpool.Pool, username string) (bool, error) {
	username = domain.NormalizeUsername(username)
	if !panelDemoUsernames[username] {
		return false, nil
	}
	var allowed bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM platform.panel_demo_installation p
		JOIN platform.panel_demo_actor d ON d.username = $1
		JOIN iam.actor a ON a.id = d.actor_id AND a.identity_issuer = 'kapsora' AND a.identity_subject = $1 AND a.status = 'ACTIVE'
		JOIN iam.credential c ON c.actor_id = a.id
		WHERE p.singleton AND p.fixture_version = $2 AND p.status = 'COMPLETE'
	)`, username, panelFixtureVersion).Scan(&allowed)
	return allowed, err
}

func validatePanelOptions(opts PanelOptions) error {
	if opts.DirectLogin {
		if opts.InitialPassword != "" {
			return errors.New("panel demo direct login cannot use an initial password")
		}
		return nil
	}
	if strings.TrimSpace(opts.InitialPassword) == "" {
		return errors.New("panel demo password mode needs KAPSORA_DEMO_PASSWORD")
	}
	trimmed := strings.TrimSpace(opts.InitialPassword)
	if strings.HasPrefix(trimmed, "<") && strings.HasSuffix(trimmed, ">") {
		return errors.New("panel demo initial password is a documentation placeholder")
	}
	for _, username := range panelFixtureUsernames {
		if err := domain.ValidatePassword(opts.InitialPassword, username); err != nil {
			return fmt.Errorf("panel demo initial password does not meet policy: %w", err)
		}
	}
	return nil
}
