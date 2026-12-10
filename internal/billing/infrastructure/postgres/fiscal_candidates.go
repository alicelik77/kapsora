package billingpg

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/billing/application"
)

// ListFiscalCandidates derives both multiplicity and a keyset page from one
// statement snapshot. The invoice.read provider predicate is applied in the
// base relation before either result can observe a row.
func (Repository) ListFiscalCandidates(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, scope application.Scope, q application.FiscalCandidateQuery, after *application.FiscalCandidatePosition, pageSize int) ([]application.FiscalCandidate, int, error) {
	var afterAt *time.Time
	var afterID *uuid.UUID
	if after != nil {
		afterAt = &after.CreatedAt
		afterID = &after.ID
	}
	rows, err := tx.Query(ctx, `WITH eligible AS (
 SELECT i.id,i.row_version,i.invoice_number,i.invoice_date,i.currency_code,i.payable_amount,i.created_at
 FROM billing.invoice i
 WHERE i.tenant_id=$1 AND i.provider_organization_id=$2
   AND i.source='MANUAL' AND i.status='DRAFT'
   AND i.currency_code=$4 AND i.payable_amount=$3::numeric
   AND (cardinality($7::uuid[])=0 OR i.provider_organization_id=ANY($7::uuid[]))
), multiplicity AS (
 SELECT count(*)::int AS n FROM (SELECT 1 FROM eligible LIMIT 2) probe
), page AS (
 SELECT e.id,e.row_version,e.invoice_number,e.invoice_date::text AS invoice_date,
        e.currency_code,trim_scale(e.payable_amount)::text AS payable_amount,e.created_at,
        e.invoice_number=$5 AS number_matches,e.invoice_date=$6::date AS date_matches,
        coalesce(e.id=$8::uuid,false) AS already_linked
 FROM eligible e
 WHERE $9::timestamptz IS NULL OR (e.created_at,e.id)<($9::timestamptz,$10::uuid)
 ORDER BY e.created_at DESC,e.id DESC LIMIT $11
)
SELECT m.n,p.id,p.row_version,p.invoice_number,p.invoice_date,p.currency_code,p.payable_amount,p.created_at,p.number_matches,p.date_matches,p.already_linked
FROM multiplicity m LEFT JOIN page p ON true`, tenant, q.ProviderOrganizationID, q.PayableAmount, q.CurrencyCode, q.InvoiceNumber, q.InvoiceDate, scopeIDs(scope), q.LinkedInvoiceID, afterAt, afterID, pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("billing: fiscal candidates query: %w", err)
	}
	defer rows.Close()
	out := []application.FiscalCandidate{}
	count := 0
	for rows.Next() {
		var id *uuid.UUID
		var version *int64
		var number, date, currency, amount *string
		var created *time.Time
		var numberMatches, dateMatches, linked *bool
		if err = rows.Scan(&count, &id, &version, &number, &date, &currency, &amount, &created, &numberMatches, &dateMatches, &linked); err != nil {
			return nil, 0, fmt.Errorf("billing: fiscal candidates scan: %w", err)
		}
		if id == nil {
			continue
		}
		out = append(out, application.FiscalCandidate{ID: *id, RowVersion: *version, InvoiceNumber: *number, InvoiceDate: *date, CurrencyCode: *currency, PayableAmount: *amount, CreatedAt: *created, NumberMatches: *numberMatches, DateMatches: *dateMatches, AlreadyLinked: *linked})
	}
	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("billing: fiscal candidates rows: %w", err)
	}
	return out, count, nil
}

var _ application.FiscalCandidateRepository = Repository{}
