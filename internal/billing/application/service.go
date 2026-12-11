package application

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/audit"
	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/billing/domain"
	"github.com/celikbros/kapsora/internal/billing/settings"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthdomain "github.com/celikbros/kapsora/internal/health/domain"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/crypto"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// Service implements the invoice use cases.
type Service struct {
	pool                       *pgxpool.Pool
	repo                       Repository
	documentSource             DocumentSourceAuthority
	batches                    BatchRepository
	settlements                SettlementRepository
	claims                     ClaimsPort
	workItems                  WorkItemPort
	entitlements               EntitlementPort
	payments                   PaymentOrderPort
	cipher                     crypto.FieldCipher
	audit                      audit.Recorder
	policyShadow               policyapp.InvoiceObserver
	policyResolver             policyapp.InvoicePolicyResolver
	batchPolicyObserver        policyapp.BatchObserver
	batchCountPolicyResolver   policyapp.BatchCountPolicyResolver
	batchEligibilityResolver   policyapp.BatchEligibilityResolver
	coupledBatchPolicyResolver policyapp.CoupledBatchPolicyResolver
	monthlyCountResolver       policyapp.MonthlyCountResolver
	batchEligibilityRecorder   policyapp.BatchEligibilityProofRecorder
	batchGrouping              BatchGroupingPort
	financePolicyResolver      policyapp.FinancePolicyResolver
	financeObserver            policyapp.FinanceObserver
	cursors                    *httpx.CursorCodec
	logger                     *slog.Logger
	now                        func() time.Time
	refreshContextTx           func(context.Context, pgx.Tx, identity.RequestContext) (identity.RequestContext, error)
}

// Deps are the collaborators of the service.
type Deps struct {
	Pool *pgxpool.Pool
	Repo Repository
	// RefreshContextTx reloads current grants after a document graph wait in
	// the same transaction, before business rows and audit are touched.
	RefreshContextTx func(context.Context, pgx.Tx, identity.RequestContext) (identity.RequestContext, error)
	// DocumentSource authorizes a non-null invoice image against the caller's
	// current document.link scope. Nil fails closed on document-bearing commands.
	DocumentSource DocumentSourceAuthority
	// Batches is the icmal's own persistence. A process wired without it serves the invoice
	// and refuses every batch command, which is the honest behaviour of a process that was
	// never given one.
	Batches BatchRepository
	// Settlements is WP-I7-04's persistence: the settlement, its payment records and the
	// member's reimbursement. A process wired without it serves the invoice and the icmal and
	// refuses every settlement command, which is the honest behaviour of a process that was
	// never given one.
	Settlements SettlementRepository
	// Claims is the claim module's INVOICED transition and the way back. It runs inside this
	// package's transaction. The default refuses, which is the honest behaviour of a process
	// that was never given one.
	Claims ClaimsPort
	// WorkItems is WP-I4-03's queue, written from this side of the boundary. The default
	// raises nothing, which is the right answer for a tenant that has configured no queue.
	WorkItems WorkItemPort
	// Entitlements is the member's wallet (WP-I2-03's ledger). The default refuses, because a
	// reimbursement approved without a consumption is money paid out of a wallet nobody
	// debited.
	Entitlements EntitlementPort
	// Payments is the payment adapter of M9. The default records the order and does nothing
	// else, which is exactly what a platform that transfers no money should do.
	Payments PaymentOrderPort
	// Cipher is the platform's field cipher, the same one `party.person_identifier` is written
	// through. It is required for the reimbursement and for nothing else: an IBAN reaches the
	// database as this cipher's envelope or it does not reach it at all.
	Cipher crypto.FieldCipher
	Audit  audit.Recorder
	// PolicyShadow observes published invoice policy within the existing transaction.
	// Nil preserves the legacy-only behavior for callers that have not installed it.
	PolicyShadow policyapp.InvoiceObserver
	// PolicyResolver supplies the actual invoice gate inputs in production.
	// Nil is an explicit compatibility path for older test constructors.
	PolicyResolver policyapp.InvoicePolicyResolver
	// BatchPolicyObserver compares published batch policy inside the command transaction.
	// Nil keeps the legacy settings as the sole batch authority.
	BatchPolicyObserver policyapp.BatchObserver
	// BatchCountPolicyResolver supplies the activated grouped count gate.
	// Nil preserves focused legacy test constructors.
	BatchCountPolicyResolver   policyapp.BatchCountPolicyResolver
	BatchEligibilityResolver   policyapp.BatchEligibilityResolver
	CoupledBatchPolicyResolver policyapp.CoupledBatchPolicyResolver
	MonthlyCountResolver       policyapp.MonthlyCountResolver
	BatchEligibilityRecorder   policyapp.BatchEligibilityProofRecorder
	BatchGrouping              BatchGroupingPort
	// FinancePolicyResolver supplies activated threshold and duplicate-window fields.
	FinancePolicyResolver policyapp.FinancePolicyResolver
	// FinanceObserver records optional legacy comparison evidence for inactive fields.
	FinanceObserver policyapp.FinanceObserver
	// Cursors may be nil in a process that never pages.
	Cursors *httpx.CursorCodec
	Logger  *slog.Logger
	// Now defaults to time.Now; tests pin it so a submitted_at is deterministic.
	Now func() time.Time
}

