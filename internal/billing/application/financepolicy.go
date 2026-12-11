package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policydomain "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

func (s *Service) financeDecision(ctx context.Context, tx pgx.Tx, tenant, resource, payer uuid.UUID,
	key policydomain.Key, consumer, currency string, now time.Time,
) (policyapp.FinanceDecision, error) {
	if s.financePolicyResolver == nil {
		return policyapp.FinanceDecision{}, nil
	}
	return s.financePolicyResolver.ResolveFinance(ctx, policyapp.FinanceDecisionRequest{
		Tx: tx, TenantID: tenant, ResourceID: resource, PayerID: payer,
		FieldKey: key, Consumer: consumer, Currency: currency, Now: now,
	})
}

// mergeFinanceAudit records the selected field's authority and revision in the
// successful command's existing audit event.
func mergeFinanceAudit(detail map[string]any, d policyapp.FinanceDecision) {
	for key, value := range d.AuditDetail() {
		detail[key] = value
	}
}
