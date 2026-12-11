// Package application holds the local fiscal review inbox. Parsed XML is
// evidence only: nothing here validates a tax document or changes invoice money.
package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/audit"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/fiscal/intake"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
)

const (
	PermissionRead          = "fiscal.edocument.read"
	PermissionImport        = "fiscal.edocument.import"
	PermissionMatch         = "fiscal.edocument.match"
	PermissionInvoiceRead   = "invoice.read"
	PermissionInvoiceManage = "invoice.manage"
)

var (
	ErrNotFound  = errors.New("fiscal inbox: not found")
	ErrForbidden = errors.New("fiscal inbox: forbidden")
	ErrSource    = errors.New("fiscal inbox: source unavailable")
	ErrConflict  = errors.New("fiscal inbox: conflicting evidence")
	ErrVersion   = errors.New("fiscal inbox: version mismatch")
	ErrInvoice   = errors.New("fiscal inbox: invoice cannot be associated")
	ErrInvalid   = errors.New("fiscal inbox: invalid request")
)

// Source is implemented by document. OpenBytes must enforce current authenticated
// document.read and bound resource limits before returning XML. AllowedTx must
// recheck logical canonical identity, scan state, purge state and disclosure in
// the caller's graph-locked transaction, including the caller's current grant.
type Source interface {
	FiscalSourceOpenBytes(context.Context, identity.RequestContext, uuid.UUID, int64) ([]byte, error)
	FiscalSourceAllowedTx(context.Context, pgx.Tx, identity.RequestContext, uuid.UUID) (bool, error)
}

type Item struct {
	ID                     uuid.UUID  `json:"id"`
	DocumentID             uuid.UUID  `json:"documentId"`
	ProviderOrganizationID uuid.UUID  `json:"providerOrganizationId"`
	XMLUUID                uuid.UUID  `json:"xmlUuid"`
	RawSHA256              string     `json:"rawSha256"`
	InvoiceNumber          string     `json:"invoiceNumber"`
	IssueDate              string     `json:"issueDate"`
	ProfileID              string     `json:"profileId"`
	InvoiceTypeCode        string     `json:"invoiceTypeCode"`
	CurrencyCode           string     `json:"currencyCode"`
	PayableAmount          string     `json:"payableAmount"`
	TrustStatus            string     `json:"trustStatus"`
	ReviewStatus           string     `json:"reviewStatus"`
	InvoiceID              *uuid.UUID `json:"invoiceId"`
	CreatedBy              *uuid.UUID `json:"createdBy"`
	CreatedAt              time.Time  `json:"createdAt"`
	UpdatedAt              time.Time  `json:"updatedAt"`
	RowVersion             int64      `json:"rowVersion"`
}
type Event struct {
	ID                uuid.UUID  `json:"id"`
	Action            string     `json:"action"`
	PreviousInvoiceID *uuid.UUID `json:"previousInvoiceId"`
	InvoiceID         *uuid.UUID `json:"invoiceId"`
	ActorID           *uuid.UUID `json:"actorId"`
	OccurredAt        time.Time  `json:"occurredAt"`
}
type Detail struct {
	Item    Item    `json:"item"`
	History []Event `json:"history"`
}
type Page struct {
	Items      []Item  `json:"items"`
	NextCursor *string `json:"nextCursor"`
}
type Filter struct {
	ProviderOrganizationID *uuid.UUID
	ReviewStatus, Cursor   string
	Limit                  int
}

type Service struct {
	pool       *pgxpool.Pool
	source     Source
	refresh    func(context.Context, pgx.Tx, identity.RequestContext) (identity.RequestContext, error)
	audit      audit.Recorder
	candidates CandidateReader
}

type CandidateReader interface {
	FiscalInvoiceCandidatesTx(context.Context, pgx.Tx, identity.RequestContext, billingapp.FiscalCandidateQuery) (billingapp.FiscalCandidatePage, error)
}

