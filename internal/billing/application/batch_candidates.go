package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

var ErrBatchCandidateCursorStale = errors.New("billing: candidate cursor stale")

type BatchInvoiceCandidateItem struct {
	InvoiceID     uuid.UUID `json:"invoiceId"`
	InvoiceNumber string    `json:"invoiceNumber"`
	InvoiceDate   string    `json:"invoiceDate"`
	DomainCode    string    `json:"domainCode"`
	CurrencyCode  string    `json:"currencyCode"`
	PayableAmount string    `json:"payableAmount"`
	Selected      bool      `json:"selected"`
	Eligible      bool      `json:"eligible"`
	Code          string    `json:"code,omitempty"`
	Reason        string    `json:"reason,omitempty"`
}
type BatchInvoiceCandidatePage struct {
	Items            []BatchInvoiceCandidateItem     `json:"items"`
	NextCursor       string                          `json:"nextCursor,omitempty"`
	BatchETag        string                          `json:"batchETag"`
	EligibilityEpoch policyapp.BatchEligibilityEpoch `json:"eligibilityEpoch"`
}
type batchCandidateCursor struct {
	TenantID, ProviderID, BatchID uuid.UUID
	PayerID                       *uuid.UUID
	DomainCode, CurrencyCode      string
	BatchVersion                  int64
	PageSize                      int
	Epoch                         policyapp.BatchEligibilityEpoch
	AfterTime                     time.Time
	AfterID                       uuid.UUID
}

