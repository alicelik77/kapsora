package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

var (
	ErrBatchPeriodIneligible    = errors.New("billing: invoice outside active batch period")
	ErrBatchGroupingMixed       = errors.New("billing: incompatible health grouping")
	ErrBatchGroupingUnsupported = errors.New("billing: health grouping source unsupported")
)

type BatchEligibilityError struct {
	Code          string
	InvoiceID     uuid.UUID
	InvoiceNumber string
}

func (e *BatchEligibilityError) Error() string { return "billing: batch eligibility denied: " + e.Code }
func (e *BatchEligibilityError) Is(target error) bool {
	switch e.Code {
	case "BATCH_PERIOD_INELIGIBLE":
		return target == ErrBatchPeriodIneligible
	case "BATCH_GROUPING_MIXED":
		return target == ErrBatchGroupingMixed
	case "BATCH_GROUPING_UNSUPPORTED":
		return target == ErrBatchGroupingUnsupported
	}
	return false
}

type BatchGroupingClaimRef struct {
	ClaimID   uuid.UUID
	VersionNo int
}
type BatchGroupingClaim struct {
	ClaimID          uuid.UUID
	VersionNo        int
	ClaimRowVersion  int64
	CaseID           uuid.UUID
	CaseRowVersion   int64
	CaseType, Status string
	SourceID         uuid.UUID
	SourceType       string
	SourceRowVersion int64
}

type BatchGroupingPort interface {
	ResolveBatchGrouping(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, []BatchGroupingClaimRef, bool) ([]BatchGroupingClaim, error)
}

type BatchAllocationRef struct {
	InvoiceID, ClaimID uuid.UUID
	VersionNo          int
}

type BatchEligibilityRepository interface {
	LockBatchCandidates(context.Context, pgx.Tx, uuid.UUID, []uuid.UUID) ([]BatchCandidate, error)
	BatchAllocationRefs(context.Context, pgx.Tx, uuid.UUID, []uuid.UUID, bool) ([]BatchAllocationRef, error)
	PageBatchCandidates(context.Context, pgx.Tx, uuid.UUID, BatchRecord, *time.Time, *uuid.UUID, int) ([]BatchCandidate, error)
}

