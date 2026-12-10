package application_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

const xmlFixture = `<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2" xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2" xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2"><cbc:ID>FIS2026001</cbc:ID><cbc:UUID>00000000-0000-4000-8000-000000000123</cbc:UUID><cbc:IssueDate>2026-11-11</cbc:IssueDate><cbc:DocumentCurrencyCode>TRY</cbc:DocumentCurrencyCode><cac:LegalMonetaryTotal><cbc:PayableAmount currencyID="TRY">12.3400</cbc:PayableAmount></cac:LegalMonetaryTotal></Invoice>`

type source struct {
	raw     []byte
	visible bool
	blocked map[uuid.UUID]bool
}

func (s *source) FiscalSourceOpenBytes(_ context.Context, _ identity.RequestContext, id uuid.UUID, _ int64) ([]byte, error) {
	if s.blocked[id] {
		return nil, fiscal.ErrSource
	}
	return s.raw, nil
}
func (s *source) FiscalSourceAllowedTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID) (bool, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM document.object WHERE tenant_id=$1 AND id=$2)`, rc.TenantID, id).Scan(&exists); err != nil {
		return false, err
	}
	return s.visible && exists && !s.blocked[id], nil
}

func testRC(tenant, actor, provider uuid.UUID) identity.RequestContext {
	p := map[string]struct{}{}
	scopes := map[string][]identity.Scope{}
	for _, code := range []string{fiscal.PermissionRead, fiscal.PermissionImport, fiscal.PermissionMatch, fiscal.PermissionInvoiceRead, fiscal.PermissionInvoiceManage} {
		p[code] = struct{}{}
		scopes[code] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: provider, Valid: true}}}
	}
	return identity.RequestContext{TenantID: tenant, Principal: identity.Principal{ActorID: actor}, App: identity.AppBackoffice, Permissions: p, PermissionScopes: scopes}
}

func TestReviewInboxImportAssociationAndDisclosure(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("FIS" + uuid.NewString()[:6])
	actor := h.CreateActor("fis-"+uuid.NewString()[:8], "Fiscal tester")
	h.CreateMembership(tenant, actor)
	provider := h.CreateTenantOrganization(tenant, "Fiscal provider", "PROVIDER")
	other := h.CreateTenantOrganization(tenant, "Other provider", "PROVIDER")
	var documentID, invoiceID, otherInvoice uuid.UUID
	ctx := context.Background()
	objectKey := "fiscal/" + uuid.NewString()
	rawHash := sha256.Sum256([]byte(xmlFixture))
	err := h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'fiscal.xml','application/xml',$4,$5,'secure','CLEAN') RETURNING id`, tenant, provider, objectKey, len(xmlFixture), rawHash[:]).Scan(&documentID)
	if err != nil {
		t.Fatal(err)
	}
	addInvoice := func(p uuid.UUID, num string) *uuid.UUID {
		t.Helper()
		var id uuid.UUID
		err := h.Admin.QueryRow(ctx, `INSERT INTO billing.invoice(tenant_id,provider_organization_id,invoice_number,invoice_date,fiscal_year,provider_tax_id_hash,currency_code,line_extension_amount,tax_amount,payable_amount,created_by) VALUES($1,$2,$3,'2026-11-11',2026,sha256('synthetic'::bytea),'TRY',12.34,0,12.34,$4) RETURNING id`, tenant, p, num, actor).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return &id
	}
	invoiceID = *addInvoice(provider, "FIS2026001")
	otherInvoice = *addInvoice(other, "FIS2026001")
	src := &source{raw: []byte(xmlFixture), visible: true, blocked: map[uuid.UUID]bool{}}
	refresh := func(_ context.Context, _ pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		return rc, nil
	}
	codec, err := httpx.NewCursorCodec([]byte("fiscal-candidate-native-test-key"))
	if err != nil {
		t.Fatal(err)
	}
	billingSvc, err := billingapp.New(billingapp.Deps{Pool: h.App, Repo: billingpg.New(), Cursors: codec})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := fiscal.New(h.App, src, refresh, auditpg.New(), billingSvc)
	if err != nil {
		t.Fatal(err)
	}
	rc := testRC(tenant, actor, provider)
	item, created, err := svc.Import(ctx, rc, documentID, provider)
	if err != nil || !created || item.TrustStatus != "PARSED_UNVERIFIED" {
		t.Fatalf("import: %v %+v", err, item)
	}
	same, created, err := svc.Import(ctx, rc, documentID, provider)
	if err != nil || created || same.ID != item.ID {
		t.Fatalf("idempotent: %v", err)
	}
	if err := svc.CheckStoredImportResultAccess(ctx, rc, documentID, provider); err != nil {
		t.Fatalf("stored result current access: %v", err)
	}
	// A second logical upload of identical bytes is idempotent, and its replay
	// must check both the newly submitted alias and the original retained source.
	var duplicateDocument uuid.UUID
	if err = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status,duplicate_of_object_id) VALUES($1,$2,$3,'fiscal-copy.xml','application/xml',$4,$5,'secure','CLEAN',$6) RETURNING id`, tenant, provider, objectKey, len(xmlFixture), rawHash[:], documentID).Scan(&duplicateDocument); err != nil {
		t.Fatal(err)
	}
	dup, created, err := svc.Import(ctx, rc, duplicateDocument, provider)
	if err != nil || created || dup.ID != item.ID || dup.DocumentID != documentID {
		t.Fatalf("duplicate logical source: %v %+v", err, dup)
	}
	if err = svc.CheckStoredImportResultAccess(ctx, rc, duplicateDocument, provider); err != nil {
		t.Fatalf("duplicate replay: %v", err)
	}
	src.blocked[documentID] = true
	if _, _, err = svc.Import(ctx, rc, duplicateDocument, provider); !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("hidden original duplicate: %v", err)
	}
	if err = svc.CheckStoredImportResultAccess(ctx, rc, duplicateDocument, provider); !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("hidden original replay: %v", err)
	}
	delete(src.blocked, documentID)
	src.blocked[duplicateDocument] = true
	if _, _, err = svc.Import(ctx, rc, duplicateDocument, provider); !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("hidden submitted duplicate: %v", err)
	}
	if err = svc.CheckStoredImportResultAccess(ctx, rc, duplicateDocument, provider); !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("hidden submitted replay: %v", err)
	}
	delete(src.blocked, duplicateDocument)
	var unownedDocument uuid.UUID
	if err = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status,duplicate_of_object_id) VALUES($1,$2,'unowned.xml','application/xml',$3,$4,'secure','CLEAN',$5) RETURNING id`, tenant, objectKey, len(xmlFixture), rawHash[:], documentID).Scan(&unownedDocument); err != nil {
		t.Fatal(err)
	}
	if _, _, err = svc.Import(ctx, rc, unownedDocument, provider); !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("unowned source: %v", err)
	}
	src.visible = false
	if err := svc.CheckStoredImportResultAccess(ctx, rc, documentID, provider); !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("revoked source replay: %v", err)
	}
	src.visible = true
	noImport := rc
	noImport.Permissions = map[string]struct{}{}
	if err := svc.CheckStoredImportResultAccess(ctx, noImport, documentID, provider); !errors.Is(err, fiscal.ErrForbidden) {
		t.Fatalf("revoked import replay: %v", err)
	}
	if _, _, err = svc.Import(ctx, testRC(tenant, actor, other), documentID, other); !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("provider change: %v", err)
	}
	for i := 0; i < 5; i++ {
		addInvoice(provider, "OTHER-FIS-"+string(rune('A'+i)))
	}
	firstPage, err := svc.ListInvoiceCandidates(ctx, rc, item.ID, "", 3)
	if err != nil || firstPage.Multiplicity != "MANY" || len(firstPage.Items) != 3 || firstPage.NextCursor == nil {
		t.Fatalf("candidate first page: %v %+v", err, firstPage)
	}
	seenCandidates := map[uuid.UUID]bool{}
	eligibleCount := 0
	page := firstPage
	for {
		for _, candidate := range page.Items {
			if seenCandidates[candidate.ID] {
				t.Fatal("duplicate candidate across pages")
			}
			seenCandidates[candidate.ID] = true
			if candidate.AssociationEligible {
				eligibleCount++
				if candidate.ID != invoiceID || !candidate.NumberMatches || !candidate.DateMatches {
					t.Fatalf("wrong eligible candidate: %+v", candidate)
				}
			} else if candidate.ID != invoiceID && candidate.NumberMatches {
				t.Fatalf("wrong number match: %+v", candidate)
			}
		}
		if page.NextCursor == nil {
			break
		}
		page, err = svc.ListInvoiceCandidates(ctx, rc, item.ID, *page.NextCursor, 3)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seenCandidates) != 6 || eligibleCount != 1 || seenCandidates[otherInvoice] {
		t.Fatalf("candidate scope/count: rows=%d eligible=%d other=%v", len(seenCandidates), eligibleCount, seenCandidates[otherInvoice])
	}
	if _, err = svc.ListInvoiceCandidates(ctx, rc, item.ID, *firstPage.NextCursor, 2); !errors.Is(err, billingapp.ErrFiscalCandidateCursor) {
		t.Fatalf("changed query cursor: %v", err)
	}
	wrongRead := testRC(tenant, actor, provider)
	wrongRead.PermissionScopes[billingapp.PermissionRead] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: other, Valid: true}}}
	if _, err = svc.ListInvoiceCandidates(ctx, wrongRead, item.ID, "", 3); !errors.Is(err, billingapp.ErrFiscalCandidateAuthority) {
		t.Fatalf("other-provider invoice.read scope: %v", err)
	}
	wrongManage := testRC(tenant, actor, provider)
	wrongManage.PermissionScopes[billingapp.PermissionManage] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: other, Valid: true}}}
	managedPage, err := svc.ListInvoiceCandidates(ctx, wrongManage, item.ID, "", 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range managedPage.Items {
		if candidate.AssociationEligible {
			t.Fatal("unrelated invoice.manage enabled candidate")
		}
	}
	src.visible = false
	if _, err = svc.ListInvoiceCandidates(ctx, rc, item.ID, "", 3); !errors.Is(err, fiscal.ErrNotFound) {
		t.Fatalf("revoked source candidate page: %v", err)
	}
	src.visible = true
	// The candidate response is advisory. A lifecycle change before PUT must
	// be rejected by the association command's locked current-invoice check.
	if _, err = h.Admin.Exec(ctx, `UPDATE billing.invoice SET status='SUBMITTED',submitted_at=clock_timestamp() WHERE id=$1`, invoiceID); err != nil {
		t.Fatal(err)
	}
	var invoiceVersion int64
	if err = h.Admin.QueryRow(ctx, `SELECT row_version FROM billing.invoice WHERE id=$1`, invoiceID).Scan(&invoiceVersion); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Link(ctx, rc, item.ID, item.RowVersion, invoiceID, invoiceVersion, nil); !errors.Is(err, fiscal.ErrInvoice) {
		t.Fatalf("non-draft after candidate: %v", err)
	}
	if _, err = h.Admin.Exec(ctx, `UPDATE billing.invoice SET status='DRAFT',submitted_at=NULL WHERE id=$1`, invoiceID); err != nil {
		t.Fatal(err)
	}
	if err = h.Admin.QueryRow(ctx, `SELECT row_version FROM billing.invoice WHERE id=$1`, invoiceID).Scan(&invoiceVersion); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Link(ctx, rc, item.ID, item.RowVersion, otherInvoice, 1, nil); !errors.Is(err, fiscal.ErrInvoice) {
		t.Fatalf("wrong provider invoice: %v", err)
	}
	linked, err := svc.Link(ctx, rc, item.ID, item.RowVersion, invoiceID, invoiceVersion, nil)
	if err != nil || linked.Item.InvoiceID == nil || *linked.Item.InvoiceID != invoiceID || len(linked.History) != 1 {
		t.Fatalf("link: %v %+v", err, linked)
	}
	var versionAfterLink int64
	var sourceAfterLink, statusAfterLink, amountAfterLink string
	var eDocumentAfterLink *uuid.UUID
	if err = h.Admin.QueryRow(ctx, `SELECT row_version,source,status,payable_amount::text,edocument_id FROM billing.invoice WHERE id=$1`, invoiceID).Scan(&versionAfterLink, &sourceAfterLink, &statusAfterLink, &amountAfterLink, &eDocumentAfterLink); err != nil {
		t.Fatal(err)
	}
	if versionAfterLink != invoiceVersion || sourceAfterLink != "MANUAL" || statusAfterLink != "DRAFT" || amountAfterLink != "12.340000" || eDocumentAfterLink != nil {
		t.Fatalf("association changed invoice: version=%d source=%s status=%s amount=%s edocument=%v", versionAfterLink, sourceAfterLink, statusAfterLink, amountAfterLink, eDocumentAfterLink)
	}
	if _, err = svc.ListInvoiceCandidates(ctx, rc, item.ID, *firstPage.NextCursor, 3); !errors.Is(err, billingapp.ErrFiscalCandidateStale) {
		t.Fatalf("stale inbox cursor: %v", err)
	}
	linkedPage, err := svc.ListInvoiceCandidates(ctx, rc, item.ID, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range linkedPage.Items {
		if candidate.ID == invoiceID && (!candidate.AlreadyLinked || candidate.AssociationEligible) {
			t.Fatalf("linked candidate state: %+v", candidate)
		}
	}
	// A draft's header may change after linking. A replacement must account for
	// the current version of both affected invoices.
	if _, err = h.Admin.Exec(ctx, `UPDATE billing.invoice SET invoice_number='OLD-FIS-001' WHERE id=$1`, invoiceID); err != nil {
		t.Fatal(err)
	}
	var oldVersion int64
	if err = h.Admin.QueryRow(ctx, `SELECT row_version FROM billing.invoice WHERE id=$1`, invoiceID).Scan(&oldVersion); err != nil {
		t.Fatal(err)
	}
	replacement := *addInvoice(provider, "FIS2026001")
	if _, err = svc.Link(ctx, rc, item.ID, linked.Item.RowVersion, replacement, 1, nil); !errors.Is(err, fiscal.ErrInvalid) {
		t.Fatalf("missing previous version: %v", err)
	}
	stale := oldVersion - 1
	if _, err = svc.Link(ctx, rc, item.ID, linked.Item.RowVersion, replacement, 1, &stale); !errors.Is(err, fiscal.ErrVersion) {
		t.Fatalf("stale previous version: %v", err)
	}
	replaced, err := svc.Link(ctx, rc, item.ID, linked.Item.RowVersion, replacement, 1, &oldVersion)
	if err != nil || replaced.Item.InvoiceID == nil || *replaced.Item.InvoiceID != replacement || len(replaced.History) != 2 {
		t.Fatalf("replace: %v %+v", err, replaced)
	}
	if _, err = svc.Unlink(ctx, rc, item.ID, item.RowVersion, 1); !errors.Is(err, fiscal.ErrVersion) {
		t.Fatalf("stale inbox: %v", err)
	}
	unlinked, err := svc.Unlink(ctx, rc, item.ID, replaced.Item.RowVersion, 1)
	if err != nil || unlinked.Item.InvoiceID != nil || len(unlinked.History) != 3 {
		t.Fatalf("unlink: %v %+v", err, unlinked)
	}
	var edges int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.invoice_protection WHERE tenant_id=$1 AND object_id=$2 AND invoice_id=$3`, tenant, documentID, invoiceID).Scan(&edges); err != nil || edges != 1 {
		t.Fatalf("retained edge: %d %v", edges, err)
	}
	src.visible = false
	inboxPage, err := svc.List(ctx, rc, fiscal.Filter{})
	if err != nil || len(inboxPage.Items) != 0 {
		t.Fatalf("hidden list: %v %+v", err, inboxPage)
	}
	if _, err = svc.Get(ctx, rc, item.ID); !errors.Is(err, fiscal.ErrNotFound) {
		t.Fatalf("hidden detail: %v", err)
	}
	// SQL and audit storage contain no XML party ID or reference text.
	var stored string
	if err = h.Admin.QueryRow(ctx, `SELECT row_to_json(r)::text FROM fiscal.review_inbox r WHERE id=$1`, item.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "PartyIdentification") || strings.Contains(stored, "ORDER-SYN") {
		t.Fatal("raw XML escaped into projection")
	}
	// More than six fractional digits must survive intake exactly; a fixed
	// numeric(20,6) column would silently round the source evidence.
	var preciseDocument uuid.UUID
	preciseRaw := strings.Replace(strings.Replace(xmlFixture, "000000000123", "000000000124", 1), "12.3400", "12.3400007", 1)
	preciseHash := sha256.Sum256([]byte(preciseRaw))
	if err = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'precise.xml','application/xml',$4,$5,'secure','CLEAN') RETURNING id`, tenant, provider, "fiscal/"+uuid.NewString(), len(preciseRaw), preciseHash[:]).Scan(&preciseDocument); err != nil {
		t.Fatal(err)
	}
	src.raw = []byte(preciseRaw)
	src.visible = true
	precise, _, err := svc.Import(ctx, rc, preciseDocument, provider)
	if err != nil || precise.PayableAmount != "12.3400007" {
		t.Fatalf("exact source amount: %v %q", err, precise.PayableAmount)
	}
	if _, err = h.Admin.Exec(ctx, `INSERT INTO billing.invoice(tenant_id,provider_organization_id,invoice_number,invoice_date,fiscal_year,provider_tax_id_hash,currency_code,line_extension_amount,tax_amount,payable_amount,created_by) VALUES($1,$2,'PRECISE-OTHER','2026-11-11',2026,sha256('synthetic'::bytea),'TRY',12.3400007,0,12.3400007,$3)`, tenant, other, actor); err != nil {
		t.Fatal(err)
	}
	precisePage, err := svc.ListInvoiceCandidates(ctx, rc, precise.ID, "", 20)
	if err != nil || precisePage.Multiplicity != "NONE" || len(precisePage.Items) != 0 {
		t.Fatalf("exact decimal candidates: %v %+v", err, precisePage)
	}
	var events int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND action_code IN ('fiscal.inbox.import','fiscal.inbox.link','fiscal.inbox.replace','fiscal.inbox.unlink')`, tenant).Scan(&events); err != nil || events != 5 {
		t.Fatalf("transactional fiscal audit events: %d %v", events, err)
	}
}
