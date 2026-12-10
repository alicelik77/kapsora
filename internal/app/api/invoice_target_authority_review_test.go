package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// assertLinkCreatedReportProtection proves that inserting the MEDICAL_REPORT link
// was enough to create the durable report protection: since migration 000087 the
// trigger tg_document_reference_link writes document.medical_report_protection for
// every MEDICAL_REPORT link, so the fixture must not (and cannot) insert it by hand.
// The object must carry exactly one protection, for exactly this tenant and report.
func assertLinkCreatedReportProtection(t *testing.T, p *hf013nPilot, object, report uuid.UUID) {
	t.Helper()
	rows, err := p.h.Admin.Query(context.Background(), `SELECT tenant_id, report_id
		FROM document.medical_report_protection WHERE object_id=$1`, object)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var found []string
	matched := false
	for rows.Next() {
		var tenant, reportID uuid.UUID
		if err := rows.Scan(&tenant, &reportID); err != nil {
			t.Fatal(err)
		}
		found = append(found, tenant.String()+"/"+reportID.String())
		matched = matched || (tenant == p.tenant && reportID == report)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || !matched {
		t.Fatalf("link trigger report protection for object %s: want exactly %s/%s, got %v",
			object, p.tenant, report, found)
	}
}

// These requests exercise the production router, current grants, and persisted
// invoice provider. A source-authorized linker must not mutate an invoice whose
// provider lies outside that linker's independent invoice.manage scope.
type invoiceTargetReviewFixture struct {
	p                                                *hf013nPilot
	source, providerA, providerB, invoiceA, invoiceB uuid.UUID
	linkGrant, manageGrant                           uuid.UUID
}

func newInvoiceTargetReviewFixture(t *testing.T) invoiceTargetReviewFixture {
	t.Helper()
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec([]byte("invoice-target-review-cursor-key-32"))
	if err != nil {
		t.Fatal(err)
	}
	store := objectstore.NewMemory()
	health, err := healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(),
		Reports: healthpg.NewReports(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: p.h.App, Repo: billingpg.New(),
		Batches: billingpg.NewBatchRepository(), Audit: auditpg.New(), Cursors: cursors,
		DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New()), Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App, Repo: documentpg.New(),
		Store: store, Audit: auditpg.New(), Cursors: cursors, Logger: p.logger,
		ReportAuthority: health, InvoiceAuthority: billing})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, documents: documents, billing: billing,
		limiter: ratelimit.NewPostgres(p.h.App)})
	a := p.h.CreateTenantOrganization(p.tenant, "Invoice target A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Invoice target B", "PROVIDER")
	p.h.AdminExec(`UPDATE directory.organization org SET tax_number_cipher=decode('00','hex'),
		tax_number_hash=sha256(rel.id::text::bytea) FROM directory.tenant_organization rel
		WHERE rel.tenant_id=$1 AND rel.id IN($2,$3) AND rel.organization_id=org.id`, p.tenant, a, b)
	linkGrant, role := p.scopedConsumerActor("invoicetarget", a, b, "document.link")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND tenant_membership_id=$2
		AND role_id=$3 AND scope_id=$4`, p.tenant, p.actors["invoicetarget"].member, role, b)
	manageGrant := p.grant(p.tenant, p.actors["invoicetarget"].member,
		"INVOICE_TARGET_MANAGE_A", []string{"invoice.manage"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, a, manageGrant)
	seedGrant := p.grant(p.tenant, p.actors["maker"].member,
		"INVOICE_TARGET_SEED_MANAGE", []string{"invoice.manage"})
	_ = seedGrant
	seed := func(provider uuid.UUID) uuid.UUID {
		t.Helper()
		body := invoiceDocumentReviewBody(provider, "IT-"+uuid.NewString()[:8])
		status, response, _ := p.request("maker", http.MethodPost, "/api/v1/invoices/", body,
			map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": uuid.NewString()})
		if status != http.StatusCreated {
			t.Fatalf("seed invoice: status=%d body=%v", status, response)
		}
		return hf013nID(t, response, "id")
	}
	source := invoiceDocumentReviewSeedObject(t, p, a)
	return invoiceTargetReviewFixture{p: p, source: source, providerA: a, providerB: b,
		invoiceA: seed(a), invoiceB: seed(b), linkGrant: linkGrant, manageGrant: manageGrant}
}

func (f invoiceTargetReviewFixture) linkRequest(target uuid.UUID, code, key string) *httptest.ResponseRecorder {
	return documentAuthorityReviewRaw(f.p, "invoicetarget", http.MethodPost,
		"/api/v1/documents/"+f.source.String()+"/links",
		map[string]any{"aggregateType": "INVOICE", "aggregateId": target.String(), "documentTypeCode": code},
		map[string]string{"Idempotency-Key": key})
}

func (f invoiceTargetReviewFixture) linkCount(t *testing.T, target uuid.UUID) int {
	t.Helper()
	var n int
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND object_id=$2 AND aggregate_type='INVOICE' AND aggregate_id=$3`,
		f.p.tenant, f.source, target).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f invoiceTargetReviewFixture) mutationEffects(t *testing.T) (links, audits int) {
	t.Helper()
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND object_id=$2`, f.p.tenant, f.source).Scan(&links); err != nil {
		t.Fatal(err)
	}
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.event
		WHERE tenant_id=$1 AND action_code IN ('document.link.create','document.link.delete')`,
		f.p.tenant).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	return links, audits
}

