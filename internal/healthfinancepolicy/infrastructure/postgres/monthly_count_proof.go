package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func monthlyProofInt32(value int) (int32, error) {
	bounded, ok := policyBoundedInt32(value, 0, 5000)
	if !ok {
		return 0, application.ErrMonthlyCountConfiguration
	}
	return bounded, nil
}

func recordMonthlyCountDecision(ctx context.Context, in application.MonthlyCountDecisionRequest, v application.MonthlyCountException, selectedClass string, decision application.MonthlyCountDecision) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	zone, err := time.LoadLocation(in.Coupled.CapturedZone)
	if err != nil {
		return uuid.Nil, application.ErrMonthlyCountConfiguration
	}
	e := decision.Evaluation
	witnessCount, witnessKind := e.PopulationCount, "COMPLETE"
	if witnessCount >= v.ThresholdExclusive {
		witnessCount, witnessKind = v.ThresholdExclusive, "THRESHOLD"
	}
	threshold, err := monthlyProofInt32(v.ThresholdExclusive)
	if err != nil {
		return uuid.Nil, err
	}
	selectedCount, err := monthlyProofInt32(len(in.MemberIDs))
	if err != nil {
		return uuid.Nil, err
	}
	witnessLimit, err := monthlyProofInt32(witnessCount)
	if err != nil {
		return uuid.Nil, err
	}
	originalMinimum, err := monthlyProofInt32(e.OriginalMinimum)
	if err != nil {
		return uuid.Nil, err
	}
	originalMaximum, err := monthlyProofInt32(e.OriginalMaximum)
	if err != nil {
		return uuid.Nil, err
	}
	effectiveMinimum, err := monthlyProofInt32(e.EffectiveMinimum)
	if err != nil {
		return uuid.Nil, err
	}
	effectiveMaximum, err := monthlyProofInt32(e.EffectiveMaximum)
	if err != nil {
		return uuid.Nil, err
	}
	q := sqlcgen.New(in.Tx)
	var class *string
	if selectedClass != "" {
		class = &selectedClass
	}
	err = q.HealthFinancePolicyMonthlyInsertDecision(ctx, sqlcgen.HealthFinancePolicyMonthlyInsertDecisionParams{
		ID: id, TenantID: in.TenantID, BatchID: in.BatchID, BatchRowVersion: in.BatchRowVersion,
		ActivationID: in.Coupled.MonthlyActivationID, CountActivationID: in.Coupled.Count.ActivationID,
		CountScheduleID: in.Coupled.Count.RevisionID, EligibilityActivationID: in.Coupled.Eligibility.ActivationID,
		EligibilityPublicationID: in.Coupled.Eligibility.PublicationID, EligibilityScheduleID: in.Coupled.Eligibility.ScheduleID,
		EligibilityRuleID: in.Coupled.Eligibility.RuleID, DefinitionVersion: v.DefinitionVersion,
		EvaluatorVersion: application.MonthlyCountEvaluatorVersion, CapturedAt: in.Coupled.CapturedAt,
		TenantZone: in.Coupled.CapturedZone, ProviderID: in.ProviderID, PayerID: in.PayerID,
		DomainCode: in.DomainCode, CurrencyCode: in.CurrencyCode, SourceFrom: batchDate(e.SourceFrom),
		SourceTo: batchDate(e.SourceTo), TargetFrom: batchDate(in.PeriodFrom.Format(time.DateOnly)),
		TargetTo:         batchDate(in.PeriodTo.Format(time.DateOnly)),
		CommandLocalDate: batchDate(in.Coupled.CapturedAt.In(zone).Format(time.DateOnly)),
		DateBasis:        v.DateBasis, Cohort: v.Cohort, PopulationGrouping: v.PopulationGrouping,
		SelectedCaseType: class, Statuses: v.Statuses, CountMode: v.CountMode,
		PopulationTiming: v.PopulationTiming, SourceRelation: v.SourceRelation, MemberMode: v.MemberMode,
		ThresholdExclusive: threshold, Waive: v.Waive, PopulationCount: int64(e.PopulationCount),
		SelectedMemberCount: selectedCount, WitnessCount: witnessLimit, WitnessKind: witnessKind,
		OriginalMinimum: originalMinimum, OriginalMaximum: originalMaximum,
		EffectiveMinimum: effectiveMinimum, EffectiveMaximum: effectiveMaximum,
		Applied: e.Applied, Reason: e.Reason,
	})
	if err != nil {
		return uuid.Nil, err
	}
	members, err := q.HealthFinancePolicyMonthlyInsertMembers(ctx, sqlcgen.HealthFinancePolicyMonthlyInsertMembersParams{
		TenantID: in.TenantID, DecisionID: id, DateBasis: v.DateBasis, TenantZone: in.Coupled.CapturedZone,
		PopulationGrouping: v.PopulationGrouping, InvoiceIds: in.MemberIDs,
	})
	if err != nil {
		return uuid.Nil, err
	}
	if members != int64(len(in.MemberIDs)) {
		return uuid.Nil, application.ErrMonthlyCountConfiguration
	}
	witnesses, err := q.HealthFinancePolicyMonthlyInsertWitness(ctx, sqlcgen.HealthFinancePolicyMonthlyInsertWitnessParams{
		TenantID: in.TenantID, DecisionID: id, DateBasis: v.DateBasis, TenantZone: in.Coupled.CapturedZone,
		PopulationGrouping: v.PopulationGrouping, PayerID: in.PayerID,
		DomainCode: in.DomainCode, CurrencyCode: in.CurrencyCode, Cohort: v.Cohort, ProviderID: in.ProviderID,
		Statuses: v.Statuses, SourceFrom: batchDate(e.SourceFrom), SourceTo: batchDate(e.SourceTo),
		SelectedClass: selectedClass, WitnessLimit: witnessLimit,
	})
	if err != nil {
		return uuid.Nil, err
	}
	if witnesses != int64(witnessCount) {
		return uuid.Nil, fmt.Errorf("monthly witness mismatch: %w", application.ErrMonthlyCountConfiguration)
	}
	sealed, err := q.HealthFinancePolicyMonthlySealDecision(ctx, sqlcgen.HealthFinancePolicyMonthlySealDecisionParams{TenantID: in.TenantID, ID: id})
	if err != nil {
		return uuid.Nil, err
	}
	if sealed != 1 {
		return uuid.Nil, application.ErrMonthlyCountConfiguration
	}
	return id, nil
}
