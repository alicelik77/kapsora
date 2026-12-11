package worker

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	fiscalapp "github.com/celikbros/kapsora/internal/fiscal/application"
	fiscalmock "github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/config"
	workflowapp "github.com/celikbros/kapsora/internal/workflow/application"
)

func newFiscalResponses(cfg config.Config, pool *pgxpool.Pool, documents *documentapp.Service, billing *billingapp.Service) (*fiscalapp.MockResponseService, error) {
	authority := identitypg.NewFiscalActorAuthority(pool)
	refresh := func(ctx context.Context, tx pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		return authority.ResolveResponseActorTx(ctx, tx, rc.TenantID, rc.Principal.ActorID)
	}
	inbox, err := fiscalapp.New(pool, documents, refresh, auditpg.New(), billing)
	if err != nil {
		return nil, err
	}
	// Even with demo off, an existing committed synthetic receipt may be
	// reconciled. The service gate prevents every new send in that state.
	responses, err := fiscalapp.NewMockResponseService(inbox, &fiscalmock.ResponseAdapter{Pool: pool}, authority, func() bool { return cfg.Demo.Enabled }, nil)
	if err != nil {
		return nil, err
	}
	sla, err := fiscalapp.NewMockSLAService(inbox, workflowapp.FiscalDueRepository{}, func() bool { return cfg.Demo.Enabled }, nil)
	if err != nil {
		return nil, err
	}
	responses.AttachMockSLA(sla)
	return responses, nil
}
