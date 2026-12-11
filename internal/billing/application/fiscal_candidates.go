package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
)

var ErrFiscalCandidateCursor = errors.New("billing: invalid fiscal candidate cursor")
var ErrFiscalCandidateStale = errors.New("billing: fiscal candidate cursor is stale")
var ErrFiscalCandidateAuthority = errors.New("billing: fiscal candidate read denied")

// FiscalCandidateQuery is supplied only after the fiscal inbox has rechecked
// its own current grants and source. Billing owns the invoice read predicate.
type FiscalCandidateQuery struct {
	InboxID, ProviderOrganizationID                         uuid.UUID
	InboxRowVersion                                         int64
	InvoiceNumber, InvoiceDate, CurrencyCode, PayableAmount string
	LinkedInvoiceID                                         *uuid.UUID
	Cursor                                                  string
	Limit                                                   int
}
type FiscalCandidate struct {
	ID                  uuid.UUID `json:"id"`
	RowVersion          int64     `json:"rowVersion"`
	InvoiceNumber       string    `json:"invoiceNumber"`
	InvoiceDate         string    `json:"invoiceDate"`
	CurrencyCode        string    `json:"currencyCode"`
	PayableAmount       string    `json:"payableAmount"`
	NumberMatches       bool      `json:"numberMatches"`
	DateMatches         bool      `json:"dateMatches"`
	AlreadyLinked       bool      `json:"alreadyLinked"`
	AssociationEligible bool      `json:"associationEligible"`
	CreatedAt           time.Time `json:"-"`
}
type FiscalCandidatePage struct {
	Items           []FiscalCandidate `json:"items"`
	Multiplicity    string            `json:"multiplicity"`
	InboxRowVersion int64             `json:"inboxRowVersion"`
	NextCursor      *string           `json:"nextCursor"`
}
type FiscalCandidatePosition struct {
	CreatedAt time.Time
	ID        uuid.UUID
}
type FiscalCandidateRepository interface {
	ListFiscalCandidates(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, scope Scope, q FiscalCandidateQuery, after *FiscalCandidatePosition, pageSize int) ([]FiscalCandidate, int, error)
}
type fiscalCandidateCursor struct {
	Version                                                 int       `json:"v"`
	Tenant                                                  uuid.UUID `json:"tenant"`
	Inbox                                                   uuid.UUID `json:"inbox"`
	Provider                                                uuid.UUID `json:"provider"`
	InboxRowVersion                                         int64     `json:"inboxVersion"`
	InvoiceNumber, InvoiceDate, CurrencyCode, PayableAmount string
	LinkedInvoiceID                                         *uuid.UUID
	Limit                                                   int
	CreatedAt                                               time.Time
	ID                                                      uuid.UUID
}

func (s *Service) fiscalCandidatePosition(raw string, rc identity.RequestContext, q FiscalCandidateQuery) (*FiscalCandidatePosition, error) {
	if raw == "" {
		return nil, nil
	}
	if s.cursors == nil {
		return nil, ErrFiscalCandidateCursor
	}
	bytes, err := s.cursors.DecodeBound(raw)
	if err != nil {
		return nil, ErrFiscalCandidateCursor
	}
	var c fiscalCandidateCursor
	if err = json.Unmarshal(bytes, &c); err != nil {
		return nil, ErrFiscalCandidateCursor
	}
	if c.Version != 1 || c.Tenant != rc.TenantID || c.Inbox != q.InboxID || c.Provider != q.ProviderOrganizationID || c.InvoiceNumber != q.InvoiceNumber || c.InvoiceDate != q.InvoiceDate || c.CurrencyCode != q.CurrencyCode || c.PayableAmount != q.PayableAmount || c.Limit != q.Limit || c.ID == uuid.Nil || c.CreatedAt.IsZero() {
		return nil, ErrFiscalCandidateCursor
	}
	if c.InboxRowVersion != q.InboxRowVersion {
		return nil, ErrFiscalCandidateStale
	}
	if (c.LinkedInvoiceID == nil) != (q.LinkedInvoiceID == nil) || c.LinkedInvoiceID != nil && *c.LinkedInvoiceID != *q.LinkedInvoiceID {
		return nil, ErrFiscalCandidateCursor
	}
	return &FiscalCandidatePosition{CreatedAt: c.CreatedAt, ID: c.ID}, nil
}
func (s *Service) encodeFiscalCandidateCursor(rc identity.RequestContext, q FiscalCandidateQuery, last FiscalCandidate) string {
	c := fiscalCandidateCursor{Version: 1, Tenant: rc.TenantID, Inbox: q.InboxID, Provider: q.ProviderOrganizationID, InboxRowVersion: q.InboxRowVersion, InvoiceNumber: q.InvoiceNumber, InvoiceDate: q.InvoiceDate, CurrencyCode: q.CurrencyCode, PayableAmount: q.PayableAmount, LinkedInvoiceID: q.LinkedInvoiceID, Limit: q.Limit, CreatedAt: last.CreatedAt, ID: last.ID}
	bytes, _ := json.Marshal(c)
	return s.cursors.EncodeBound(bytes)
}

// FiscalInvoiceCandidatesTx uses the caller's already graph-locked tenant
// transaction. Invoice scope is established from the current invoice.read grant
// and applied in SQL before both the global multiplicity probe and page.
func (s *Service) FiscalInvoiceCandidatesTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, q FiscalCandidateQuery) (FiscalCandidatePage, error) {
	out := FiscalCandidatePage{Items: []FiscalCandidate{}, InboxRowVersion: q.InboxRowVersion, Multiplicity: "NONE"}
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > 50 || q.InboxID == uuid.Nil || q.ProviderOrganizationID == uuid.Nil || q.InboxRowVersion < 1 || q.CurrencyCode == "" || q.PayableAmount == "" {
		return out, ErrFiscalCandidateCursor
	}
	if !rc.CanActForOrganization(PermissionRead, q.ProviderOrganizationID) {
		return out, ErrFiscalCandidateAuthority
	}
	after, err := s.fiscalCandidatePosition(q.Cursor, rc, q)
	if err != nil {
		return out, err
	}
	repo, ok := s.repo.(FiscalCandidateRepository)
	if !ok {
		return out, errors.New("billing: fiscal candidate repository unavailable")
	}
	rows, count, err := repo.ListFiscalCandidates(ctx, tx, rc.TenantID, billingPermissionReadScope(rc, PermissionRead), q, after, q.Limit+1)
	if err != nil {
		return out, err
	}
	switch {
	case count == 1:
		out.Multiplicity = "ONE"
	case count >= 2:
		out.Multiplicity = "MANY"
	}
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
		cursor := s.encodeFiscalCandidateCursor(rc, q, rows[len(rows)-1])
		out.NextCursor = &cursor
	}
	manage := rc.CanActForOrganization(PermissionManage, q.ProviderOrganizationID)
	for i := range rows {
		rows[i].AssociationEligible = rows[i].NumberMatches && rows[i].DateMatches && manage && !rows[i].AlreadyLinked
	}
	out.Items = rows
	return out, nil
}
