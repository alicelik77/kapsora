package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Source proof is restricted clinical data. Callers must not put these fields
// into financial audit details, errors, or API responses.
type BatchEligibilityProofSource struct {
	ClaimID          uuid.UUID
	ClaimVersionNo   int
	ClaimRowVersion  int64
	CaseID           uuid.UUID
	CaseRowVersion   int64
	CaseType         string
	SourceID         uuid.UUID
	SourceType       string
	SourceRowVersion int64
}

type BatchEligibilityProofMember struct {
	InvoiceID         uuid.UUID
	InvoiceRowVersion int64
	InvoiceDate       time.Time
	ExceptionID       *uuid.UUID
	Sources           []BatchEligibilityProofSource
}

type BatchEligibilityProof struct {
	TenantID, BatchID    uuid.UUID
	Consumer             string
	BatchRowVersion      int64
	Decision             BatchEligibilityDecision
	PeriodFrom, PeriodTo time.Time
	Members              []BatchEligibilityProofMember
}

type BatchEligibilityProofResult struct {
	DecisionID uuid.UUID
	ProofHash  string
}

type BatchEligibilityProofRecorder interface {
	RecordBatchEligibility(context.Context, pgx.Tx, BatchEligibilityProof) (BatchEligibilityProofResult, error)
}
