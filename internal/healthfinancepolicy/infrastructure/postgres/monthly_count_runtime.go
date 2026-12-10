package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

type CoupledBatchPolicyResolver struct{ Repository *PublicationRepository }

var _ application.CoupledBatchPolicyResolver = CoupledBatchPolicyResolver{}

func requireMonthlySnapshot(ctx context.Context, tx pgx.Tx) error {
	if tx == nil {
		return application.ErrMonthlyCountConfiguration
	}
	var isolation string
	if err := tx.QueryRow(ctx, "SHOW transaction_isolation").Scan(&isolation); err != nil {
		return err
	}
	if isolation != "repeatable read" && isolation != "serializable" {
		return application.ErrMonthlyCountConfiguration
	}
	return nil
}

func (r CoupledBatchPolicyResolver) ResolveCoupledBatchPolicy(ctx context.Context, in application.CoupledBatchPolicyRequest) (application.CoupledBatchPolicyDecision, error) {
	var out application.CoupledBatchPolicyDecision
	if r.Repository == nil || in.Tx == nil || in.TenantID == uuid.Nil || in.BatchID == uuid.Nil {
		return out, application.ErrMonthlyCountConfiguration
	}
	if err := requireMonthlySnapshot(ctx, in.Tx); err != nil {
		return out, err
	}
	epoch, err := sqlcgen.New(in.Tx).HealthFinancePolicyMonthlyCountCoupledEpoch(ctx, sqlcgen.HealthFinancePolicyMonthlyCountCoupledEpochParams{TenantID: in.TenantID, PayerID: in.PayerID})
	if err != nil {
		return out, err
	}
	out.CapturedZone = epoch.TenantZone
	// sqlc represents the stable SQL timestamp expression as interface{}.
	if timestamp, ok := epoch.CapturedAt.(time.Time); ok {
		out.CapturedAt = timestamp
	} else {
		return out, application.ErrMonthlyCountConfiguration
	}
	if epoch.CountScheduleID.Valid {
		out.CountScheduleID = epoch.CountScheduleID.UUID
	}
	if epoch.MonthlyActivationID.Valid {
		out.MonthlyActivationID = epoch.MonthlyActivationID.UUID
		if !epoch.CountActivationID.Valid || !epoch.EligibilityActivationID.Valid || !epoch.EligibilityPublicationID.Valid || !epoch.EligibilityScheduleID.Valid || !epoch.PayerValid || epoch.MonthlyZone == nil || *epoch.MonthlyZone != epoch.TenantZone {
			return application.CoupledBatchPolicyDecision{}, application.ErrMonthlyCountConfiguration
		}
		if !application.AdmissionZoneSupported(epoch.TenantZone) {
			return application.CoupledBatchPolicyDecision{}, application.ErrMonthlyCountConfiguration
		}
	}
	out.Count, err = (BatchCountPolicyResolver{}).ResolveBatchCounts(ctx, application.BatchCountDecisionRequest{Tx: in.Tx, TenantID: in.TenantID, BatchID: in.BatchID, PayerID: in.PayerID, PeriodFrom: in.PeriodFrom})
	if err != nil {
		return application.CoupledBatchPolicyDecision{}, err
	}
	out.Eligibility, err = r.Repository.ResolveBatchEligibility(ctx, application.BatchEligibilityRequest(in))
	if err != nil {
		return application.CoupledBatchPolicyDecision{}, err
	}
	if out.Count.Active != epoch.CountActivationID.Valid || out.Eligibility.Active != epoch.EligibilityActivationID.Valid {
		return application.CoupledBatchPolicyDecision{}, application.ErrMonthlyCountConfiguration
	}
	if out.Count.Active && (out.Count.ActivationID != epoch.CountActivationID.UUID || out.Count.RevisionID != epoch.CountScheduleID.UUID) {
		return application.CoupledBatchPolicyDecision{}, application.ErrMonthlyCountConfiguration
	}
	if out.Eligibility.Active && (out.Eligibility.ActivationID != epoch.EligibilityActivationID.UUID || out.Eligibility.PublicationID != epoch.EligibilityPublicationID.UUID || out.Eligibility.ScheduleID != epoch.EligibilityScheduleID.UUID) {
		return application.CoupledBatchPolicyDecision{}, application.ErrMonthlyCountConfiguration
	}
	if out.MonthlyActivationID != uuid.Nil && (!out.Count.Active || !out.Eligibility.Active) {
		return application.CoupledBatchPolicyDecision{}, application.ErrMonthlyCountConfiguration
	}
	return out, nil
}

type MonthlyCountResolver struct{}

var _ application.MonthlyCountResolver = MonthlyCountResolver{}

type monthlyMember struct {
	ID                  uuid.UUID
	Version             int64
	BasisDate           string
	Status              string
	ProviderID, PayerID uuid.UUID
	Domain, Currency    string
	Known               bool
	Class               string
	Lineage             []byte
}

func monthlyMemberFacts(ctx context.Context, tx pgx.Tx, in application.MonthlyCountDecisionRequest, v application.MonthlyCountException) ([]monthlyMember, error) {
	rows, err := sqlcgen.New(tx).HealthFinancePolicyMonthlyMemberFacts(ctx, sqlcgen.HealthFinancePolicyMonthlyMemberFactsParams{
		TenantID: in.TenantID, InvoiceIds: in.MemberIDs, DateBasis: v.DateBasis,
		TenantZone: in.Coupled.CapturedZone, PopulationGrouping: v.PopulationGrouping,
	})
	if err != nil {
		return nil, err
	}
	out := make([]monthlyMember, 0, len(rows))
	for _, row := range rows {
		m := monthlyMember{ID: row.ID, Version: row.RowVersion, BasisDate: row.BasisDate, Status: row.Status,
			ProviderID: row.ProviderOrganizationID, Domain: row.DomainCode, Currency: row.CurrencyCode,
			Known: row.ClassificationKnown, Class: row.CaseType, Lineage: []byte(row.LineageJson)}
		if row.PayerOrganizationID.Valid {
			m.PayerID = row.PayerOrganizationID.UUID
		}
		out = append(out, m)
	}
	return out, nil
}

