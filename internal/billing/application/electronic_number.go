package application

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/identity"
)

var (
	ErrElectronicCapabilityRequired = errors.New("billing: provider electronic-invoice capability is not active")
	ErrElectronicNumberLocked       = errors.New("billing: invoice lifecycle no longer permits electronic number")
	ErrElectronicNumberTaken        = errors.New("billing: electronic number already used")
	ErrElectronicNumberMissing      = errors.New("billing: electronic number not recorded")
)
var electronicNumberPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,63}$`)

type ElectronicNumberRecord struct {
	InvoiceID  uuid.UUID `json:"invoiceId"`
	Number     string    `json:"number"`
	RecordedAt time.Time `json:"recordedAt"`
	RecordedBy uuid.UUID `json:"recordedBy"`
	RowVersion int64     `json:"rowVersion"`
}

type electronicCapability struct {
	ID           uuid.UUID
	CopyOnSubmit bool
}

func (s *Service) activeElectronicCapability(ctx context.Context, tx pgx.Tx, tenant, provider uuid.UUID, invoiceDate time.Time) (electronicCapability, error) {
	var out electronicCapability
	err := tx.QueryRow(ctx, `SELECT id,copy_on_submit FROM billing.provider_einvoice_capability
        WHERE tenant_id=$1 AND provider_organization_id=$2 AND status='ACTIVE' AND effective_from<=$3::date
        ORDER BY effective_from DESC,version DESC LIMIT 1`, tenant, provider, invoiceDate).Scan(&out.ID, &out.CopyOnSubmit)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrElectronicCapabilityRequired
	}
	return out, err
}

func (s *Service) GetElectronicNumber(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (ElectronicNumberRecord, error) {
	var out ElectronicNumberRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		rec, err := s.repo.GetInvoice(ctx, tx, rc.TenantID, id, billingPermissionReadScope(rc, PermissionRead))
		if err != nil {
			return err
		}
		var number *string
		err = tx.QueryRow(ctx, `SELECT electronic_invoice_number,row_version FROM billing.invoice WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id).
			Scan(&number, &out.RowVersion)
		if err != nil {
			return err
		}
		if number == nil {
			return ErrElectronicNumberMissing
		}
		out.Number = *number
		out.InvoiceID = rec.ID
		// The latest append-only event names who recorded the current value.
		return tx.QueryRow(ctx, `SELECT recorded_at,recorded_by FROM billing.invoice_electronic_number_event
            WHERE tenant_id=$1 AND invoice_id=$2 ORDER BY recorded_at DESC,id DESC LIMIT 1`, rc.TenantID, id).
			Scan(&out.RecordedAt, &out.RecordedBy)
	})
	return out, err
}

func (s *Service) PutElectronicNumber(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64, number string) (ElectronicNumberRecord, error) {
	number = strings.TrimSpace(number)
	if !electronicNumberPattern.MatchString(number) {
		return ElectronicNumberRecord{}, fieldError("number", "FORMAT", "geçerli e-fatura numarası gerekli")
	}
	var out ElectronicNumberRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		rec, err := s.repo.LockInvoice(ctx, tx, rc.TenantID, id, billingPermissionReadScope(rc, PermissionManage))
		if err != nil {
			return err
		}
		if err := checkBillingOperationScope(rc, PermissionManage, rec.ProviderOrganizationID); err != nil {
			return err
		}
		if rec.RowVersion != expected {
			return ErrVersionMismatch
		}
		switch rec.Status {
		case "DRAFT", "SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED":
		default:
			return ErrElectronicNumberLocked
		}
		cap, err := s.activeElectronicCapability(ctx, tx, rc.TenantID, rec.ProviderOrganizationID, rec.InvoiceDate)
		if err != nil && !errors.Is(err, ErrElectronicCapabilityRequired) {
			return err
		}
		var capabilityID *uuid.UUID
		if err == nil {
			capabilityID = &cap.ID
		}
		var prior *string
		if err := tx.QueryRow(ctx, `SELECT electronic_invoice_number FROM billing.invoice WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id).Scan(&prior); err != nil {
			return err
		}
		if prior != nil && *prior == number {
			return ErrElectronicNumberLocked
		}
		var version int64
		err = tx.QueryRow(ctx, `UPDATE billing.invoice SET electronic_invoice_number=$3,updated_by=$4
            WHERE tenant_id=$1 AND id=$2 AND row_version=$5 RETURNING row_version`, rc.TenantID, id, number, rc.Principal.ActorID, expected).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrVersionMismatch
		}
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return ErrElectronicNumberTaken
			}
			return err
		}
		now := s.now().UTC()
		_, err = tx.Exec(ctx, `INSERT INTO billing.invoice_electronic_number_event
            (tenant_id,invoice_id,previous_number,new_number,capability_id,recorded_at,recorded_by)
            VALUES($1,$2,$3,$4,$5,$6,$7)`, rc.TenantID, id, prior, number, capabilityID, now, rc.Principal.ActorID)
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, rc, "invoice.electronic_number.record", id,
			map[string]any{"capability_id": capabilityID, "changed": prior != nil, "mode": "MANUAL"}); err != nil {
			return err
		}
		out = ElectronicNumberRecord{InvoiceID: id, Number: number, RecordedAt: now, RecordedBy: rc.Principal.ActorID, RowVersion: version}
		return nil
	})
	return out, err
}

func (s *Service) copyElectronicOnSubmit(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, record InvoiceRecord) error {
	cap, err := s.activeElectronicCapability(ctx, tx, rc.TenantID, record.ProviderOrganizationID, record.InvoiceDate)
	if errors.Is(err, ErrElectronicCapabilityRequired) {
		return nil
	}
	if err != nil {
		return err
	}
	if !cap.CopyOnSubmit {
		return nil
	}
	var current *string
	if err := tx.QueryRow(ctx, `SELECT electronic_invoice_number FROM billing.invoice WHERE tenant_id=$1 AND id=$2`, rc.TenantID, record.ID).Scan(&current); err != nil {
		return err
	}
	if current != nil {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE billing.invoice SET electronic_invoice_number=$3,updated_by=$4
        WHERE tenant_id=$1 AND id=$2`, rc.TenantID, record.ID, record.InvoiceNumber, rc.Principal.ActorID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrElectronicNumberTaken
		}
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO billing.invoice_electronic_number_event
        (tenant_id,invoice_id,new_number,capability_id,recorded_by) VALUES($1,$2,$3,$4,$5)`,
		rc.TenantID, record.ID, record.InvoiceNumber, cap.ID, rc.Principal.ActorID)
	return err
}
