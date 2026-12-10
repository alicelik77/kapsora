package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type CoupledBatchPolicyRequest struct {
	Tx                         pgx.Tx
	TenantID, BatchID, PayerID uuid.UUID
	PeriodFrom, PeriodTo       time.Time
	DomainCode                 string
}
type CoupledBatchPolicyDecision struct {
	Count               BatchCountDecision
	Eligibility         BatchEligibilityDecision
	MonthlyActivationID uuid.UUID
	CapturedZone        string
	CapturedAt          time.Time
	CountScheduleID     uuid.UUID
}
type CoupledBatchPolicyResolver interface {
	ResolveCoupledBatchPolicy(context.Context, CoupledBatchPolicyRequest) (CoupledBatchPolicyDecision, error)
}
type MonthlyCountDecisionRequest struct {
	Tx                                     pgx.Tx
	TenantID, BatchID, ProviderID, PayerID uuid.UUID
	BatchRowVersion                        int64
	DomainCode, CurrencyCode               string
	PeriodFrom, PeriodTo                   time.Time
	MemberIDs                              []uuid.UUID
	Minimum, Maximum                       int
	Coupled                                CoupledBatchPolicyDecision
	Preview                                bool
}
type MonthlyCountDecision struct {
	Active     bool
	Evaluation MonthlyCountEvaluation
	DecisionID uuid.UUID
	Definition *MonthlyCountException
}
type MonthlyCountResolver interface {
	ResolveMonthlyCount(context.Context, MonthlyCountDecisionRequest) (MonthlyCountDecision, error)
}