func monthlyPopulationCounts(ctx context.Context, tx pgx.Tx, in application.MonthlyCountDecisionRequest, v application.MonthlyCountException, sourceFrom, sourceTo, selectedClass string) (int, error) {
	row, err := sqlcgen.New(tx).HealthFinancePolicyMonthlyPopulationCounts(ctx, sqlcgen.HealthFinancePolicyMonthlyPopulationCountsParams{
		TenantID: in.TenantID, PayerID: uuid.NullUUID{UUID: in.PayerID, Valid: true},
		DomainCode: in.DomainCode, CurrencyCode: in.CurrencyCode, Cohort: v.Cohort, ProviderID: in.ProviderID,
		Statuses: v.Statuses, DateBasis: v.DateBasis, TenantZone: in.Coupled.CapturedZone,
		PopulationGrouping: v.PopulationGrouping, SourceFrom: batchDate(sourceFrom), SourceTo: batchDate(sourceTo),
		SelectedClass: selectedClass,
	})
	if err != nil {
		return 0, err
	}
	if row.UnknownCount > 0 {
		return 0, application.ErrMonthlyCountConfiguration
	}
	// The evaluator uses Go int. This is a representation bound, not a policy ceiling.
	if row.PopulationCount > int64(int(^uint(0)>>1)) {
		return 0, application.ErrMonthlyCountConfiguration
	}
	return int(row.PopulationCount), nil
}

func (MonthlyCountResolver) ResolveMonthlyCount(ctx context.Context, in application.MonthlyCountDecisionRequest) (application.MonthlyCountDecision, error) {
	var out application.MonthlyCountDecision
	v := in.Coupled.Eligibility.MonthlyCountException
	if (in.Coupled.MonthlyActivationID == uuid.Nil && !in.Preview) || v == nil {
		return out, nil
	}
	if in.Tx == nil || in.PayerID == uuid.Nil || !in.Coupled.Count.Active || !in.Coupled.Eligibility.Active || in.Coupled.Eligibility.RuleID == uuid.Nil || len(in.MemberIDs) == 0 || len(in.MemberIDs) > 5000 {
		return out, application.ErrMonthlyCountConfiguration
	}
	if err := requireMonthlySnapshot(ctx, in.Tx); err != nil {
		return out, err
	}
	if err := application.ValidateMonthlyCountException(*v); err != nil {
		return out, application.ErrMonthlyCountConfiguration
	}
	zone, err := time.LoadLocation(in.Coupled.CapturedZone)
	if err != nil {
		return out, application.ErrMonthlyCountConfiguration
	}
	commandDate := in.Coupled.CapturedAt.In(zone).Format(time.DateOnly)
	members, err := monthlyMemberFacts(ctx, in.Tx, in, *v)
	if err != nil {
		return out, err
	}
	if len(members) != len(in.MemberIDs) {
		return out, application.ErrMonthlyCountConfiguration
	}
	memberDates := make([]string, 0, len(members))
	selectedClass := ""
	for _, m := range members {
		if m.ProviderID != in.ProviderID || m.PayerID != in.PayerID || m.Domain != in.DomainCode || m.Currency != in.CurrencyCode {
			return out, application.ErrMonthlyCountConfiguration
		}
		memberDates = append(memberDates, m.BasisDate)
		if v.PopulationGrouping == "HEALTH_CASE_TYPE" {
			if !m.Known || m.Class == "" || selectedClass != "" && selectedClass != m.Class {
				return out, application.ErrMonthlyCountConfiguration
			}
			selectedClass = m.Class
		}
	}
	pre, err := application.EvaluateMonthlyCountException(v, application.MonthlyCountFacts{PeriodFrom: in.PeriodFrom.Format(time.DateOnly), PeriodTo: in.PeriodTo.Format(time.DateOnly), CommandLocalDate: commandDate, MemberDates: memberDates, MemberClass: selectedClass, PopulationCount: len(members), PayerKnown: true, DomainCode: in.DomainCode}, in.Minimum, in.Maximum)
	if err != nil {
		return out, err
	}
	count := 0
	if pre.SourceFrom != "" {
		count, err = monthlyPopulationCounts(ctx, in.Tx, in, *v, pre.SourceFrom, pre.SourceTo, selectedClass)
		if err != nil {
			return out, err
		}
	}
	evaluation, err := application.EvaluateMonthlyCountException(v, application.MonthlyCountFacts{PeriodFrom: in.PeriodFrom.Format(time.DateOnly), PeriodTo: in.PeriodTo.Format(time.DateOnly), CommandLocalDate: commandDate, MemberDates: memberDates, MemberClass: selectedClass, PopulationCount: count, PayerKnown: true, DomainCode: in.DomainCode}, in.Minimum, in.Maximum)
	if err != nil {
		return out, err
	}
	out = application.MonthlyCountDecision{Active: true, Evaluation: evaluation, Definition: v}
	if evaluation.SourceFrom == "" || in.Preview {
		return out, nil
	}
	if in.Coupled.CapturedAt.IsZero() {
		return out, application.ErrMonthlyCountConfiguration
	}
	id, err := recordMonthlyCountDecision(ctx, in, *v, selectedClass, out)
	if err != nil {
		return application.MonthlyCountDecision{}, fmt.Errorf("monthly count proof: %w", err)
	}
	out.DecisionID = id
	return out, nil
}