func (s *Service) batchEligibility(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, batch BatchRecord, candidates []BatchCandidate, consumer string, supplied ...policyapp.BatchEligibilityDecision) (map[string]any, error) {
	if s.batchEligibilityResolver == nil {
		return nil, nil
	}
	payer := uuid.Nil
	if batch.PayerOrganizationID != nil {
		payer = *batch.PayerOrganizationID
	}
	var decision policyapp.BatchEligibilityDecision
	var err error
	if len(supplied) > 0 {
		decision = supplied[0]
	} else {
		decision, err = s.batchEligibilityResolver.ResolveBatchEligibility(ctx, policyapp.BatchEligibilityRequest{
			Tx: tx, TenantID: tenantID, BatchID: batch.ID, PayerID: payer,
			PeriodFrom: batch.PeriodFrom, PeriodTo: batch.PeriodTo, DomainCode: batch.DomainCode,
		})
	}
	if err != nil || !decision.Active {
		return nil, err
	}
	if s.batchEligibilityRecorder == nil {
		return nil, policyapp.ErrBatchEligibilityConfiguration
	}
	repo, ok := s.batches.(BatchEligibilityRepository)
	if !ok {
		return nil, policyapp.ErrBatchEligibilityConfiguration
	}
	ids := make([]uuid.UUID, 0, len(candidates))
	for _, candidate := range candidates {
		ids = append(ids, candidate.InvoiceID)
	}
	if consumer != "batch.candidates" {
		locked, err := repo.LockBatchCandidates(ctx, tx, tenantID, ids)
		if err != nil {
			return nil, err
		}
		byID := make(map[uuid.UUID]BatchCandidate, len(locked))
		for _, c := range locked {
			byID[c.InvoiceID] = c
		}
		for i, old := range candidates {
			c, found := byID[old.InvoiceID]
			if !found {
				return nil, &MixedBatchError{Field: "invoiceId", InvoiceID: old.InvoiceID}
			}
			if c.ProviderOrganizationID != batch.ProviderOrganizationID {
				return nil, &MixedBatchError{Field: "invoiceId", InvoiceID: old.InvoiceID}
			}
			if err := checkBatchFit(batch, c); err != nil {
				return nil, err
			}
			if c.LiveBatchID != uuid.Nil && c.LiveBatchID != batch.ID {
				return nil, &InvoiceBatchedError{InvoiceID: c.InvoiceID, InvoiceNumber: c.InvoiceNumber, LiveBatchID: c.LiveBatchID}
			}
			candidates[i] = c
		}
	}
	var refs []BatchAllocationRef
	if batch.DomainCode == "HEALTH" && decision.Grouping == "HEALTH_CASE_TYPE" {
		if s.batchGrouping == nil {
			return nil, policyapp.ErrBatchEligibilityConfiguration
		}
		refs, err = repo.BatchAllocationRefs(ctx, tx, tenantID, ids, consumer != "batch.candidates")
		if err != nil {
			return nil, err
		}
	}
	byInvoice := make(map[uuid.UUID][]BatchAllocationRef, len(candidates))
	claimRefs := make([]BatchGroupingClaimRef, 0, len(refs))
	seen := map[BatchGroupingClaimRef]bool{}
	for _, ref := range refs {
		byInvoice[ref.InvoiceID] = append(byInvoice[ref.InvoiceID], ref)
		key := BatchGroupingClaimRef{ClaimID: ref.ClaimID, VersionNo: ref.VersionNo}
		if !seen[key] {
			seen[key] = true
			claimRefs = append(claimRefs, key)
		}
	}
	claims := map[BatchGroupingClaimRef]BatchGroupingClaim{}
	if len(claimRefs) > 0 {
		resolved, err := s.batchGrouping.ResolveBatchGrouping(ctx, tx, tenantID, batch.ProviderOrganizationID, claimRefs, consumer != "batch.candidates")
		if err != nil {
			return nil, err
		}
		for _, claim := range resolved {
			claims[BatchGroupingClaimRef{ClaimID: claim.ClaimID, VersionNo: claim.VersionNo}] = claim
		}
	}
	proof := policyapp.BatchEligibilityProof{TenantID: tenantID, BatchID: batch.ID, Consumer: consumer,
		BatchRowVersion: batch.RowVersion, Decision: decision, PeriodFrom: batch.PeriodFrom, PeriodTo: batch.PeriodTo,
		Members: make([]policyapp.BatchEligibilityProofMember, 0, len(candidates))}
	var commonClass string
	for _, candidate := range candidates {
		member := policyapp.BatchEligibilityProofMember{InvoiceID: candidate.InvoiceID, InvoiceRowVersion: candidate.RowVersion,
			InvoiceDate: candidate.InvoiceDate}
		known, class := true, ""
		mixedWithin := false
		if batch.DomainCode == "HEALTH" && decision.Grouping == "HEALTH_CASE_TYPE" {
			allocations := byInvoice[candidate.InvoiceID]
			known = len(allocations) > 0
			for _, allocation := range allocations {
				claim, found := claims[BatchGroupingClaimRef{ClaimID: allocation.ClaimID, VersionNo: allocation.VersionNo}]
				if !found || claim.Status != "KNOWN" {
					known = false
					continue
				}
				if class != "" && class != claim.CaseType {
					mixedWithin = true
				}
				class = claim.CaseType
				member.Sources = append(member.Sources, policyapp.BatchEligibilityProofSource{
					ClaimID: claim.ClaimID, ClaimVersionNo: claim.VersionNo, ClaimRowVersion: claim.ClaimRowVersion,
					CaseID: claim.CaseID, CaseRowVersion: claim.CaseRowVersion, CaseType: claim.CaseType,
					SourceID: claim.SourceID, SourceType: claim.SourceType, SourceRowVersion: claim.SourceRowVersion,
				})
			}
			if known && commonClass != "" && commonClass != class {
				return nil, &BatchEligibilityError{Code: "BATCH_GROUPING_MIXED", InvoiceID: candidate.InvoiceID, InvoiceNumber: candidate.InvoiceNumber}
			}
			if known {
				commonClass = class
			}
		}
		evaluation := policyapp.EvaluateBatchEligibility(decision, batch.PeriodFrom.Format(time.DateOnly), batch.PeriodTo.Format(time.DateOnly), candidate.InvoiceDate.Format(time.DateOnly), class, known)
		if !evaluation.Eligible {
			return nil, &BatchEligibilityError{Code: evaluation.Code, InvoiceID: candidate.InvoiceID, InvoiceNumber: candidate.InvoiceNumber}
		}
		if mixedWithin {
			return nil, &BatchEligibilityError{Code: "BATCH_GROUPING_MIXED", InvoiceID: candidate.InvoiceID, InvoiceNumber: candidate.InvoiceNumber}
		}
		if evaluation.MatchedExceptionID != uuid.Nil {
			match := evaluation.MatchedExceptionID
			member.ExceptionID = &match
		}
		proof.Members = append(proof.Members, member)
	}
	result, err := s.batchEligibilityRecorder.RecordBatchEligibility(ctx, tx, proof)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"policy_decision_batch_eligibility_activation_id":  decision.ActivationID,
		"policy_decision_batch_eligibility_publication_id": decision.PublicationID,
		"policy_decision_batch_eligibility_schedule_id":    decision.ScheduleID,
		"policy_decision_batch_eligibility_rule_id":        decision.RuleID,
		"policy_decision_batch_eligibility_origin":         decision.Origin,
		"policy_decision_batch_eligibility_grouping":       decision.Grouping,
		"policy_decision_batch_eligibility_period_start":   batch.PeriodFrom.Format(time.DateOnly),
		"policy_decision_batch_eligibility_outcome":        "COMPATIBLE",
		"policy_decision_batch_eligibility_decision_id":    result.DecisionID,
		"policy_decision_batch_eligibility_proof_hash":     result.ProofHash,
		"policy_decision_batch_eligibility_member_count":   len(candidates),
	}, nil
}
