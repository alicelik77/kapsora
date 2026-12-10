package telemetry

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/platform/db"
)

// DBRecord is a point-in-time internal aggregate. Unavailable samples carry an error
// class, never fabricated zeroes. Counts are capped to bound work on large databases.
type DBRecord struct {
	Version int         `json:"version"`
	Kind    string      `json:"kind"`
	At      time.Time   `json:"at"`
	Pool    PoolRecord  `json:"pool"`
	Outbox  QueueRecord `json:"outbox"`
	Scan    QueueRecord `json:"scan"`
}

type PoolRecord struct {
	MaxConns             int32 `json:"maxConns"`
	TotalConns           int32 `json:"totalConns"`
	AcquiredConns        int32 `json:"acquiredConns"`
	IdleConns            int32 `json:"idleConns"`
	EmptyAcquireCount    int64 `json:"emptyAcquireCount"`
	AcquireDurationMS    int64 `json:"acquireDurationMS"`
	CanceledAcquireCount int64 `json:"canceledAcquireCount"`
}

type QueueRecord struct {
	Available             bool   `json:"available"`
	ErrorClass            string `json:"errorClass,omitempty"`
	Pending               int64  `json:"pending,omitempty"`
	PendingCapped         bool   `json:"pendingCapped,omitempty"`
	Retried               int64  `json:"retried,omitempty"`
	DeadLetters           int64  `json:"deadLetters,omitempty"`
	DeadLettersAvailable  bool   `json:"deadLettersAvailable,omitempty"`
	DeadLettersCapped     bool   `json:"deadLettersCapped,omitempty"`
	DeadLettersErrorClass string `json:"deadLettersErrorClass,omitempty"`
	OldestAgeSeconds      int64  `json:"oldestAgeSeconds,omitempty"`
	OldestAgeAvailable    bool   `json:"oldestAgeAvailable,omitempty"`
}

const queueCap = 1000

// SampleDB uses only aggregate reads and a short context deadline. The app role must
// be able to read global worker queues; a privilege error is reported as unavailable.
func SampleDB(parent context.Context, pool *pgxpool.Pool) DBRecord {
	now := time.Now().UTC()
	r := DBRecord{Version: 1, Kind: "database", At: now}
	if pool == nil {
		r.Outbox.ErrorClass = "no_pool"
		r.Scan.ErrorClass = "no_pool"
		return r
	}
	s := pool.Stat()
	r.Pool = PoolRecord{
		MaxConns: s.MaxConns(), TotalConns: s.TotalConns(), AcquiredConns: s.AcquiredConns(), IdleConns: s.IdleConns(),
		EmptyAcquireCount: s.EmptyAcquireCount(), AcquireDurationMS: s.AcquireDuration().Milliseconds(), CanceledAcquireCount: s.CanceledAcquireCount(),
	}
	ctx, cancel := context.WithTimeout(parent, 1500*time.Millisecond)
	defer cancel()
	// LIMIT makes the scan/retry/dead-letter observation explicitly capped. The
	// backlog age uses occurred_at, the business event's actual queue entry time.
	var n, retried int64
	var oldest *time.Time
	err := pool.QueryRow(ctx, `SELECT count(*)::bigint, count(*) FILTER (WHERE attempt_count > 0)::bigint, min(occurred_at)
		FROM (SELECT attempt_count, occurred_at FROM system.outbox_event
		      WHERE status IN ('PENDING','FAILED') LIMIT 1001) AS q`).Scan(&n, &retried, &oldest)
	if err != nil {
		r.Outbox.ErrorClass = dbErrorClass(ctx)
	} else {
		r.Outbox.Available = true
		r.Outbox.Pending = n // 1001 means at least 1001.
		r.Outbox.Retried = retried
		r.Outbox.PendingCapped = n > queueCap
		if oldest != nil && !r.Outbox.PendingCapped {
			r.Outbox.OldestAgeSeconds = max(int64(now.Sub(*oldest).Seconds()), 0)
			r.Outbox.OldestAgeAvailable = true
		}
		var dead int64
		if err = pool.QueryRow(ctx, `SELECT count(*)::bigint FROM (SELECT 1 FROM system.outbox_event WHERE status='DEAD_LETTER' LIMIT 1001) AS q`).Scan(&dead); err != nil {
			r.Outbox.DeadLettersErrorClass = dbErrorClass(ctx)
		} else {
			r.Outbox.DeadLetters = dead
			r.Outbox.DeadLettersAvailable = true
			r.Outbox.DeadLettersCapped = dead > queueCap
		}
	}
	r.Scan = sampleScan(ctx, pool)
	return r
}

// document.object has FORCE RLS. Iterate the bounded tenant list with SET LOCAL
// tenant context; an unbound global count would silently report a false zero.
func sampleScan(ctx context.Context, pool *pgxpool.Pool) QueueRecord {
	var result QueueRecord
	rows, err := pool.Query(ctx, `SELECT id FROM platform.tenant LIMIT 101`)
	if err != nil {
		result.ErrorClass = dbErrorClass(ctx)
		return result
	}
	var tenants []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			break
		}
		tenants = append(tenants, id)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		result.ErrorClass = dbErrorClass(ctx)
		return result
	}
	if len(tenants) > 100 {
		result.ErrorClass = "tenant_cap"
		return result
	}
	for _, tenant := range tenants {
		var n int64
		err = db.WithTenantTx(ctx, pool, db.TenantContext{TenantID: tenant}, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*)::bigint
				FROM (SELECT 1 FROM document.object
				      WHERE tenant_id=$1 AND purged_at IS NULL
				      AND scan_status IN ('SCANNING','FAILED') LIMIT 1001) AS q`, tenant).Scan(&n)
		})
		if err != nil {
			result.ErrorClass = dbErrorClass(ctx)
			return result
		}
		result.Pending += n
		result.PendingCapped = result.PendingCapped || n > queueCap || result.Pending > queueCap
	}
	result.Available = true
	return result
}

func dbErrorClass(ctx context.Context) string {
	if ctx.Err() != nil {
		return "timeout_or_cancelled"
	}
	return "query_failed"
}