func (f invoiceTargetReviewFixture) seedLink(t *testing.T, target uuid.UUID, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.p.h.Admin.QueryRow(context.Background(), `INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'INVOICE',$3,$4) RETURNING id`, f.p.tenant, f.source, target, code).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f invoiceTargetReviewFixture) otherTenantInvoice(t *testing.T) uuid.UUID {
	t.Helper()
	p := f.p
	otherProvider := p.h.CreateTenantOrganization(p.other, "Invoice target other tenant", "PROVIDER")
	p.h.AdminExec(`UPDATE directory.organization org SET tax_number_cipher=decode('00','hex'),
		tax_number_hash=sha256(rel.id::text::bytea) FROM directory.tenant_organization rel
		WHERE rel.tenant_id=$1 AND rel.id=$2 AND rel.organization_id=org.id`, p.other, otherProvider)
	p.grant(p.other, p.actors["otherReader"].member,
		"INVOICE_TARGET_OTHER_TENANT_MANAGE", []string{"invoice.manage"})
	response := documentAuthorityReviewRaw(p, "otherReader", http.MethodPost, "/api/v1/invoices/",
		invoiceDocumentReviewBody(otherProvider, "IT-"+uuid.NewString()[:8]),
		map[string]string{"X-Tenant-ID": p.other.String(), "X-Kapsora-App": "backoffice",
			"Idempotency-Key": uuid.NewString()})
	if response.Code != http.StatusCreated {
		t.Fatalf("other tenant invoice seed: status=%d body=%s", response.Code, response.Body.String())
	}
	return hf013nID(t, documentAuthorityReviewJSON(t, response), "id")
}

func (f invoiceTargetReviewFixture) unlinkRequest(link uuid.UUID) *httptest.ResponseRecorder {
	return documentAuthorityReviewRaw(f.p, "invoicetarget", http.MethodDelete,
		"/api/v1/documents/"+f.source.String()+"/links/"+link.String(), nil, nil)
}

func TestInvoiceTargetAuthorityReviewRejectsForeignAndUnknownTargets(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		target     func(invoiceTargetReviewFixture) uuid.UUID
	}{
		{"foreign-standard", "INVOICE", func(f invoiceTargetReviewFixture) uuid.UUID { return f.invoiceB }},
		{"foreign-alternate-code", "SUPPORTING_DOCUMENT", func(f invoiceTargetReviewFixture) uuid.UUID { return f.invoiceB }},
		{"unknown", "INVOICE", func(invoiceTargetReviewFixture) uuid.UUID { return uuid.New() }},
		{"other-tenant", "INVOICE", func(f invoiceTargetReviewFixture) uuid.UUID { return f.otherTenantInvoice(f.p.t) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInvoiceTargetReviewFixture(t)
			target := tc.target(f)
			beforeLinks, beforeAudits := f.mutationEffects(t)
			response := f.linkRequest(target, tc.code, uuid.NewString())
			afterLinks, afterAudits := f.mutationEffects(t)
			problem := documentAuthorityReviewJSON(t, response)
			if response.Code != http.StatusNotFound || problem["code"] != "DOCUMENT_NOT_FOUND" ||
				afterLinks != beforeLinks || afterAudits != beforeAudits {
				t.Fatalf("unauthorized target link: status=%d code=%v before=(%d,%d) after=(%d,%d)",
					response.Code, problem["code"], beforeLinks, beforeAudits, afterLinks, afterAudits)
			}
		})
	}
}

