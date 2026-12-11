package application

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// Batch payer options are advisory references from the selected provider's billing history.
// Creating with another valid tenant relationship remains a supported command.
type BatchPayerOption struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"displayName"`
}

type BatchPayerOptionPage struct {
	Items      []BatchPayerOption `json:"items"`
	NextCursor string             `json:"nextCursor,omitempty"`
}

type batchPayerOptionRepository interface {
	ListBatchPayerOptions(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, *string, *uuid.UUID, int) ([]BatchPayerOption, error)
}

type batchPayerCursor struct {
	TenantID   uuid.UUID `json:"tenantId"`
	ProviderID uuid.UUID `json:"providerId"`
	PageSize   int       `json:"pageSize"`
	AfterName  string    `json:"afterName"`
	AfterID    uuid.UUID `json:"afterId"`
}

func (s *Service) ListBatchPayerOptions(ctx context.Context, rc identity.RequestContext, providerID uuid.UUID, cursor string, limit int) (BatchPayerOptionPage, error) {
	return s.listBillingPayerOptions(ctx, rc, providerID, cursor, limit, PermissionBatchCreate)
}

// ListInvoicePayerOptions exposes the same provider-linked references under
// invoice.manage for invoice creation and draft correction.
func (s *Service) ListInvoicePayerOptions(ctx context.Context, rc identity.RequestContext, providerID uuid.UUID, cursor string, limit int) (BatchPayerOptionPage, error) {
	return s.listBillingPayerOptions(ctx, rc, providerID, cursor, limit, PermissionManage)
}

func (s *Service) listBillingPayerOptions(ctx context.Context, rc identity.RequestContext, providerID uuid.UUID, cursor string, limit int, permission string) (BatchPayerOptionPage, error) {
	page := BatchPayerOptionPage{Items: []BatchPayerOption{}}
	if err := checkBillingOperationScope(rc, permission, providerID); err != nil {
		return page, err
	}
	if s.cursors == nil {
		return page, httpx.ErrInvalidCursor
	}
	size := httpx.ClampLimit(limit)
	var afterName *string
	var afterID *uuid.UUID
	if cursor != "" {
		raw, err := s.cursors.DecodeBound(cursor)
		if err != nil {
			return page, err
		}
		var prior batchPayerCursor
		if json.Unmarshal(raw, &prior) != nil || prior.TenantID != rc.TenantID || prior.ProviderID != providerID || prior.PageSize != size || prior.AfterID == uuid.Nil {
			return page, httpx.ErrInvalidCursor
		}
		afterName, afterID = &prior.AfterName, &prior.AfterID
	}
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.requireBatches(); err != nil {
			return err
		}
		provider, err := s.repo.ProviderTaxIdentity(ctx, tx, rc.TenantID, providerID)
		if err != nil {
			return err
		}
		if !provider.Found || !provider.IsProvider {
			return ErrProviderUnknown
		}
		repo, ok := s.batches.(batchPayerOptionRepository)
		if !ok {
			return errors.New("billing: batch payer option repository unavailable")
		}
		rows, err := repo.ListBatchPayerOptions(ctx, tx, rc.TenantID, providerID, afterName, afterID, size+1)
		if err != nil {
			return err
		}
		more := len(rows) > size
		if more {
			rows = rows[:size]
		}
		page.Items = rows
		if more {
			last := rows[len(rows)-1]
			payload, err := json.Marshal(batchPayerCursor{TenantID: rc.TenantID, ProviderID: providerID, PageSize: size, AfterName: last.DisplayName, AfterID: last.ID})
			if err != nil {
				return err
			}
			page.NextCursor = s.cursors.EncodeBound(payload)
		}
		return nil
	})
	return page, err
}