func New(pool *pgxpool.Pool, source Source, refresh func(context.Context, pgx.Tx, identity.RequestContext) (identity.RequestContext, error), recorder audit.Recorder, candidates CandidateReader) (*Service, error) {
	if pool == nil || source == nil || refresh == nil || recorder == nil || candidates == nil {
		return nil, errors.New("fiscal inbox: pool, source, grant refresher, audit recorder, and candidate reader required")
	}
	return &Service{pool: pool, source: source, refresh: refresh, audit: recorder, candidates: candidates}, nil
}
func (s *Service) transaction(ctx context.Context, rc identity.RequestContext, fn func(pgx.Tx) error) error {
	return db.WithTenantTx(ctx, s.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(_ context.Context, tx pgx.Tx) error { return fn(tx) })
}
func (s *Service) current(ctx context.Context, tx pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
	if err := documentgraph.Lock(ctx, tx, rc.TenantID); err != nil {
		return identity.RequestContext{}, err
	}
	current, err := s.refresh(ctx, tx, rc)
	if err != nil {
		return identity.RequestContext{}, err
	}
	if current.TenantID != rc.TenantID || current.Principal.ActorID != rc.Principal.ActorID {
		return identity.RequestContext{}, ErrForbidden
	}
	return current, nil
}
func allowed(rc identity.RequestContext, p string, provider uuid.UUID) bool {
	return rc.TenantID != uuid.Nil && rc.Principal.ActorID != uuid.Nil && (rc.App == identity.AppBackoffice || rc.App == identity.AppProvider) && rc.CanActForOrganization(p, provider)
}
func (s *Service) sourceAllowed(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID) error {
	ok, err := s.source.FiscalSourceAllowedTx(ctx, tx, rc, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrSource
	}
	return nil
}
func (s *Service) record(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, action string, id uuid.UUID, detail map[string]any) error {
	return s.audit.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: rc.TenantID, Valid: true}, ActorID: uuid.NullUUID{UUID: rc.Principal.ActorID, Valid: true}, MembershipID: uuid.NullUUID{UUID: rc.MembershipID, Valid: rc.MembershipID != uuid.Nil}, Category: audit.CategoryBusiness, ActionCode: action, ResourceType: "FISCAL_REVIEW_INBOX", ResourceID: uuid.NullUUID{UUID: id, Valid: true}, Outcome: audit.OutcomeSuccess, Detail: detail})
}
func validateParsed(p intake.Invoice) (uuid.UUID, error) {
	id, err := uuid.Parse(p.UUID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrInvalid
	}
	if p.ID == "" || len(p.ID) > 64 || len(p.Currency) != 3 || p.PayableCurrency != "" && p.PayableCurrency != p.Currency || len(p.ProfileID) > 64 || len(p.InvoiceTypeCode) > 64 {
		return uuid.Nil, ErrInvalid
	}
	return id, nil
}

// Import never stores XML party identifiers, references, or raw text. The
// per-tenant document graph lock serializes uniqueness and purge decisions.
func (s *Service) Import(ctx context.Context, rc identity.RequestContext, documentID, provider uuid.UUID) (Item, bool, error) {
	if !allowed(rc, PermissionImport, provider) || documentID == uuid.Nil {
		return Item{}, false, ErrForbidden
	}
	const maxXMLBytes = 2 << 20
	raw, err := s.source.FiscalSourceOpenBytes(ctx, rc, documentID, maxXMLBytes)
	if err != nil {
		return Item{}, false, ErrSource
	}
	parsed, err := intake.Parse(raw, intake.Limits{MaxBytes: maxXMLBytes})
	if err != nil {
		return Item{}, false, err
	}
	var out Item
	created := false
	err = s.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		out, created, err = s.importParsedTx(ctx, tx, current, documentID, provider, parsed, len(raw))
		return err
	})
	return out, created, err
}

