package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

// InvoiceSourceRepository is the one document read needed by invoice ingress.
// The caller supplies its tenant-bound transaction so authorization and invoice
// writes observe one transaction.
type InvoiceSourceRepository interface {
	GetObject(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, Scope) (ObjectRecord, error)
}

// InvoiceSourceAuthority applies document.link's existing logical-object scope.
// It does not test scan state or read bytes; billing retains its own cleanliness
// check for writes, while stored-result replay only needs current authority.
type InvoiceSourceAuthority struct {
	repo InvoiceSourceRepository
}

func NewInvoiceSourceAuthority(repo InvoiceSourceRepository) *InvoiceSourceAuthority {
	return &InvoiceSourceAuthority{repo: repo}
}

func (a *InvoiceSourceAuthority) InvoiceDocumentSourceAllowed(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, documentID uuid.UUID,
) (bool, error) {
	if a == nil || a.repo == nil {
		return false, errors.New("document: invoice source repository unavailable")
	}
	scope := scopeOf(rc, PermissionLink)
	if documentID == uuid.Nil || rc.TenantID == uuid.Nil || scope.Denied || scope.Member() {
		return false, nil
	}
	_, err := a.repo.GetObject(ctx, tx, rc.TenantID, documentID, scope)
	if errors.Is(err, ErrObjectNotFound) {
		return false, nil
	}
	return err == nil, err
}
