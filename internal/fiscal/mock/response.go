package mock

import (
	"context"
	"crypto/sha256"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/fiscal/gateway"
	"github.com/celikbros/kapsora/internal/platform/db"
)

var ErrResponseConflict = errors.New("synthetic response delivery key conflict")

// ResponseAdapter stores the synthetic receipt in the caller's already
// authorized transaction. A lost post-commit acknowledgement is reconciled by key.
type ResponseAdapter struct {
	Pool *pgxpool.Pool
	// BeforePersistTx is test-only fault/synchronization injection.
	BeforePersistTx func(context.Context, pgx.Tx, gateway.ResponseRequest) error
	// AfterPersist is test-only fault injection; production leaves it nil.
	AfterPersist func() error
}

func (a *ResponseAdapter) GetResponseReceipt(ctx context.Context, tenant uuid.UUID, key string) (gateway.ResponseReceipt, bool, error) {
	var out gateway.ResponseReceipt
	var digest []byte
	if a == nil || a.Pool == nil || tenant == uuid.Nil || key == "" {
		return out, false, ErrResponseConflict
	}
	err := db.WithTenantTx(ctx, a.Pool, db.TenantContext{TenantID: tenant}, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT receipt_id,delivery_key,payload_sha256,recorded_at FROM fiscal.mock_response_adapter_receipt WHERE tenant_id=$1 AND delivery_key=$2`, tenant, key).Scan(&out.ID, &out.DeliveryKey, &digest, &out.RecordedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return gateway.ResponseReceipt{}, false, nil
	}
	if err != nil {
		return gateway.ResponseReceipt{}, false, err
	}
	if len(digest) != 32 {
		return gateway.ResponseReceipt{}, false, ErrResponseConflict
	}
	copy(out.PayloadSHA256[:], digest)
	out.Provenance = "SYNTHETIC"
	return out, true, nil
}
func (a *ResponseAdapter) SendResponseTx(ctx context.Context, tx pgx.Tx, r gateway.ResponseRequest) (gateway.ResponseReceipt, error) {
	var zero gateway.ResponseReceipt
	if a == nil || tx == nil || r.TenantID == uuid.Nil || r.ResponseID == uuid.Nil || r.DeliveryKey == "" || len(r.Payload) == 0 || sha256.Sum256(r.Payload) != r.SHA256 {
		return zero, ErrResponseConflict
	}
	if a.BeforePersistTx != nil {
		if e := a.BeforePersistTx(ctx, tx, r); e != nil {
			return zero, e
		}
	}
	var boundID uuid.UUID
	var boundHash []byte
	if e := tx.QueryRow(ctx, `SELECT id,approved_sha256 FROM fiscal.mock_response WHERE tenant_id=$1 AND delivery_key=$2 AND status='APPROVED'`, r.TenantID, r.DeliveryKey).Scan(&boundID, &boundHash); e != nil || boundID != r.ResponseID || len(boundHash) != 32 || string(boundHash) != string(r.SHA256[:]) {
		return zero, ErrResponseConflict
	}
	var receipt gateway.ResponseReceipt
	var digest []byte
	err := tx.QueryRow(ctx, `INSERT INTO fiscal.mock_response_adapter_receipt(tenant_id,delivery_key,payload_sha256) VALUES($1,$2,$3) ON CONFLICT(tenant_id,delivery_key) DO NOTHING RETURNING receipt_id,delivery_key,payload_sha256,recorded_at`, r.TenantID, r.DeliveryKey, r.SHA256[:]).Scan(&receipt.ID, &receipt.DeliveryKey, &digest, &receipt.RecordedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT receipt_id,delivery_key,payload_sha256,recorded_at FROM fiscal.mock_response_adapter_receipt WHERE tenant_id=$1 AND delivery_key=$2`, r.TenantID, r.DeliveryKey).Scan(&receipt.ID, &receipt.DeliveryKey, &digest, &receipt.RecordedAt)
	}
	if err != nil {
		return zero, err
	}
	if len(digest) != 32 || string(digest) != string(r.SHA256[:]) {
		return zero, ErrResponseConflict
	}
	copy(receipt.PayloadSHA256[:], digest)
	receipt.Provenance = "SYNTHETIC"
	return receipt, nil
}
func (a *ResponseAdapter) ObserveAcknowledgement(_ context.Context, _ gateway.ResponseReceipt) error {
	if a.AfterPersist != nil {
		return a.AfterPersist()
	}
	return nil
}

// SendResponse is a local test helper; dispatch uses SendResponseTx with the
// graph lock and current authority in its caller transaction.
func (a *ResponseAdapter) SendResponse(ctx context.Context, r gateway.ResponseRequest) (gateway.ResponseReceipt, error) {
	var receipt gateway.ResponseReceipt
	if a == nil || a.Pool == nil {
		return receipt, ErrResponseConflict
	}
	err := db.WithTenantTx(ctx, a.Pool, db.TenantContext{TenantID: r.TenantID}, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		receipt, e = a.SendResponseTx(ctx, tx, r)
		return e
	})
	if err != nil {
		return gateway.ResponseReceipt{}, err
	}
	if err = a.ObserveAcknowledgement(ctx, receipt); err != nil {
		return gateway.ResponseReceipt{}, err
	}
	return receipt, nil
}

var _ gateway.ResponsePort = (*ResponseAdapter)(nil)