// New validates the dependencies.
func New(d Deps) (*Service, error) {
	if d.Pool == nil || d.Repo == nil {
		return nil, errors.New("billing: pool and repository are required")
	}
	if d.Claims == nil {
		d.Claims = NoClaims{}
	}
	if d.WorkItems == nil {
		d.WorkItems = NoWorkItems{}
	}
	if d.Entitlements == nil {
		d.Entitlements = NoEntitlements{}
	}
	if d.Payments == nil {
		d.Payments = RecordingPaymentOrders{}
	}
	if d.Audit == nil {
		d.Audit = audit.NopRecorder{}
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{
		pool: d.Pool, repo: d.Repo, documentSource: d.DocumentSource,
		refreshContextTx: d.RefreshContextTx,
		batches:          d.Batches, settlements: d.Settlements,
		claims: d.Claims, workItems: d.WorkItems, entitlements: d.Entitlements,
		payments: d.Payments, cipher: d.Cipher, audit: d.Audit, policyShadow: d.PolicyShadow,
		policyResolver:             d.PolicyResolver,
		batchPolicyObserver:        d.BatchPolicyObserver,
		batchCountPolicyResolver:   d.BatchCountPolicyResolver,
		batchEligibilityResolver:   d.BatchEligibilityResolver,
		coupledBatchPolicyResolver: d.CoupledBatchPolicyResolver,
		monthlyCountResolver:       d.MonthlyCountResolver,
		batchEligibilityRecorder:   d.BatchEligibilityRecorder,
		batchGrouping:              d.BatchGrouping,
		financePolicyResolver:      d.FinancePolicyResolver,
		financeObserver:            d.FinanceObserver,
		cursors:                    d.Cursors, logger: d.Logger, now: d.Now,
	}, nil
}

// withTx runs fn inside a tenant-bound transaction.
func (s *Service) withTx(ctx context.Context, rc identity.RequestContext,
	fn func(ctx context.Context, tx pgx.Tx) error,
) error {
	return db.WithTenantTx(ctx, s.pool,
		db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, fn)
}

func (s *Service) withBatchSubmitTx(ctx context.Context, rc identity.RequestContext, fn func(context.Context, pgx.Tx) error) error {
	if s.coupledBatchPolicyResolver == nil {
		return s.withTx(ctx, rc, fn)
	}
	return db.WithTenantTxOptions(ctx, s.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID},
		pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, fn)
}

// paging decodes the cursor and clamps the limit; the repository is asked for one row more
// than the page size so the caller learns whether a next page exists.
func (s *Service) paging(cursor string, limit int) (after *httpx.Cursor, pageSize int, err error) {
	decoded, hasCursor, err := s.cursors.Decode(cursor)
	if err != nil {
		return nil, 0, err
	}
	pageSize = httpx.ClampLimit(limit)
	if hasCursor {
		after = &decoded
	}
	return after, pageSize, nil
}

