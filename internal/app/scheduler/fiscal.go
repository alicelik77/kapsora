package schedulerapp

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	fiscalapp "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/identity"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/scheduler"
	workflowapp "github.com/celikbros/kapsora/internal/workflow/application"
)

func newFiscalSLAJob(cfg config.Config, pool *pgxpool.Pool, logger *slog.Logger) (scheduler.Job, func(), error) {
	noop := func() {}
	cursors, err := httpx.NewCursorCodec(cfg.Session.SigningKey)
	if err != nil {
		return scheduler.Job{}, noop, err
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: pool, Repo: billingpg.New(), Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors, Logger: logger, DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New())})
	if err != nil {
		return scheduler.Job{}, noop, err
	}
	documents, err := newDocuments(cfg, pool, logger, billing)
	if err != nil {
		return scheduler.Job{}, noop, err
	}
	closeDocuments := func() { _ = documents.Close() }
	authority := identitypg.NewFiscalActorAuthority(pool)
	refresh := func(ctx context.Context, tx pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		return authority.ResolveResponseActorTx(ctx, tx, rc.TenantID, rc.Principal.ActorID)
	}
	inbox, err := fiscalapp.New(pool, documents, refresh, auditpg.New(), billing)
	if err != nil {
		closeDocuments()
		return scheduler.Job{}, noop, err
	}
	sla, err := fiscalapp.NewMockSLAService(inbox, workflowapp.FiscalDueRepository{}, func() bool { return cfg.Demo.Enabled }, nil)
	if err != nil {
		closeDocuments()
		return scheduler.Job{}, noop, err
	}
	return scheduler.Job{Code: "fiscal.mock_response_sla", Every: time.Minute, Run: func(ctx context.Context) (scheduler.Metrics, error) {
		checked := 0
		var afterTenant uuid.UUID
		for {
			rows, err := pool.Query(ctx, `SELECT id FROM platform.tenant WHERE status='ACTIVE' AND id>$1 ORDER BY id LIMIT 100`, afterTenant)
			if err != nil {
				return scheduler.Metrics{"examined": checked}, err
			}
			tenants := []uuid.UUID{}
			for rows.Next() {
				var id uuid.UUID
				if err = rows.Scan(&id); err != nil {
					break
				}
				tenants = append(tenants, id)
			}
			rows.Close()
			if err == nil {
				err = rows.Err()
			}
			if err != nil {
				return scheduler.Metrics{"examined": checked}, err
			}
			for _, tenant := range tenants {
				afterTenant = tenant
				var afterMailbox uuid.UUID
				for {
					next, n, e := sla.SweepPending(ctx, tenant, authority, afterMailbox, 100)
					checked += n
					if e != nil {
						return scheduler.Metrics{"examined": checked}, e
					}
					if n < 100 {
						break
					}
					afterMailbox = next
				}
			}
			if len(tenants) < 100 {
				break
			}
		}
		return scheduler.Metrics{"examined": checked}, nil
	}}, closeDocuments, nil
}
