package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/settings"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// A factual preview is tenant-wide policy administration. An organization-scoped
// caller cannot inspect an all-provider aggregate, even if accidentally granted
// the policy-read capability. The response contains only aggregate facts.
func (r *PublicationRepository) PreviewMonthlyCount(ctx context.Context, rc identity.RequestContext, batchID uuid.UUID) (application.MonthlyCountFactualPreview, error) {
	var out application.MonthlyCountFactualPreview
	if r == nil || r.Pool == nil || rc.TenantID == uuid.Nil || rc.MembershipID == uuid.Nil {
		return out, application.ErrInvalid
	}
	for _, scope := range rc.Scopes {
		if scope.Type == "ORGANIZATION" {
			return out, identity.ErrPermissionDenied
		}
	}
	err := db.WithTenantTxOptions(ctx, r.Pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID},
		pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(ctx context.Context, tx pgx.Tx) error {
			status, e := sqlcgen.New(tx).HealthFinancePolicyLockParent(ctx, rc.TenantID)
			if e != nil || status != "ACTIVE" {
				return identity.ErrPermissionDenied
			}
			if e = r.Authority.CheckTx(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
				return e
			}
			q := sqlcgen.New(tx)
			batch, e := q.HealthFinancePolicyMonthlyPreviewBatch(ctx, sqlcgen.HealthFinancePolicyMonthlyPreviewBatchParams{TenantID: rc.TenantID, ID: batchID})
			if errors.Is(e, pgx.ErrNoRows) {
				return application.ErrNotFound
			}
			if e != nil {
				return e
			}
			if batch.Status != "DRAFT" || !batch.PeriodFrom.Valid || !batch.PeriodTo.Valid {
				return application.ErrInvalid
			}
			ids, e := q.HealthFinancePolicyMonthlyPreviewBatchMembers(ctx, sqlcgen.HealthFinancePolicyMonthlyPreviewBatchMembersParams{TenantID: rc.TenantID, BatchID: batchID})
			if e != nil {
				return e
			}
			if len(ids) > 5000 {
				return application.ErrMonthlyCountConfiguration
			}
			payerID := uuid.Nil
			if batch.PayerOrganizationID.Valid {
				payerID = batch.PayerOrganizationID.UUID
			}
			coupled, e := (CoupledBatchPolicyResolver{Repository: r}).ResolveCoupledBatchPolicy(ctx, application.CoupledBatchPolicyRequest{
				Tx: tx, TenantID: rc.TenantID, BatchID: batchID, PayerID: payerID, PeriodFrom: batch.PeriodFrom.Time, PeriodTo: batch.PeriodTo.Time, DomainCode: batch.DomainCode})
			if e != nil {
				return e
			}
			var minimum, maximum int
			if coupled.Count.Active {
				minimum, maximum = coupled.Count.Minimum, coupled.Count.Maximum
			} else {
				values, e := settings.Load(ctx, tx, rc.TenantID)
				if e != nil {
					return e
				}
				minimum, maximum = values.BatchMinInvoices, values.BatchMaxInvoices
			}
			decision, e := (MonthlyCountResolver{}).ResolveMonthlyCount(ctx, application.MonthlyCountDecisionRequest{
				Tx: tx, TenantID: rc.TenantID, BatchID: batchID, ProviderID: batch.ProviderOrganizationID, PayerID: payerID, BatchRowVersion: batch.RowVersion,
				DomainCode: batch.DomainCode, CurrencyCode: batch.CurrencyCode, PeriodFrom: batch.PeriodFrom.Time, PeriodTo: batch.PeriodTo.Time, MemberIDs: ids,
				Minimum: minimum, Maximum: maximum, Coupled: coupled, Preview: true})
			if e != nil {
				return e
			}
			if !decision.Active {
				out.MonthlyCountEvaluation = application.MonthlyCountEvaluation{Reason: "not_configured", OriginalMinimum: minimum, OriginalMaximum: maximum, EffectiveMinimum: minimum, EffectiveMaximum: maximum}
			} else {
				out.MonthlyCountEvaluation = decision.Evaluation
				out.Definition = decision.Definition
				out.PopulationKnown = decision.Evaluation.SourceFrom != ""
			}
			return r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead)
		})
	return out, err
}