// settingsFor reads the tenant's tolerance and image policy inside the caller's transaction.
func (s *Service) settingsFor(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (settings.Values, error) {
	return settings.Load(ctx, tx, tenantID)
}

// projectionFor is the one place this package decides what a caller may see, and it decides
// it by asking WP-I5-01's own rule rather than by having a rule of its own.
//
// The sensitivity is STANDARD, always. An invoice hangs off no episode of care: what is
// clinical about it is the line description of the claims it covers, which v1.2 §2.11 marks as
// possibly clinical, and possibly clinical is clinical. A caller holding `health.clinical.read`
// reads it; the sponsor's HR user, who deliberately does not hold it, does not — and neither
// does a payer's finance user, who has no reason to.
//
// There is no purpose header and no access event, because a STANDARD record needs neither:
// the sensitive path of WP-I5-01 is about a case marked sensitive, and an invoice is not one.
func projectionFor(rc identity.RequestContext, invoice InvoiceRecord) Projection {
	decision, err := healthapp.DecideProjection(rc, healthdomain.SensitivityStandard,
		healthapp.AccessRequest{}, healthapp.ClinicalResource{
			ProviderOrganizationID: &invoice.ProviderOrganizationID,
		})
	if err != nil {
		// DecideProjection errors only on the sensitive path, which STANDARD never reaches.
		// The safe reading of an impossible error is the narrower projection.
		return ProjectionFinancial
	}
	return decision.Projection
}

// checkBatchCreateScope uses the grant that actually carries batch.create. An
// unrelated permission's organization scope cannot widen this command.
func checkBatchCreateScope(rc identity.RequestContext, organizationID uuid.UUID) error {
	return checkBillingOperationScope(rc, PermissionBatchCreate, organizationID)
}

func checkBillingOperationScope(rc identity.RequestContext, permission string, organizationID uuid.UUID) error {
	if !rc.CanActForOrganization(permission, organizationID) {
		return ErrProviderScope
	}
	return nil
}

// billingOperationReadScope keeps a correction source hidden from organization-
// scoped callers while a genuine tenant grant may compare any same-tenant source.
// Callers first establish authority for their requested provider.
func billingOperationReadScope(rc identity.RequestContext, permission string, providerID uuid.UUID) Scope {
	for _, grantScope := range rc.PermissionScopes[permission] {
		if grantScope.Type == "TENANT" && !grantScope.ID.Valid && grantScope.ID.UUID == uuid.Nil {
			return Scope{}
		}
	}
	return Scope{OrganizationIDs: []uuid.UUID{providerID}}
}

// billingPermissionReadScope limits a lookup by ID to providers on grants that
// carry this operation's permission. An absent or malformed grant sees no rows.
func billingPermissionReadScope(rc identity.RequestContext, permission string) Scope {
	ids := make([]uuid.UUID, 0)
	if !rc.Has(permission) {
		return Scope{OrganizationIDs: ids}
	}
	seen := make(map[uuid.UUID]struct{})
	for _, grantScope := range rc.PermissionScopes[permission] {
		switch grantScope.Type {
		case "TENANT":
			if !grantScope.ID.Valid && grantScope.ID.UUID == uuid.Nil {
				return Scope{}
			}
		case "ORGANIZATION":
			if !grantScope.ID.Valid || grantScope.ID.UUID == uuid.Nil {
				continue
			}
			if _, exists := seen[grantScope.ID.UUID]; !exists {
				seen[grantScope.ID.UUID] = struct{}{}
				ids = append(ids, grantScope.ID.UUID)
			}
		}
	}
	return Scope{OrganizationIDs: ids}
}

// record writes one business audit row.
//
// Everything that reaches a detail map here is an id, a code, a count, a status or an exact
// decimal. The provider's tax identity never does — not the number, which this package never
// holds, and not the hash, which is a stable identifier of a taxpayer across every tenant and
// therefore exactly the thing an audit log must not correlate on.
func (s *Service) record(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	action string, invoiceID uuid.UUID, detail map[string]any,
) error {
	return s.audit.Record(ctx, tx, audit.Event{
		TenantID: nullUUID(rc.TenantID), ActorID: nullUUID(rc.Principal.ActorID),
		MembershipID: nullUUID(rc.MembershipID), Category: audit.CategoryBusiness,
		ActionCode: action, ResourceType: domain.AggregateInvoice,
		ResourceID: nullUUID(invoiceID), Outcome: audit.OutcomeSuccess, Detail: detail,
	})
}

// buildView assembles the invoice a caller reads: the header, its allocations, the sum of the
// active ones and the gap between that sum and what the invoice bills — all projected.
//
// The total is summed here, in Go, in exact decimals, from the rows themselves. The list
// endpoint sums the same figure in SQL because a page of fifty invoices would otherwise be
// fifty extra reads, and a test compares the two: two sums are two answers unless something
// makes them agree.
func buildView(ctx context.Context, rec InvoiceRecord, rows []AllocationRecord, p Projection) InvoiceView {
	idempotency.RecordClinicalAuthority(ctx, idempotency.ClinicalAuthority{
		Kind: "INVOICE", ResourceID: rec.ID, ProviderOrganizationID: &rec.ProviderOrganizationID,
		Projection: string(p),
	})
	total := zero()
	for _, row := range rows {
		if !row.Active {
			continue
		}
		total = total.Add(quantityOrZero(row.AllocatedAmount))
	}
	payable := quantityOrZero(rec.PayableAmount)
	return InvoiceView{
		Projection: p, Invoice: rec, Allocations: projectAllocations(rows, p),
		AllocationTotal: total.String(), AllocationDifference: payable.Sub(total).String(),
	}
}

// invoiceCursor is the keyset position of a row on the (created_at DESC, id DESC) order.
func invoiceCursor(r InvoiceSummaryRecord) httpx.Cursor {
	return httpx.Cursor{CreatedAt: r.CreatedAt, ID: r.ID}
}

func nullUUID(id uuid.UUID) uuid.NullUUID {
	return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil}
}

func actorPtr(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// timeRef is the service clock's moment as a create row carries it, in UTC.
func timeRef(t time.Time) *time.Time {
	t = t.UTC()
	return &t
}

// fieldError builds a one-field validation error.
func fieldError(field, code, message string) error {
	ve := &domain.ValidationError{}
	ve.Add(field, code, message)
	return ve
}

// quantityOrZero parses an exact decimal that the database produced, treating an unreadable
// one as zero. Nothing that reaches it can fail: every money column is numeric(20,6) rendered
// by `trim_scale(...)::text`.
func quantityOrZero(raw string) benefitdomain.Quantity {
	value, err := benefitdomain.ParseQuantity(raw)
	if err != nil {
		return zero()
	}
	return value
}

// zero is the exact decimal zero, spelled once.
func zero() benefitdomain.Quantity { return benefitdomain.ZeroQuantity() }
