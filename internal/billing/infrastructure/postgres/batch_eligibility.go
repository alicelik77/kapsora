package billingpg

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func (BatchRepository) PageBatchCandidates(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, batch application.BatchRecord, afterTime *time.Time, afterID *uuid.UUID, limit int) ([]application.BatchCandidate, error) {
	if limit < 1 || limit > 101 {
		return nil, fmt.Errorf("billing: candidate page size %d outside 1..101", limit)
	}
	var pageSize int32
	for range limit {
		pageSize++
	}
	args := sqlcgen.PageBatchEligibilityCandidatesParams{TenantID: tenantID, ProviderID: batch.ProviderOrganizationID,
		PayerID: optUUID(batch.PayerOrganizationID), CurrencyCode: batch.CurrencyCode, DomainCode: batch.DomainCode,
		BatchID: uuid.NullUUID{UUID: batch.ID, Valid: true}, AfterTime: afterTime, PageSize: pageSize}
	if afterID != nil {
		args.AfterID = uuid.NullUUID{UUID: *afterID, Valid: true}
	}
	rows, err := sqlcgen.New(tx).PageBatchEligibilityCandidates(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("billing: page candidate invoices: %w", err)
	}
	out := make([]application.BatchCandidate, 0, len(rows))
	for _, r := range rows {
		c := application.BatchCandidate{InvoiceID: r.ID, RowVersion: r.RowVersion, CreatedAt: r.CreatedAt,
			ProviderOrganizationID: r.ProviderOrganizationID, Status: r.Status, CurrencyCode: r.CurrencyCode,
			DomainCode: r.DomainCode, InvoiceNumber: r.InvoiceNumber, InvoiceDate: dateValue(r.InvoiceDate),
			PayableAmount: r.PayableAmount, LiveBatchID: r.BatchID.UUID}
		c.PayerOrganizationID = uuidPtr(r.PayerOrganizationID)
		out = append(out, c)
	}
	return out, nil
}

// LockBatchCandidates holds invoice share locks until the command commits. The
// sorted one-row statements establish the same order for every batch command.
func (BatchRepository) LockBatchCandidates(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, ids []uuid.UUID) ([]application.BatchCandidate, error) {
	ordered := append([]uuid.UUID(nil), ids...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].String() < ordered[j].String() })
	out := make([]application.BatchCandidate, 0, len(ordered))
	q := sqlcgen.New(tx)
	for _, id := range ordered {
		r, err := q.LockBatchEligibilityInvoice(ctx, sqlcgen.LockBatchEligibilityInvoiceParams{TenantID: tenantID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("billing: lock eligibility invoice: %w", err)
		}
		c := application.BatchCandidate{InvoiceID: r.ID, RowVersion: r.RowVersion, CreatedAt: r.CreatedAt, ProviderOrganizationID: r.ProviderOrganizationID,
			Status: r.Status, CurrencyCode: r.CurrencyCode, DomainCode: r.DomainCode, InvoiceNumber: r.InvoiceNumber,
			InvoiceDate: dateValue(r.InvoiceDate), PayableAmount: r.PayableAmount, LiveBatchID: r.BatchID.UUID}
		c.PayerOrganizationID = uuidPtr(r.PayerOrganizationID)
		out = append(out, c)
	}
	return out, nil
}

// BatchAllocationRefs reads only active financial references. Clinical data
// stays behind the claim and health application ports.
func (BatchRepository) BatchAllocationRefs(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, ids []uuid.UUID, lock bool) ([]application.BatchAllocationRef, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make([]application.BatchAllocationRef, 0)
	q := sqlcgen.New(tx)
	if lock {
		rows, err := q.LockBatchEligibilityAllocationRefsSet(ctx, sqlcgen.LockBatchEligibilityAllocationRefsSetParams{TenantID: tenantID, InvoiceIds: ids})
		if err != nil {
			return nil, fmt.Errorf("billing: lock allocation references: %w", err)
		}
		for _, r := range rows {
			out = append(out, application.BatchAllocationRef{InvoiceID: r.InvoiceID, ClaimID: r.ClaimID, VersionNo: int(r.ClaimVersionNo)})
		}
	} else {
		rows, err := q.ListBatchEligibilityAllocationRefsSet(ctx, sqlcgen.ListBatchEligibilityAllocationRefsSetParams{TenantID: tenantID, InvoiceIds: ids})
		if err != nil {
			return nil, fmt.Errorf("billing: allocation references: %w", err)
		}
		for _, r := range rows {
			out = append(out, application.BatchAllocationRef{InvoiceID: r.InvoiceID, ClaimID: r.ClaimID, VersionNo: int(r.ClaimVersionNo)})
		}
	}
	return out, nil
}