func TestInvoiceTargetAuthorityReviewUnlinkUsesPersistedTarget(t *testing.T) {
	f := newInvoiceTargetReviewFixture(t)
	link := f.seedLink(t, f.invoiceB, "SUPPORTING_DOCUMENT")
	beforeLinks, beforeAudits := f.mutationEffects(t)
	response := f.unlinkRequest(link)
	afterLinks, afterAudits := f.mutationEffects(t)
	problem := documentAuthorityReviewJSON(t, response)
	if response.Code != http.StatusNotFound || problem["code"] != "DOCUMENT_NOT_FOUND" ||
		afterLinks != beforeLinks || afterAudits != beforeAudits {
		t.Fatalf("foreign persisted target unlink: status=%d code=%v before=(%d,%d) after=(%d,%d)",
			response.Code, problem["code"], beforeLinks, beforeAudits, afterLinks, afterAudits)
	}
}

func TestInvoiceTargetAuthorityReviewAuthorizedDraftAndReceipt(t *testing.T) {
	f := newInvoiceTargetReviewFixture(t)
	key := uuid.NewString()
	first := f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	if first.Code != http.StatusCreated {
		t.Fatalf("authorized draft link: status=%d body=%s", first.Code, first.Body.String())
	}
	link := hf013nID(t, documentAuthorityReviewJSON(t, first), "id")
	if f.linkCount(t, f.invoiceA) != 1 {
		t.Fatal("authorized link was not persisted")
	}
	replay := f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	if replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("authorized exact receipt: status=%d body=%s", replay.Code, replay.Body.String())
	}
	if removed := f.unlinkRequest(link); removed.Code != http.StatusNoContent {
		t.Fatalf("authorized draft unlink: status=%d body=%s", removed.Code, removed.Body.String())
	}
	if f.linkCount(t, f.invoiceA) != 0 {
		t.Fatal("authorized unlink retained link")
	}
	// A historical receipt stays exact after unlink while its source and target
	// grants remain current. Replaying must not recreate the link.
	replay = f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	if replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" || f.linkCount(t, f.invoiceA) != 0 {
		t.Fatalf("unlinked historical receipt changed: status=%d body=%s", replay.Code, replay.Body.String())
	}
	f.p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, f.manageGrant)
	replay = f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	if replay.Code != http.StatusForbidden || documentAuthorityReviewJSON(t, replay)["code"] != "PERMISSION_DENIED" ||
		bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") == "true" || f.linkCount(t, f.invoiceA) != 0 {
		t.Fatalf("target-revoked receipt disclosed result: status=%d body=%s", replay.Code, replay.Body.String())
	}
	f.p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, f.manageGrant)
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, f.providerB, f.manageGrant)
	replay = f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	if replay.Code != http.StatusForbidden || documentAuthorityReviewJSON(t, replay)["code"] != "PERMISSION_DENIED" ||
		replay.Header().Get("Idempotent-Replayed") == "true" || f.linkCount(t, f.invoiceA) != 0 {
		t.Fatalf("moved target grant disclosed original A receipt: status=%d body=%s", replay.Code, replay.Body.String())
	}
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_id=$1 WHERE id=$2`, f.providerA, f.manageGrant)
	replay = f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	if replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" || f.linkCount(t, f.invoiceA) != 0 {
		t.Fatalf("restored target grant changed historical receipt: status=%d body=%s", replay.Code, replay.Body.String())
	}
}

func TestInvoiceTargetAuthorityReviewIndependentProviderAndTenantFinance(t *testing.T) {
	f := newInvoiceTargetReviewFixture(t)
	// The source belongs to A. A separate invoice.manage grant for B is enough;
	// the source and target organizations need not be identical.
	grantB := f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_TARGET_MANAGE_B", []string{"invoice.manage"})
	f.p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`,
		f.providerB, grantB)
	linked := f.linkRequest(f.invoiceB, "SUPPORTING_DOCUMENT", uuid.NewString())
	if linked.Code != http.StatusCreated {
		t.Fatalf("independent source A / target B grants: status=%d body=%s", linked.Code, linked.Body.String())
	}
	link := hf013nID(t, documentAuthorityReviewJSON(t, linked), "id")
	if removed := f.unlinkRequest(link); removed.Code != http.StatusNoContent {
		t.Fatalf("independent A/B unlink: status=%d body=%s", removed.Code, removed.Body.String())
	}
	// A genuine tenant-scoped finance caller can manage a target with ordinary
	// financial permissions and document.link, without clinical authority.
	f.p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE id IN($1,$2)`, f.manageGrant, grantB)
	f.p.grant(f.p.tenant, f.p.actors["invoicetarget"].member,
		"INVOICE_TARGET_FINANCE", []string{"invoice.manage", "invoice.read", "document.link", "document.read"})
	finance := documentAuthorityReviewRaw(f.p, "invoicetarget", http.MethodPost,
		"/api/v1/documents/"+f.source.String()+"/links",
		map[string]any{"aggregateType": "INVOICE", "aggregateId": f.invoiceB.String(),
			"documentTypeCode": "SUPPORTING_DOCUMENT"},
		map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": uuid.NewString()})
	if finance.Code != http.StatusCreated {
		t.Fatalf("tenant finance link: status=%d body=%s", finance.Code, finance.Body.String())
	}
}

func TestInvoiceTargetAuthorityReviewFrozenTargetAndHistoricalReceipt(t *testing.T) {
	f := newInvoiceTargetReviewFixture(t)
	key := uuid.NewString()
	first := f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	if first.Code != http.StatusCreated {
		t.Fatalf("draft link: status=%d body=%s", first.Code, first.Body.String())
	}
	link := hf013nID(t, documentAuthorityReviewJSON(t, first), "id")
	// This represents the persisted post-submit state. The link receipt remains
	// historical; current DRAFT eligibility applies only to new mutations.
	f.p.h.AdminExec(`UPDATE billing.invoice SET status='SUBMITTED',submitted_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.invoiceA)
	beforeLinks, beforeAudits := f.mutationEffects(t)
	newLink := f.linkRequest(f.invoiceA, "OTHER_DOCUMENT", uuid.NewString())
	if newLink.Code != http.StatusConflict || documentAuthorityReviewJSON(t, newLink)["code"] != "INVOICE_FROZEN" ||
		f.linkCount(t, f.invoiceA) != 1 {
		t.Fatalf("submitted invoice accepted new link: status=%d body=%s", newLink.Code, newLink.Body.String())
	}
	removed := f.unlinkRequest(link)
	if removed.Code != http.StatusConflict || documentAuthorityReviewJSON(t, removed)["code"] != "INVOICE_FROZEN" ||
		f.linkCount(t, f.invoiceA) != 1 {
		t.Fatalf("submitted invoice accepted unlink: status=%d body=%s", removed.Code, removed.Body.String())
	}
	if afterLinks, afterAudits := f.mutationEffects(t); afterLinks != beforeLinks || afterAudits != beforeAudits {
		t.Fatalf("frozen refusal changed effects: before=(%d,%d) after=(%d,%d)", beforeLinks, beforeAudits, afterLinks, afterAudits)
	}
	replay := f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	if replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" || f.linkCount(t, f.invoiceA) != 1 {
		t.Fatalf("historical receipt after submit: status=%d body=%s", replay.Code, replay.Body.String())
	}
}

