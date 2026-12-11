package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// FinancePolicyResolver resolves one activated finance field in the command transaction.
type FinancePolicyResolver struct{}

var _ application.FinancePolicyResolver = FinancePolicyResolver{}

func (FinancePolicyResolver) ResolveFinance(ctx context.Context, in application.FinanceDecisionRequest) (application.FinanceDecision, error) {
	var out application.FinanceDecision
	selector := in.Currency
	switch in.FieldKey {
	case domain.BatchDecisionThreshold:
		if in.Consumer != "batch.submit" && in.Consumer != "batch.decide" {
			return out, application.ErrFinanceConfiguration
		}
	case domain.SettlementCheckerThreshold:
		if in.Consumer != "settlement.approve" || in.PayerID != uuid.Nil {
			return out, application.ErrFinanceConfiguration
		}
	case domain.ReimbursementDuplicateWindowDays:
		if in.Consumer != "reimbursement.create" && in.Consumer != "reimbursement.submit" || in.PayerID != uuid.Nil || in.Currency != "" {
			return out, application.ErrFinanceConfiguration
		}
		selector = ""
	default:
		return out, application.ErrFinanceConfiguration
	}
	if in.Tx == nil || in.TenantID == uuid.Nil {
		return out, application.ErrFinanceConfiguration
	}
	if !((application.FinanceActivationTuple{FieldKey: in.FieldKey, CurrencySelector: selector}).Valid()) ||
		(in.ResourceID == uuid.Nil && in.Consumer != "reimbursement.create") {
		return out, application.ErrFinanceConfiguration
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	snapshot, err := sqlcgen.New(in.Tx).HealthFinancePolicyFinanceRuntimeSnapshot(ctx, sqlcgen.HealthFinancePolicyFinanceRuntimeSnapshotParams{
		TenantID: in.TenantID, FieldKey: string(in.FieldKey), CurrencySelector: selector, PayerID: in.PayerID,
	})
	if err != nil {
		return out, fmt.Errorf("finance policy snapshot: %w", err)
	}
	if snapshot.ActivationID == "" {
		return out, nil
	}
	activation, err := uuid.Parse(snapshot.ActivationID)
	if err != nil || activation == uuid.Nil || snapshot.ValidatorVersion != application.FinanceActivationValidatorVersion {
		return out, application.ErrFinanceConfiguration
	}
	checked, err := uuid.Parse(snapshot.CheckedScheduleID)
	if err != nil || checked == uuid.Nil || !snapshot.PayerValid {
		return out, application.ErrFinanceConfiguration
	}
	revision, err := uuid.Parse(snapshot.ScheduleID)
	if err != nil || revision == uuid.Nil || !application.AdmissionZoneSupported(snapshot.TenantZone) || in.Now.IsZero() || in.Now.UTC().Year() < 1 || in.Now.UTC().Year() > 9999 {
		return out, application.ErrFinanceConfiguration
	}
	day, ok := application.AdmissionCivilDay(in.Now, snapshot.TenantZone)
	if !ok {
		return out, application.ErrFinanceConfiguration
	}
	view, err := loadObservedSchedule(ctx, in.Tx, in.TenantID, revision)
	if err != nil {
		if errors.Is(err, application.ErrNotFound) || errors.Is(err, domain.ErrConfiguration) {
			return out, application.ErrFinanceConfiguration
		}
		return out, fmt.Errorf("finance policy schedule: %w", err)
	}
	if !view.Published {
		return out, application.ErrFinanceConfiguration
	}
	decisions, err := application.Preview(view.Schedule, domain.Context{TenantID: in.TenantID, PayerID: in.PayerID, BusinessDate: day, Currency: selector}, in.FieldKey)
	if err != nil || len(decisions) != 1 || decisions[0].Key != in.FieldKey {
		return out, application.ErrFinanceConfiguration
	}
	field, _ := domain.Lookup(in.FieldKey)
	if decisions[0].Value.Kind != field.Kind {
		return out, application.ErrFinanceConfiguration
	}
	return application.FinanceDecision{Active: true, Consumer: in.Consumer, FieldKey: in.FieldKey, Currency: selector, ResourceID: in.ResourceID,
		Decision: decisions[0], ActivationID: activation, RevisionID: revision, BusinessDate: day, TenantZone: snapshot.TenantZone, PayerID: in.PayerID,
	}, nil
}