func (s *Service) ListBatchInvoiceCandidates(ctx context.Context, rc identity.RequestContext, batchID uuid.UUID, cursor string, pageSize int) (BatchInvoiceCandidatePage, error) {
	page := BatchInvoiceCandidatePage{Items: []BatchInvoiceCandidateItem{}}
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.requireBatches(); err != nil {
			return err
		}
		batch, err := s.batches.GetBatch(ctx, tx, rc.TenantID, batchID, billingPermissionReadScope(rc, PermissionRead))
		if err != nil {
			return err
		}
		if err := checkBillingOperationScope(rc, PermissionRead, batch.ProviderOrganizationID); err != nil {
			return err
		}
		if batch.Status != "DRAFT" {
			return ErrBatchFrozen
		}
		repo, ok := s.batches.(BatchEligibilityRepository)
		if !ok {
			return policyapp.ErrBatchEligibilityConfiguration
		}
		payer := uuid.Nil
		if batch.PayerOrganizationID != nil {
			payer = *batch.PayerOrganizationID
		}
		var decision policyapp.BatchEligibilityDecision
		if s.batchEligibilityResolver != nil {
			decision, err = s.batchEligibilityResolver.ResolveBatchEligibility(ctx, policyapp.BatchEligibilityRequest{
				Tx: tx, TenantID: rc.TenantID, BatchID: batch.ID, PayerID: payer,
				PeriodFrom: batch.PeriodFrom, PeriodTo: batch.PeriodTo, DomainCode: batch.DomainCode,
			})
			if err != nil {
				return err
			}
		}
		limit := httpx.ClampLimit(pageSize)
		if s.cursors == nil {
			return httpx.ErrInvalidCursor
		}
		var afterTime *time.Time
		var afterID *uuid.UUID
		if cursor != "" {
			if s.cursors == nil {
				return httpx.ErrInvalidCursor
			}
			raw, err := s.cursors.DecodeBound(cursor)
			if err != nil {
				return err
			}
			var previous batchCandidateCursor
			if json.Unmarshal(raw, &previous) != nil {
				return httpx.ErrInvalidCursor
			}
			if previous.TenantID != rc.TenantID || previous.ProviderID != batch.ProviderOrganizationID || previous.BatchID != batch.ID || previous.PageSize != limit ||
				!sameEpochID(previous.PayerID, batch.PayerOrganizationID) || previous.DomainCode != batch.DomainCode || previous.CurrencyCode != batch.CurrencyCode {
				return ErrBatchCandidateCursorStale
			}
			if previous.BatchVersion != batch.RowVersion || !batchEpochEqual(previous.Epoch, decision.Epoch) {
				return ErrBatchCandidateCursorStale
			}
			if previous.AfterID == uuid.Nil || previous.AfterTime.IsZero() {
				return httpx.ErrInvalidCursor
			}
			afterTime = &previous.AfterTime
			afterID = &previous.AfterID
		}
		candidates, err := repo.PageBatchCandidates(ctx, tx, rc.TenantID, batch, afterTime, afterID, limit+1)
		if err != nil {
			return err
		}
		more := len(candidates) > limit
		if more {
			candidates = candidates[:limit]
		}
		members, err := s.batches.ListBatchInvoices(ctx, tx, rc.TenantID, batch.ID)
		if err != nil {
			return err
		}
		selected := map[uuid.UUID]bool{}
		for _, member := range members {
			selected[member.InvoiceID] = true
		}
		groupClass := map[uuid.UUID]string{}
		groupKnown := map[uuid.UUID]bool{}
		groupMixed := map[uuid.UUID]bool{}
		if decision.Active && decision.Grouping == "HEALTH_CASE_TYPE" && batch.DomainCode == "HEALTH" {
			if s.batchGrouping == nil {
				return policyapp.ErrBatchEligibilityConfiguration
			}
			ids := make([]uuid.UUID, 0, len(candidates)+len(members))
			seen := map[uuid.UUID]bool{}
			for _, m := range members {
				if !seen[m.InvoiceID] {
					ids = append(ids, m.InvoiceID)
					seen[m.InvoiceID] = true
				}
			}
			for _, c := range candidates {
				if !seen[c.InvoiceID] {
					ids = append(ids, c.InvoiceID)
					seen[c.InvoiceID] = true
				}
			}
			refs, err := repo.BatchAllocationRefs(ctx, tx, rc.TenantID, ids, false)
			if err != nil {
				return err
			}
			claimRefs := make([]BatchGroupingClaimRef, 0, len(refs))
			for _, ref := range refs {
				claimRefs = append(claimRefs, BatchGroupingClaimRef{ClaimID: ref.ClaimID, VersionNo: ref.VersionNo})
			}
			claims, err := s.batchGrouping.ResolveBatchGrouping(ctx, tx, rc.TenantID, batch.ProviderOrganizationID, claimRefs, false)
			if err != nil {
				return err
			}
			byClaim := map[BatchGroupingClaimRef]BatchGroupingClaim{}
			for _, c := range claims {
				byClaim[BatchGroupingClaimRef{ClaimID: c.ClaimID, VersionNo: c.VersionNo}] = c
			}
			counts := map[uuid.UUID]int{}
			groupKnown = map[uuid.UUID]bool{}
			for _, id := range ids {
				groupKnown[id] = true
			}
			for _, ref := range refs {
				counts[ref.InvoiceID]++
				c, ok := byClaim[BatchGroupingClaimRef{ClaimID: ref.ClaimID, VersionNo: ref.VersionNo}]
				if !ok || c.Status != "KNOWN" {
					groupKnown[ref.InvoiceID] = false
					continue
				}
				if groupClass[ref.InvoiceID] != "" && groupClass[ref.InvoiceID] != c.CaseType {
					groupMixed[ref.InvoiceID] = true
				}
				groupClass[ref.InvoiceID] = c.CaseType
			}
			for _, id := range ids {
				if counts[id] == 0 {
					groupKnown[id] = false
				}
			}
		}
		var savedClass string
		savedMixed := false
		savedUnsupported := false
		for _, m := range members {
			if groupMixed[m.InvoiceID] {
				savedMixed = true
			}
			if !groupKnown[m.InvoiceID] && decision.Active && decision.Grouping == "HEALTH_CASE_TYPE" && batch.DomainCode == "HEALTH" {
				savedUnsupported = true
				continue
			}
			class := groupClass[m.InvoiceID]
			if class == "" {
				continue
			}
			if savedClass != "" && savedClass != class {
				savedMixed = true
			}
			savedClass = class
		}
		for _, c := range candidates {
			item := BatchInvoiceCandidateItem{InvoiceID: c.InvoiceID, InvoiceNumber: c.InvoiceNumber, InvoiceDate: c.InvoiceDate.Format(time.DateOnly),
				DomainCode: c.DomainCode, CurrencyCode: c.CurrencyCode, PayableAmount: c.PayableAmount, Selected: selected[c.InvoiceID], Eligible: true}
			if decision.Active {
				evaluation := policyapp.EvaluateBatchEligibility(decision, batch.PeriodFrom.Format(time.DateOnly), batch.PeriodTo.Format(time.DateOnly), item.InvoiceDate, groupClass[c.InvoiceID], groupKnown[c.InvoiceID])
				item.Eligible = evaluation.Eligible
				item.Code = evaluation.Code
				if item.Eligible && groupMixed[c.InvoiceID] {
					item.Eligible = false
					item.Code = "BATCH_GROUPING_MIXED"
				}
				if item.Eligible && decision.Grouping == "HEALTH_CASE_TYPE" && batch.DomainCode == "HEALTH" && (savedMixed || savedUnsupported || (savedClass != "" && savedClass != groupClass[c.InvoiceID])) {
					item.Eligible = false
					if savedUnsupported {
						item.Code = "BATCH_GROUPING_UNSUPPORTED"
					} else {
						item.Code = "BATCH_GROUPING_MIXED"
					}
				}
				item.Reason = candidateReason(item.Code)
			}
			page.Items = append(page.Items, item)
		}
		page.EligibilityEpoch = decision.Epoch
		page.BatchETag = fmt.Sprintf("\"%d\"", batch.RowVersion)
		if more && len(candidates) > 0 {
			last := candidates[len(candidates)-1]
			payload, _ := json.Marshal(batchCandidateCursor{TenantID: rc.TenantID, ProviderID: batch.ProviderOrganizationID, BatchID: batch.ID,
				PayerID: batch.PayerOrganizationID, DomainCode: batch.DomainCode, CurrencyCode: batch.CurrencyCode,
				BatchVersion: batch.RowVersion, PageSize: limit, Epoch: decision.Epoch, AfterTime: last.CreatedAt, AfterID: last.InvoiceID})
			page.NextCursor = s.cursors.EncodeBound(payload)
		}
		return nil
	})
	return page, err
}

func batchEpochEqual(a, b policyapp.BatchEligibilityEpoch) bool {
	if a.Active != b.Active {
		return false
	}
	return sameEpochID(a.ActivationID, b.ActivationID) && sameEpochID(a.PublicationID, b.PublicationID) && sameEpochID(a.ScheduleID, b.ScheduleID)
}
func sameEpochID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func candidateReason(code string) string {
	switch code {
	case "BATCH_PERIOD_INELIGIBLE":
		return "Fatura tarihi icmal dönemine veya tanımlı taşma aralığına uymuyor."
	case "BATCH_GROUPING_UNSUPPORTED":
		return "Faturanın grup uygunluğu doğrulanamadı."
	case "BATCH_GROUPING_MIXED":
		return "Fatura kayıtlı icmal seçimiyle aynı gruba uymuyor."
	default:
		return ""
	}
}