func TestInvoiceTargetAuthorityReviewReceiptRefreshesGrantAfterLockWait(t *testing.T) {
	f := newInvoiceTargetReviewFixture(t)
	key := uuid.NewString()
	request := func() *httptest.ResponseRecorder {
		return f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key)
	}
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial link: status=%d body=%s", first.Code, first.Body.String())
	}
	before := f.linkCount(t, f.invoiceA)
	lock, err := f.p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.link_create' AND idempotency_key=$3`,
		f.p.tenant, f.p.actors["invoicetarget"].id, key); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan *httptest.ResponseRecorder, 1)
	go func() { blocked <- request() }()
	waiting := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var n int
		if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock'
			AND query ILIKE '%system.idempotency_record%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waiting = true
			break
		}
		select {
		case early := <-blocked:
			t.Fatalf("replay escaped receipt lock: status=%d body=%s", early.Code, early.Body.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("link receipt never reached observable lock wait")
	}
	f.p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE id=$1`, f.manageGrant)
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case denied := <-blocked:
		if denied.Code < 400 || bytes.Equal(denied.Body.Bytes(), first.Body.Bytes()) ||
			denied.Header().Get("Idempotent-Replayed") == "true" {
			t.Errorf("revoked target receipt escaped lock wait: status=%d body=%s", denied.Code, denied.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("link receipt did not finish after lock release")
	}
	if got := f.linkCount(t, f.invoiceA); got != before {
		t.Fatalf("denied replay changed links: before=%d after=%d", before, got)
	}
}

func TestInvoiceTargetAuthorityReviewReceiptRequiresCurrentSourceAndExactProof(t *testing.T) {
	f := newInvoiceTargetReviewFixture(t)
	key := uuid.NewString()
	request := func() *httptest.ResponseRecorder { return f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", key) }
	first := request()
	if first.Code != http.StatusCreated {
		t.Fatalf("initial link: status=%d body=%s", first.Code, first.Body.String())
	}
	assertDenied := func(label string) {
		t.Helper()
		response := request()
		if response.Code < 400 || bytes.Equal(response.Body.Bytes(), first.Body.Bytes()) ||
			response.Header().Get("Idempotent-Replayed") == "true" || f.linkCount(t, f.invoiceA) != 1 {
			t.Fatalf("%s disclosed saved link: status=%d body=%s", label, response.Code, response.Body.String())
		}
	}
	f.p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE id=$1`, f.linkGrant)
	assertDenied("source grant revoked")
	f.p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)')
		WHERE id=$1`, f.linkGrant)
	if replay := request(); replay.Code != first.Code || !bytes.Equal(replay.Body.Bytes(), first.Body.Bytes()) ||
		replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored source grant changed receipt: status=%d body=%s", replay.Code, replay.Body.String())
	}
	var original []byte
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT response_body FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.link_create' AND idempotency_key=$3`,
		f.p.tenant, f.p.actors["invoicetarget"].id, key).Scan(&original); err != nil {
		t.Fatal(err)
	}
	defer f.p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.link_create' AND idempotency_key=$3`,
		f.p.tenant, f.p.actors["invoicetarget"].id, key, string(original))
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing-proof", func(envelope map[string]any) { delete(envelope, "document") }},
		{"wrong-target", func(envelope map[string]any) {
			envelope["document"].(map[string]any)["aggregateId"] = f.invoiceB.String()
		}},
		{"wrong-link", func(envelope map[string]any) { envelope["document"].(map[string]any)["linkId"] = uuid.NewString() }},
		{"wrong-source", func(envelope map[string]any) { envelope["document"].(map[string]any)["documentId"] = uuid.NewString() }},
		{"wrong-command", func(envelope map[string]any) {
			envelope["document"].(map[string]any)["command"] = "document.upload_create"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var envelope map[string]any
			if err := json.Unmarshal(original, &envelope); err != nil {
				t.Fatal(err)
			}
			tc.mutate(envelope)
			changed, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			f.p.h.AdminExec(`UPDATE system.idempotency_record SET response_body=$4::jsonb
				WHERE tenant_id=$1 AND actor_id=$2 AND command_code='document.link_create' AND idempotency_key=$3`,
				f.p.tenant, f.p.actors["invoicetarget"].id, key, string(changed))
			assertDenied(tc.name)
		})
	}
}

