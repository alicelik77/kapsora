package application

import (
	"bytes"
	"context"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// OpenBoundRenderedPDF is for a caller that already proved authority over the
// immutable source aggregate and supplies its persisted digest. It rechecks the
// document's tenant, clean verdict, retention state and byte identity before
// opening the secure object. It cannot open an arbitrary uploaded attachment.
func (s *Service) OpenBoundRenderedPDF(ctx context.Context, tenantID, documentID uuid.UUID, digest []byte) (io.ReadCloser, error) {
	var key string
	err := s.withSystemTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		obj, err := s.repo.LockObject(ctx, tx, tenantID, documentID)
		if err != nil {
			return err
		}
		if obj.ScanStatus != "CLEAN" || obj.PurgedAt != nil || obj.Bucket != s.storage.SecureBucket ||
			obj.ContentType != "application/pdf" || !bytes.Equal(obj.SHA256, digest) {
			return ErrObjectNotFound
		}
		pending, err := s.repo.PurgePending(ctx, tx, tenantID, documentID)
		if err != nil {
			return err
		}
		if pending {
			return ErrObjectNotFound
		}
		var rendered bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM document.scan_result
            WHERE tenant_id=$1 AND object_id=$2 AND engine=$3 AND outcome='CLEAN')`,
			tenantID, documentID, RenderEngine).Scan(&rendered); err != nil {
			return err
		}
		if !rendered {
			return ErrObjectNotFound
		}
		key = obj.ObjectKey
		return nil
	})
	if err != nil {
		return nil, err
	}
	body, err := s.store.Open(ctx, s.storage.SecureBucket, key)
	if err != nil {
		return nil, storeError("open provision PDF", err)
	}
	return body, nil
}
