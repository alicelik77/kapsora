package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

func TestCurrentContextTxRechecksGrantAfterGraphWaitWithOneConnection(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("document_context_tx")
	actor := h.CreateActor("document-context-tx", "Document Context Tx")
	h.AdminExec(`INSERT INTO iam.credential(actor_id,password_hash) VALUES($1,'$argon2id$test')`, actor)
	membership := h.CreateMembership(tenant, actor)
	var role, grant uuid.UUID
	if err := h.Admin.QueryRow(t.Context(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'DOCUMENT_CONTEXT_TX','Document context tx') RETURNING id`, tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		VALUES($1,$2,'document.link'),($1,$2,'document.legal_hold.manage')`, tenant, role)
	if err := h.Admin.QueryRow(t.Context(), `INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type)
		VALUES($1,$2,$3,'TENANT') RETURNING id`, tenant, membership, role).Scan(&grant); err != nil {
		t.Fatal(err)
	}
	const sessionID = "document-context-tx-session"
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at)
		VALUES($1,$2,$3,clock_timestamp()+interval '1 hour')`, domain.TokenHash(sessionID), actor, tenant)

	config, err := pgxpool.ParseConfig(h.AppURL)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sessions := identitypg.NewSessionStore(pool)
	svc, err := identityapp.New(identityapp.Deps{Credentials: identitypg.NewCredentialRepository(pool),
		Sessions: sessions, Policy: domain.DefaultPolicy(), Lockout: domain.DefaultLockout()})
	if err != nil {
		t.Fatal(err)
	}
	authz := identityapp.NewAuthorizer(identitypg.NewAuthorizationRepository(pool), sessions, nil, nil)
	ident := identityDeps{service: svc, authz: authz}
	session, err := svc.LoadSession(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	original, err := authz.ResolveTenantContext(t.Context(), session, tenant, identity.AppBackoffice, "document-context-tx")
	if err != nil {
		t.Fatal(err)
	}
	if !original.Has("document.link") {
		t.Fatal("fixture lacks document.link before revocation")
	}

	adminTx, err := h.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = adminTx.Rollback(t.Context()) }()
	if _, err := adminTx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('document-retention:' || $1::text, 0))`, tenant); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	started := make(chan int32, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result <- db.WithTenantTx(ctx, pool, db.TenantContext{TenantID: tenant, ActorID: actor}, func(ctx context.Context, tx pgx.Tx) error {
			var pid int32
			if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
				return err
			}
			started <- pid
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('document-retention:' || $1::text, 0))`, tenant); err != nil {
				return err
			}
			fresh, err := ident.currentContextTx(ctx, tx, original)
			if err != nil {
				return err
			}
			if fresh.Has("document.link") {
				return errors.New("revoked document.link survived graph wait")
			}
			return nil
		})
	}()
	var waiterPID int32
	select {
	case waiterPID = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("graph waiter did not start")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		var waiting bool
		if err := h.Admin.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE pid=$1 AND wait_event_type='Lock' AND wait_event='advisory')`, waiterPID).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("transaction did not reach the graph wait")
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	if err := adminTx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("transaction context refresh stalled with one pooled connection")
	}

	// Authentication and membership changes must surface as authorization
	// refusals, rather than driver errors or a stale original context.
	checkDenied := func() {
		t.Helper()
		err := db.WithTenantTx(t.Context(), pool, db.TenantContext{TenantID: tenant, ActorID: actor}, func(ctx context.Context, tx pgx.Tx) error {
			_, err := ident.currentContextTx(ctx, tx, original)
			return err
		})
		if !errors.Is(err, identity.ErrPermissionDenied) {
			t.Fatalf("wanted permission denial, got %v", err)
		}
	}
	h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),'infinity'::timestamptz,'[)') WHERE id=$1`, grant)
	h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1`, domain.TokenHash(sessionID))
	checkDenied()
	h.AdminExec(`UPDATE iam.session SET revoked_at=NULL WHERE id_hash=$1`, domain.TokenHash(sessionID))
	h.AdminExec(`UPDATE iam.session SET active_tenant_id=NULL WHERE id_hash=$1`, domain.TokenHash(sessionID))
	checkDenied()
	h.AdminExec(`UPDATE iam.session SET active_tenant_id=$2 WHERE id_hash=$1`, domain.TokenHash(sessionID), tenant)
	h.AdminExec(`UPDATE iam.session SET last_seen_at=clock_timestamp()-interval '31 minutes' WHERE id_hash=$1`, domain.TokenHash(sessionID))
	checkDenied()
	h.AdminExec(`UPDATE iam.session SET last_seen_at=clock_timestamp() WHERE id_hash=$1`, domain.TokenHash(sessionID))
	h.AdminExec(`UPDATE iam.actor SET status='SUSPENDED' WHERE id=$1`, actor)
	checkDenied()
	h.AdminExec(`UPDATE iam.actor SET status='ACTIVE' WHERE id=$1`, actor)
	h.AdminExec(`UPDATE iam.tenant_membership SET membership_status='SUSPENDED' WHERE id=$1`, membership)
	checkDenied()
	h.AdminExec(`UPDATE iam.tenant_membership SET membership_status='ACTIVE' WHERE id=$1`, membership)
	h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	err = db.WithTenantTx(t.Context(), pool, db.TenantContext{TenantID: tenant, ActorID: actor}, func(ctx context.Context, tx pgx.Tx) error {
		fresh, err := ident.currentContextTx(ctx, tx, original)
		if err != nil {
			return err
		}
		if fresh.Has("document.link") {
			return errors.New("naturally expired grant remained active")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Exercise an actual document command, not only the refresher. The request
	// was admitted while the grant existed, then waits behind the graph lock.
	h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),'infinity'::timestamptz,'[)') WHERE id=$1`, grant)
	documents, err := documentapp.New(documentapp.Deps{Pool: pool, Repo: documentpg.New(),
		Store: objectstore.NewMemory(), RefreshContextTx: ident.currentContextTx})
	if err != nil {
		t.Fatal(err)
	}
	aggregateID := uuid.New()
	adminTx, err = h.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = adminTx.Rollback(t.Context()) }()
	if _, err := adminTx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('document-retention:' || $1::text, 0))`, tenant); err != nil {
		t.Fatal(err)
	}
	commandResult := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := documents.PutLegalHold(ctx, original, documentapp.NewLegalHoldInput{
			AggregateType: "SERVICE_REQUEST", AggregateID: &aggregateID, Reason: "post wait authority",
		})
		commandResult <- err
	}()
	// The command cannot finish before the holder commits. Revocation lands
	// while it is waiting and its post-lock scope check must see the new grant.
	select {
	case err := <-commandResult:
		t.Fatalf("hold command passed graph lock before release: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	if err := adminTx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-commandResult:
		if !errors.Is(err, identity.ErrPermissionDenied) {
			t.Fatalf("hold after grant revocation = %v, want permission denial", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("hold command stalled after graph release")
	}
	var holds int
	if err := h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM document.legal_hold
		WHERE tenant_id=$1 AND aggregate_type='SERVICE_REQUEST' AND aggregate_id=$2`, tenant, aggregateID).Scan(&holds); err != nil {
		t.Fatal(err)
	}
	if holds != 0 {
		t.Fatalf("revoked caller created %d legal holds", holds)
	}
}