func TestInvoiceTargetAuthorityReviewPreservesProtectedReportSource(t *testing.T) {
	f := newInvoiceTargetReviewFixture(t)
	apiRouter := f.p.router
	seed := hf013nSeedAdmission(t, f.p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	f.p.router = apiRouter
	report := uuid.New()
	reportTypeReviewInsert(f.p, report, seed.person, &f.providerA, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	f.p.h.AdminExec(`INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code,required_permission)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT','health.clinical.read')`,
		f.p.tenant, f.source, report)
	assertLinkCreatedReportProtection(t, f.p, f.source, report)
	check := func(stage string) {
		t.Helper()
		var n int
		if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT count(*)
			FROM document.medical_report_protection WHERE tenant_id=$1 AND object_id=$2 AND report_id=$3`,
			f.p.tenant, f.source, report).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("%s removed report protection: rows=%d", stage, n)
		}
	}
	check("before")
	linked := f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", uuid.NewString())
	if linked.Code != http.StatusCreated {
		t.Fatalf("protected source invoice link: status=%d body=%s", linked.Code, linked.Body.String())
	}
	check("after link")
	link := hf013nID(t, documentAuthorityReviewJSON(t, linked), "id")
	if removed := f.unlinkRequest(link); removed.Code != http.StatusNoContent {
		t.Fatalf("protected source invoice unlink: status=%d body=%s", removed.Code, removed.Body.String())
	}
	check("after unlink")
}
