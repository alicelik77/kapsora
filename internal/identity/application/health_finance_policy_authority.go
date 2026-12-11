package application

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

const (
	PermissionHealthFinancePolicyRead    = "health_finance_policy.read"
	PermissionHealthFinancePolicyDraft   = "health_finance_policy.draft"
	PermissionHealthFinancePolicyPublish = "health_finance_policy.publish"
)

// HealthFinancePolicyAuthority rechecks a caller in the policy transaction. The
// caller locks platform.tenant FOR UPDATE and verifies ACTIVE before calling it.
type HealthFinancePolicyAuthority interface {
	CheckTx(context.Context, pgx.Tx, identity.RequestContext, string) error
}
