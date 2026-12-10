package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

var _ application.BatchEligibilityResolver = (*PublicationRepository)(nil)

// The epoch is captured in one statement, including a head that exists before
// activation. Later reads use only the selected immutable schedule ID.
func (r *PublicationRepository) ResolveBatchEligibility(ctx context.Context, req application.BatchEligibilityRequest) (application.BatchEligibilityDecision, error) {
	var out application.BatchEligibilityDecision
	if req.Tx == nil || req.TenantID == uuid.Nil || req.BatchID == uuid.Nil {
		return out, application.ErrBatchEligibilityConfiguration
	}
	row, err := sqlcgen.New(req.Tx).HealthFinancePolicyBatchEligibilityRuntimeEpoch(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityRuntimeEpochParams{TenantID: req.TenantID, PayerID: nullID(req.PayerID)})
	if err != nil {
		return out, err
	}
	if row.ActivationID.Valid {
		out.Epoch.Active = true
		out.Epoch.ActivationID = &row.ActivationID.UUID
		out.Active = true
		out.ActivationID = row.ActivationID.UUID
	}
	if row.PublicationID.Valid {
		out.Epoch.PublicationID = &row.PublicationID.UUID
		out.PublicationID = row.PublicationID.UUID
	}
	if row.ScheduleID.Valid {
		out.Epoch.ScheduleID = &row.ScheduleID.UUID
		out.ScheduleID = row.ScheduleID.UUID
	}
	if !out.Active {
		return out, nil
	}
	if !row.PublicationID.Valid || !row.ScheduleID.Valid || !row.PayerCurrent {
		return application.BatchEligibilityDecision{}, application.ErrBatchEligibilityConfiguration
	}
	day := req.PeriodFrom.Format("2006-01-02")
	end := req.PeriodTo.Format("2006-01-02")
	if !application.BatchCivilDate(day) || !application.BatchCivilDate(end) || day > end {
		return application.BatchEligibilityDecision{}, application.ErrBatchEligibilityConfiguration
	}
	if !application.ValidBatchEligibilityDomain(req.DomainCode) {
		return application.BatchEligibilityDecision{}, application.ErrBatchEligibilityConfiguration
	}
	rules, err := loadBatchEligibilityRules(ctx, req.Tx, req.TenantID, row.ScheduleID.UUID)
	if err != nil {
		return application.BatchEligibilityDecision{}, err
	}
	selected, origin, err := application.SelectBatchEligibilityRule(rules, req.PayerID, day)
	if err != nil {
		return application.BatchEligibilityDecision{}, err
	}
	out.RuleID = selected.RuleID
	out.BusinessDate = day
	out.Origin = origin
	out.Grouping = selected.Grouping
	out.CarryOvers = selected.CarryOvers
	out.MonthlyCountException = selected.MonthlyCountException
	if req.DomainCode != "HEALTH" && out.Grouping == application.BatchGroupingHealthCaseType {
		out.Grouping = application.BatchGroupingNone
	}
	return out, nil
}

func loadBatchEligibilityRules(ctx context.Context, tx pgx.Tx, tenant, schedule uuid.UUID) ([]application.BatchEligibilityRule, error) {
	q := sqlcgen.New(tx)
	core, err := q.HealthFinancePolicyBatchEligibilityLoadScheduleCore(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityLoadScheduleCoreParams{TenantID: tenant, ID: schedule})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrBatchEligibilityConfiguration
	}
	if err != nil {
		return nil, err
	}
	if !core.Sealed || core.RuleCount < 0 || core.RuleCount > 100 || core.SchemaVersion < 1 || core.SchemaVersion > 2 {
		return nil, application.ErrBatchEligibilityConfiguration
	}
	rows, err := q.HealthFinancePolicyBatchEligibilityLoadRules(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityLoadRulesParams{TenantID: tenant, ScheduleID: schedule})
	if err != nil {
		return nil, err
	}
	if len(rows) != int(core.RuleCount) {
		return nil, application.ErrBatchEligibilityConfiguration
	}
	rules := make([]application.BatchEligibilityRule, 0, len(rows))
	for _, row := range rows {
		rule := application.BatchEligibilityRule{RuleID: row.ID, EffectiveFrom: row.EffectiveFrom, Grouping: row.Grouping, CarryOvers: []application.BatchCarryOver{}}
		if row.PayerID.Valid {
			rule.PayerID = &row.PayerID.UUID
		}
		if row.EffectiveTo != "" {
			rule.EffectiveTo = &row.EffectiveTo
		}
		children, e := q.HealthFinancePolicyBatchEligibilityLoadExceptions(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityLoadExceptionsParams{TenantID: tenant, RuleID: row.ID})
		if e != nil {
			return nil, e
		}
		if len(children) != int(row.ExceptionCount) {
			return nil, application.ErrBatchEligibilityConfiguration
		}
		for _, x := range children {
			rule.CarryOvers = append(rule.CarryOvers, application.BatchCarryOver{ExceptionID: x.ID, SourceFrom: x.SourceFrom, SourceTo: x.SourceTo, TargetFrom: x.TargetFrom, TargetTo: x.TargetTo})
		}
		rules = append(rules, rule)
	}
	monthlyRows, err := q.HealthFinancePolicyMonthlyCountLoadExceptions(ctx, sqlcgen.HealthFinancePolicyMonthlyCountLoadExceptionsParams{TenantID: tenant, ScheduleID: schedule})
	if err != nil {
		return nil, err
	}
	if core.SchemaVersion == 1 && len(monthlyRows) != 0 {
		return nil, application.ErrBatchEligibilityConfiguration
	}
	byID := make(map[uuid.UUID]int, len(rules))
	for i := range rules {
		byID[rules[i].RuleID] = i
	}
	for _, row := range monthlyRows {
		i, ok := byID[row.RuleID]
		if !ok || rules[i].MonthlyCountException != nil {
			return nil, application.ErrBatchEligibilityConfiguration
		}
		v := application.MonthlyCountException{DefinitionVersion: row.DefinitionVersion, DateBasis: row.DateBasis,
			Cohort: row.Cohort, PopulationGrouping: row.PopulationGrouping, Statuses: row.Statuses,
			CountMode: row.CountMode, PopulationTiming: row.PopulationTiming, SourceRelation: row.SourceRelation,
			MemberMode: row.MemberMode, ThresholdExclusive: int(row.ThresholdExclusive), Waive: row.Waive}
		if application.ValidateMonthlyCountException(v) != nil {
			return nil, application.ErrBatchEligibilityConfiguration
		}
		rules[i].MonthlyCountException = &v
	}
	if err = application.ValidateBatchEligibilityRules(rules); err != nil {
		return nil, fmt.Errorf("%w: %s", application.ErrBatchEligibilityConfiguration, err.Error())
	}
	return rules, nil
}