// importParsedTx assumes the caller already holds the tenant document graph
// lock and has refreshed grants in this transaction. The mock mailbox uses it
// to commit the review item and its own entry checkpoint atomically.
func (s *Service) importParsedTx(ctx context.Context, tx pgx.Tx, current identity.RequestContext, documentID, provider uuid.UUID, parsed intake.Invoice, rawBytes int) (Item, bool, error) {
	var out Item
	xmlID, err := validateParsed(parsed)
	if err != nil {
		return out, false, err
	}
	if !allowed(current, PermissionImport, provider) {
		return out, false, ErrForbidden
	}
	var providerActive bool
	if err = tx.QueryRow(ctx, `SELECT relationship_role='PROVIDER' AND status='ACTIVE' FROM directory.tenant_organization WHERE tenant_id=$1 AND id=$2`, current.TenantID, provider).Scan(&providerActive); errors.Is(err, pgx.ErrNoRows) {
		return out, false, ErrForbidden
	} else if err != nil {
		return out, false, err
	}
	if !providerActive {
		return out, false, ErrForbidden
	}
	var owned bool
	if err = tx.QueryRow(ctx, `SELECT coalesce(owner_tenant_organization_id=$3,false) FROM document.object WHERE tenant_id=$1 AND id=$2`, current.TenantID, documentID, provider).Scan(&owned); errors.Is(err, pgx.ErrNoRows) {
		return out, false, ErrSource
	} else if err != nil {
		return out, false, err
	}
	if !owned {
		return out, false, ErrSource
	}
	var storedHash string
	var storedBytes int64
	if err = tx.QueryRow(ctx, `SELECT encode(sha256,'hex'),byte_size FROM document.object WHERE tenant_id=$1 AND id=$2`, current.TenantID, documentID).Scan(&storedHash, &storedBytes); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, false, ErrSource
		}
		return out, false, err
	}
	if storedHash != parsed.RawSHA256 || storedBytes != int64(rawBytes) {
		return out, false, ErrSource
	}
	if err = s.sourceAllowed(ctx, tx, current, documentID); err != nil {
		return out, false, err
	}
	var existing Item
	err = scanItem(tx.QueryRow(ctx, `SELECT id,document_id,provider_organization_id,xml_uuid,encode(raw_sha256,'hex'),invoice_number,issue_date::text,profile_id,invoice_type_code,currency_code,payable_amount,trust_status,review_status,invoice_id,created_by,created_at,updated_at,row_version FROM fiscal.review_inbox WHERE tenant_id=$1 AND (xml_uuid=$2 OR raw_sha256=decode($3,'hex')) FOR UPDATE`, current.TenantID, xmlID, parsed.RawSHA256), &existing)
	if err == nil {
		if err = s.sourceAllowed(ctx, tx, current, existing.DocumentID); err != nil {
			return out, false, err
		}
		if existing.XMLUUID != xmlID || existing.RawSHA256 != parsed.RawSHA256 || existing.ProviderOrganizationID != provider {
			return out, false, ErrConflict
		}
		return existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return out, false, err
	}
	err = scanItem(tx.QueryRow(ctx, `INSERT INTO fiscal.review_inbox(tenant_id,document_id,provider_organization_id,xml_uuid,raw_sha256,invoice_number,issue_date,profile_id,invoice_type_code,currency_code,payable_amount,created_by) VALUES($1,$2,$3,$4,decode($5,'hex'),$6,$7,$8,$9,$10,$11,$12) RETURNING id,document_id,provider_organization_id,xml_uuid,encode(raw_sha256,'hex'),invoice_number,issue_date::text,profile_id,invoice_type_code,currency_code,payable_amount,trust_status,review_status,invoice_id,created_by,created_at,updated_at,row_version`, current.TenantID, documentID, provider, xmlID, parsed.RawSHA256, parsed.ID, parsed.IssueDate, parsed.ProfileID, parsed.InvoiceTypeCode, parsed.Currency, parsed.PayableAmount, current.Principal.ActorID), &out)
	if err == nil {
		err = s.record(ctx, tx, current, "fiscal.inbox.import", out.ID, map[string]any{"document_id": documentID, "provider_organization_id": provider})
	}
	return out, err == nil, err
}

type scanner interface{ Scan(...any) error }

