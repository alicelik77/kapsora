package dbtest

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FinancialTableFingerprint covers every tenant-scoped base table in the
// billing and claim schemas. It includes row content, not just row counts.
type FinancialTableFingerprint struct {
	Table  string
	Rows   int64
	SHA256 string
}

// TenantFinancialFingerprint is a test-only before/after invariant. Querying
// the catalog avoids omitting a new allocation or settlement table when the
// schema grows. Each row is serialized as PostgreSQL jsonb text and hashed in
// sorted order with a length prefix, so row and delimiter boundaries are exact.
func TenantFinancialFingerprint(ctx context.Context, pool *pgxpool.Pool, tenant uuid.UUID) ([]FinancialTableFingerprint, error) {
	rows, err := pool.Query(ctx, `SELECT n.nspname,c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname IN('billing','claim') AND c.relkind IN('r','p') AND NOT c.relispartition AND EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attname='tenant_id' AND NOT a.attisdropped) ORDER BY n.nspname,c.relname`)
	if err != nil {
		return nil, err
	}
	type table struct{ schema, name string }
	tables := []table{}
	for rows.Next() {
		var v table
		if err = rows.Scan(&v.schema, &v.name); err != nil {
			break
		}
		tables = append(tables, v)
	}
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	required := map[string]bool{"billing.invoice": false, "billing.invoice_claim": false, "billing.batch_invoice_adjustment": false, "billing.settlement": false, "billing.settlement_recovery": false, "billing.payment_record": false, "billing.reimbursement": false, "claim.claim": false, "claim.claim_line_authorization_allocation": false}
	for _, v := range tables {
		key := v.schema + "." + v.name
		if _, ok := required[key]; ok {
			required[key] = true
		}
	}
	for name, present := range required {
		if !present {
			return nil, fmt.Errorf("financial snapshot missing table %s", name)
		}
	}
	out := make([]FinancialTableFingerprint, 0, len(tables))
	for _, table := range tables {
		q := `SELECT to_jsonb(t)::text FROM ` + pgx.Identifier{table.schema, table.name}.Sanitize() + ` t WHERE tenant_id=$1 ORDER BY to_jsonb(t)::text`
		items, queryErr := pool.Query(ctx, q, tenant)
		if queryErr != nil {
			return nil, queryErr
		}
		h := sha256.New()
		v := FinancialTableFingerprint{Table: table.schema + "." + table.name}
		for items.Next() {
			var jsonText string
			if queryErr = items.Scan(&jsonText); queryErr != nil {
				break
			}
			var size [8]byte
			binary.BigEndian.PutUint64(size[:], uint64(len(jsonText)))
			_, _ = h.Write(size[:])
			_, _ = h.Write([]byte(jsonText))
			v.Rows++
		}
		items.Close()
		if queryErr != nil {
			return nil, queryErr
		}
		if queryErr = items.Err(); queryErr != nil {
			return nil, queryErr
		}
		v.SHA256 = hex.EncodeToString(h.Sum(nil))
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Table < out[j].Table })
	return out, nil
}
