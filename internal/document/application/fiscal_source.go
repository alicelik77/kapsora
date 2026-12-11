package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// FiscalSourceOpenBytes uses the authenticated byte path before the fiscal
// transaction begins. The caller supplies its parser limit; storage is never
// read without a bound and the scanned digest must match the bytes received.
func (s *Service) FiscalSourceOpenBytes(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID, maxBytes int64,
) ([]byte, error) {
	if maxBytes <= 0 || maxBytes > 16<<20 {
		return nil, errors.New("document: invalid fiscal source byte limit")
	}
	body, doc, err := s.OpenBytes(ctx, rc, id, DownloadRequest{
		PurposeCode: "BILLING", ReasonText: "Fiscal XML evidence review",
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	if doc.Object.ByteSize == nil || *doc.Object.ByteSize > maxBytes {
		return nil, errors.New("document: fiscal source exceeds byte limit")
	}
	data, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	if int64(len(data)) > maxBytes || int64(len(data)) != *doc.Object.ByteSize ||
		!bytes.Equal(digest[:], doc.Object.SHA256) {
		return nil, errors.New("document: fiscal source integrity check failed")
	}
	return data, nil
}

// FiscalSourceAllowedTx is a disclosure check, not an independent fiscal grant.
// Its caller supplies a tenant-bound transaction and freshly resolved context.
// It must hold the retention graph lock when adding a source or association.
// The persisted snapshot therefore never becomes a way around later document,
// invoice, report, export or provider restrictions.
func (s *Service) FiscalSourceAllowedTx(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, id uuid.UUID,
) (bool, error) {
	scope := scopeOf(rc, PermissionRead)
	if id == uuid.Nil || rc.TenantID == uuid.Nil || scope.Denied || scope.Member() {
		return false, nil
	}
	object, err := s.repo.GetObject(ctx, tx, rc.TenantID, id, scope)
	if errors.Is(err, ErrObjectNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if downloadableOrError(object) != nil {
		return false, nil
	}
	// A logical alias remains authorized by its own ownership; the canonical
	// check below only checks byte availability and never grants its ownership.
	ids := []uuid.UUID{id}
	if object.DuplicateOfObjectID != nil {
		canonical, err := s.repo.GetObject(ctx, tx, rc.TenantID, *object.DuplicateOfObjectID, Scope{})
		if errors.Is(err, ErrObjectNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if downloadableOrError(canonical) != nil || canonical.DuplicateOfObjectID != nil ||
			canonical.ObjectKey != object.ObjectKey || !bytes.Equal(canonical.SHA256, object.SHA256) {
			return false, nil
		}
		ids = append(ids, canonical.ID)
	}
	for _, objectID := range ids {
		pending, err := s.repo.PurgePending(ctx, tx, rc.TenantID, objectID)
		if err != nil {
			return false, err
		}
		if pending {
			return false, nil
		}
	}
	if err := s.protectedDisclosure(ctx, tx, rc, id); err != nil {
		return fiscalDisclosureResult(err)
	}
	if _, err := s.reportDisclosure(ctx, tx, rc, id, DocumentAccess{}, true, false); err != nil {
		return fiscalDisclosureResult(err)
	}
	links, err := s.repo.ListLinks(ctx, tx, rc.TenantID, id)
	if err != nil {
		return false, err
	}
	if missingLinkPermission(rc, links) != "" {
		return false, nil
	}
	if _, _, err := s.exportDownloadTTL(ctx, tx, rc, id, links); err != nil {
		return fiscalDisclosureResult(err)
	}
	return true, nil
}

func fiscalDisclosureResult(err error) (bool, error) {
	if errors.Is(err, ErrObjectNotFound) || errors.Is(err, identity.ErrPermissionDenied) ||
		errors.Is(err, healthapp.ErrAccessPurposeRequired) {
		return false, nil
	}
	return false, err
}
