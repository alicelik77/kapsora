package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

type invoice struct {
	id, provider                                   uuid.UUID
	source, status, number, date, currency, amount string
	version                                        int64
}

func loadInvoice(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (invoice, error) {
	var v invoice
	err := tx.QueryRow(ctx, `SELECT id,provider_organization_id,source,status,invoice_number,invoice_date::text,currency_code,payable_amount::text,row_version FROM billing.invoice WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&v.id, &v.provider, &v.source, &v.status, &v.number, &v.date, &v.currency, &v.amount, &v.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrInvoice
	}
	return v, err
}
func invoiceAllowed(rc identity.RequestContext, provider uuid.UUID) bool {
	return allowed(rc, PermissionInvoiceRead, provider) && allowed(rc, PermissionInvoiceManage, provider)
}
func (s *Service) mutate(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID, expected int64, target *uuid.UUID, invoiceVersion int64, previousInvoiceVersion *int64) (Detail, error) {
	var out Detail
	if inboxID == uuid.Nil || expected < 1 || invoiceVersion < 1 || target != nil && *target == uuid.Nil {
		return out, ErrInvalid
	}
	err := s.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		// The source and fiscal grant are checked after refresh. Invoice locks follow
		// the inbox row lock; all invoice commands take the graph lock first.
		item, err := s.get(ctx, tx, current, inboxID, true)
		if err != nil {
			return err
		}
		if !allowed(current, PermissionMatch, item.ProviderOrganizationID) {
			return ErrForbidden
		}
		if item.RowVersion != expected {
			return ErrVersion
		}
		oldID := item.InvoiceID
		if target == nil && oldID == nil {
			return ErrConflict
		}
		// Lock invoice IDs in UUID order so replacements cannot invert lock order.
		ids := []uuid.UUID{}
		if oldID != nil {
			ids = append(ids, *oldID)
		}
		if target != nil && (oldID == nil || *target != *oldID) {
			ids = append(ids, *target)
		}
		if len(ids) == 2 && ids[0].String() > ids[1].String() {
			ids[0], ids[1] = ids[1], ids[0]
		}
		found := map[uuid.UUID]invoice{}
		for _, id := range ids {
			v, e := loadInvoice(ctx, tx, rc.TenantID, id)
			if e != nil {
				return e
			}
			found[id] = v
		}
		for _, v := range found {
			if v.provider != item.ProviderOrganizationID || v.source != "MANUAL" || v.status != "DRAFT" || !invoiceAllowed(current, v.provider) {
				return ErrInvoice
			}
		}
		if target != nil {
			v := found[*target]
			if oldID != nil && *oldID == *target {
				if v.version != invoiceVersion {
					return ErrVersion
				}
				return ErrConflict
			}
			if v.version != invoiceVersion {
				return ErrVersion
			}
			if oldID != nil {
				if previousInvoiceVersion == nil || *previousInvoiceVersion < 1 {
					return ErrInvalid
				}
				if found[*oldID].version != *previousInvoiceVersion {
					return ErrVersion
				}
			}
			if v.number != item.InvoiceNumber || v.date != item.IssueDate || v.currency != item.CurrencyCode {
				return ErrInvoice
			}
			var exact bool
			if err = tx.QueryRow(ctx, `SELECT $1::numeric=$2::numeric`, v.amount, item.PayableAmount).Scan(&exact); err != nil {
				return err
			}
			if !exact {
				return ErrInvoice
			}
			// Current source object remains protected after unlink, for retention and
			// current invoice disclosure. This edge is intentionally append-only.
			_, err = tx.Exec(ctx, `INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, rc.TenantID, item.DocumentID, *target)
			if err != nil {
				return err
			}
		} else if found[*oldID].version != invoiceVersion {
			return ErrVersion
		}
		var action string
		if target == nil {
			action = "UNLINK"
		} else if oldID == nil {
			action = "LINK"
		} else {
			action = "REPLACE"
		}
		var newID any
		if target != nil {
			newID = *target
		}
		var updated Item
		err = scanItem(tx.QueryRow(ctx, `UPDATE fiscal.review_inbox SET invoice_id=$3,review_status=CASE WHEN $3::uuid IS NULL THEN 'UNMATCHED' ELSE 'LINKED_TO_MANUAL_INVOICE' END,updated_at=clock_timestamp(),row_version=row_version+1 WHERE tenant_id=$1 AND id=$2 AND row_version=$4 RETURNING id,document_id,provider_organization_id,xml_uuid,encode(raw_sha256,'hex'),invoice_number,issue_date::text,profile_id,invoice_type_code,currency_code,payable_amount,trust_status,review_status,invoice_id,created_by,created_at,updated_at,row_version`, rc.TenantID, item.ID, newID, expected), &updated)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrVersion
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO fiscal.review_event(tenant_id,inbox_id,action,previous_invoice_id,invoice_id,actor_id) VALUES($1,$2,$3,$4,$5,$6)`, rc.TenantID, item.ID, action, oldID, newID, rc.Principal.ActorID)
		if err != nil {
			return err
		}
		if err = s.record(ctx, tx, current, "fiscal.inbox."+strings.ToLower(action), item.ID, map[string]any{"provider_organization_id": item.ProviderOrganizationID, "previous_invoice_id": oldID, "invoice_id": newID}); err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, rc.TenantID, updated)
		return err
	})
	return out, err
}
func (s *Service) Link(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID, expected int64, invoiceID uuid.UUID, invoiceVersion int64, previousInvoiceVersion *int64) (Detail, error) {
	return s.mutate(ctx, rc, inboxID, expected, &invoiceID, invoiceVersion, previousInvoiceVersion)
}
func (s *Service) Unlink(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID, expected, invoiceVersion int64) (Detail, error) {
	return s.mutate(ctx, rc, inboxID, expected, nil, invoiceVersion, nil)
}