func scanItem(row scanner, v *Item) error {
	return row.Scan(&v.ID, &v.DocumentID, &v.ProviderOrganizationID, &v.XMLUUID, &v.RawSHA256, &v.InvoiceNumber, &v.IssueDate, &v.ProfileID, &v.InvoiceTypeCode, &v.CurrencyCode, &v.PayableAmount, &v.TrustStatus, &v.ReviewStatus, &v.InvoiceID, &v.CreatedBy, &v.CreatedAt, &v.UpdatedAt, &v.RowVersion)
}
func (s *Service) get(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID, lock bool) (Item, error) {
	q := `SELECT id,document_id,provider_organization_id,xml_uuid,encode(raw_sha256,'hex'),invoice_number,issue_date::text,profile_id,invoice_type_code,currency_code,payable_amount,trust_status,review_status,invoice_id,created_by,created_at,updated_at,row_version FROM fiscal.review_inbox WHERE tenant_id=$1 AND id=$2`
	if lock {
		q += " FOR UPDATE"
	}
	var out Item
	err := scanItem(tx.QueryRow(ctx, q, rc.TenantID, id), &out)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, err
	}
	if !allowed(rc, PermissionRead, out.ProviderOrganizationID) {
		return Item{}, ErrNotFound
	}
	if err = s.sourceAllowed(ctx, tx, rc, out.DocumentID); err != nil {
		if errors.Is(err, ErrSource) {
			return Item{}, ErrNotFound
		}
		return Item{}, err
	}
	return out, nil
}
func (s *Service) detail(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, item Item) (Detail, error) {
	d := Detail{Item: item, History: []Event{}}
	rows, err := tx.Query(ctx, `SELECT id,action,previous_invoice_id,invoice_id,actor_id,occurred_at FROM fiscal.review_event WHERE tenant_id=$1 AND inbox_id=$2 ORDER BY occurred_at DESC,id DESC LIMIT 50`, tenantID, item.ID)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Event
		if err = rows.Scan(&e.ID, &e.Action, &e.PreviousInvoiceID, &e.InvoiceID, &e.ActorID, &e.OccurredAt); err != nil {
			return d, err
		}
		d.History = append(d.History, e)
	}
	return d, rows.Err()
}
func (s *Service) Get(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (Detail, error) {
	var out Detail
	err := s.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		item, err := s.get(ctx, tx, current, id, false)
		if err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, rc.TenantID, item)
		return err
	})
	return out, err
}

func parseCursor(s string) (uuid.UUID, error) {
	if s == "" {
		return uuid.Nil, nil
	}
	v, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, ErrInvalid
	}
	return v, nil
}
func (s *Service) List(ctx context.Context, rc identity.RequestContext, f Filter) (Page, error) {
	var out Page
	out.Items = []Item{}
	cursor, err := parseCursor(f.Cursor)
	if err != nil {
		return out, err
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 100 {
		f.Limit = 100
	}
	if f.ReviewStatus != "" && f.ReviewStatus != "UNMATCHED" && f.ReviewStatus != "LINKED_TO_MANUAL_INVOICE" {
		return out, ErrInvalid
	}
	err = s.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		if !current.Has(PermissionRead) {
			return ErrForbidden
		}
		for len(out.Items) < f.Limit+1 {
			rows, err := tx.Query(ctx, `SELECT id,document_id,provider_organization_id,xml_uuid,encode(raw_sha256,'hex'),invoice_number,issue_date::text,profile_id,invoice_type_code,currency_code,payable_amount,trust_status,review_status,invoice_id,created_by,created_at,updated_at,row_version FROM fiscal.review_inbox WHERE tenant_id=$1 AND ($2::uuid IS NULL OR id<$2) AND ($3::uuid IS NULL OR provider_organization_id=$3) AND ($4::text='' OR review_status=$4) ORDER BY id DESC LIMIT 101`, rc.TenantID, nullID(cursor), f.ProviderOrganizationID, f.ReviewStatus)
			if err != nil {
				return err
			}
			count := 0
			batch := make([]Item, 0, 101)
			for rows.Next() {
				var item Item
				if err = scanItem(rows, &item); err != nil {
					break
				}
				count++
				batch = append(batch, item)
			}
			rows.Close()
			if err != nil {
				return err
			}
			if err = rows.Err(); err != nil {
				return err
			}
			for _, item := range batch {
				cursor = item.ID
				if allowed(current, PermissionRead, item.ProviderOrganizationID) {
					if e := s.sourceAllowed(ctx, tx, current, item.DocumentID); e == nil {
						out.Items = append(out.Items, item)
					} else if !errors.Is(e, ErrSource) {
						return e
					}
				}
				if len(out.Items) > f.Limit {
					break
				}
			}
			if count < 101 || len(out.Items) > f.Limit {
				break
			}
		}
		if len(out.Items) > f.Limit {
			out.Items = out.Items[:f.Limit]
			c := out.Items[len(out.Items)-1].ID.String()
			out.NextCursor = &c
		}
		return nil
	})
	return out, err
}
func nullID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
func ParseVersion(v string) (int64, error) {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%w: version", ErrInvalid)
	}
	return n, nil
}
