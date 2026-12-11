package application_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/db/migrations"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/document/domain"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/matching"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/antivirus"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

// This deterministic scanner reads every byte and is synthetic test evidence,
// not a claim that real ClamAV inspected the 1,000-document corpus.
type matchScanner struct{}

func (matchScanner) Ping(context.Context) error { return nil }
func (matchScanner) Scan(_ context.Context, body io.Reader) (antivirus.Result, error) {
	_, e := io.Copy(io.Discard, body)
	return antivirus.Result{Outcome: antivirus.OutcomeClean, Engine: "synthetic-matching-test-scanner", SignatureVersion: "1"}, e
}

type matchNativePilot struct {
	h         *dbtest.Harness
	inbox     *fiscal.Service
	service   *fiscal.SyntheticMatchService
	rc        identity.RequestContext
	provider  uuid.UUID
	source    *mailboxSource
	documents *documentapp.Service
}

func newMatchNativePilot(t *testing.T, actual ...bool) *matchNativePilot {
	t.Helper()
	h := dbtest.New(t)
	p := &matchNativePilot{h: h, source: &mailboxSource{raw: map[uuid.UUID][]byte{}, blocked: map[uuid.UUID]bool{}}}
	tenant := h.CreateTenant("SMT" + uuid.NewString()[:6])
	actor := h.CreateActor("smt-"+uuid.NewString()[:8], "Synthetic match tester")
	h.CreateMembership(tenant, actor)
	p.provider = h.CreateTenantOrganization(tenant, "Synthetic match provider", "PROVIDER")
	p.rc = testRC(tenant, actor, p.provider)
	for _, permission := range []string{fiscal.PermissionRead, fiscal.PermissionMockManage, fiscal.PermissionMatch} {
		p.rc.Permissions[permission] = struct{}{}
		p.rc.PermissionScopes[permission] = []identity.Scope{{Type: "TENANT"}}
	}
	useDocuments := len(actual) > 0 && actual[0]
	if useDocuments {
		for _, permission := range []string{documentapp.PermissionUpload, documentapp.PermissionRead} {
			p.rc.Permissions[permission] = struct{}{}
			p.rc.PermissionScopes[permission] = []identity.Scope{{Type: "TENANT"}}
		}
	}
	codec, e := httpx.NewCursorCodec([]byte("synthetic-match-native-cursor-secret"))
	if e != nil {
		t.Fatal(e)
	}
	billing, e := billingapp.New(billingapp.Deps{Pool: h.App, Repo: billingpg.New(), Cursors: codec})
	if e != nil {
		t.Fatal(e)
	}
	var source fiscal.Source = p.source
	if useDocuments {
		store, storeErr := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir(), MaxUploadBytes: 2 << 20})
		if storeErr != nil {
			t.Fatal(storeErr)
		}
		t.Cleanup(func() { _ = store.Close() })
		p.documents, e = documentapp.New(documentapp.Deps{Pool: h.App, Repo: documentpg.New(), Store: store, Scanner: matchScanner{}, Audit: auditpg.New(), Cursors: codec, Storage: documentapp.Storage{Local: true, MaxUploadBytes: 2 << 20}, InvoiceAuthority: billing, RefreshContextTx: func(_ context.Context, _ pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
			return rc, nil
		}})
		if e != nil {
			t.Fatal(e)
		}
		source = p.documents
	}
	p.inbox, e = fiscal.New(h.App, source, func(_ context.Context, _ pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		return rc, nil
	}, auditpg.New(), billing)
	if e != nil {
		t.Fatal(e)
	}
	p.service, e = fiscal.NewSyntheticMatchService(p.inbox, func() bool { return true })
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func (p *matchNativePilot) enroll(t *testing.T, c fiscal.SyntheticMatchCohort, seq int) fiscal.SyntheticMatchCohort {
	t.Helper()
	f, e := matching.CatalogFixture(c.ScenarioKey, seq)
	if e != nil {
		t.Fatal(e)
	}
	var doc uuid.UUID
	if p.documents == nil {
		e = p.h.Admin.QueryRow(t.Context(), `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'synthetic-match.xml','application/xml',$4,decode($5,'hex'),'secure','CLEAN') RETURNING id`, p.rc.TenantID, p.provider, "synthetic-match/"+uuid.NewString(), len(f.XML), f.SHA256).Scan(&doc)
		if e != nil {
			t.Fatal(e)
		}
		p.source.raw[doc] = f.XML
	} else {
		reservation, uploadErr := p.documents.CreateUpload(t.Context(), p.rc, documentapp.NewUploadInput{OriginalFilename: "synthetic-match.xml", ContentType: "application/xml", ByteSize: int64(len(f.XML)), Classification: domain.ClassInternal, OwnerOrganizationID: &p.provider})
		if uploadErr != nil {
			t.Fatal(uploadErr)
		}
		doc = reservation.Document.Object.ID
		if uploadErr = p.documents.PutLocalBytes(t.Context(), p.rc, doc, "application/xml", bytes.NewReader(f.XML), int64(len(f.XML)), documentapp.DocumentAccess{}); uploadErr != nil {
			t.Fatal(uploadErr)
		}
		if _, uploadErr = p.documents.CompleteUpload(t.Context(), p.rc, doc, f.SHA256, int64(len(f.XML))); uploadErr != nil {
			t.Fatal(uploadErr)
		}
		if _, uploadErr = p.documents.ScanObject(t.Context(), p.rc.TenantID, doc); uploadErr != nil {
			t.Fatal(uploadErr)
		}
	}
	item, _, e := p.inbox.Import(t.Context(), p.rc, doc, p.provider)
	if e != nil {
		t.Fatal(e)
	}
	c, e = p.service.Enroll(t.Context(), p.rc, c.ID, c.RowVersion, seq, doc, item.ID)
	if e != nil {
		t.Fatalf("enroll %d: %v", seq, e)
	}
	return c
}
func TestSyntheticMatchNativeSmall(t *testing.T) {
	p := newMatchNativePilot(t)
	financialBefore, e := dbtest.TenantFinancialFingerprint(t.Context(), p.h.Admin, p.rc.TenantID)
	if e != nil {
		t.Fatal(e)
	}
	c, e := p.service.Create(t.Context(), p.rc, p.provider, matching.ScenarioSmall)
	if e != nil {
		t.Fatal(e)
	}
	if c.SourceCount != 4 || c.TargetCount != 5 || c.State != "OPEN" {
		t.Fatalf("scenario: %+v", c)
	}
	for i := 0; i < c.SourceCount; i++ {
		c = p.enroll(t, c, i)
	}
	if e = p.service.CheckStoredAccess(t.Context(), p.rc, c.ID); e != nil {
		t.Fatal(e)
	}
	sealed, e := p.service.Seal(t.Context(), p.rc, c.ID, c.RowVersion)
	if e != nil || sealed.State != "SEALED" {
		t.Fatalf("seal: %+v %v", sealed, e)
	}
	// A crash after the first committed trace leaves durable progress. Replaying
	// the same sealed cohort resumes at the next sequence, while a forged count
	// swap that preserves the total is refused by the database.
	var partialRun uuid.UUID
	e = p.h.Admin.QueryRow(t.Context(), `INSERT INTO fiscal.synthetic_match_run(tenant_id,cohort_id,manifest_sha256,target_set_sha256,policy_version,started_by) VALUES($1,$2,decode($3,'hex'),decode($4,'hex'),$5,$6) RETURNING id`, p.rc.TenantID, c.ID, c.ManifestSHA256, c.TargetSetSHA256, c.PolicyVersion, p.rc.Principal.ActorID).Scan(&partialRun)
	if e != nil {
		t.Fatal(e)
	}
	_, e = p.h.Admin.Exec(t.Context(), `INSERT INTO fiscal.synthetic_match_trace(tenant_id,cohort_id,run_id,sequence_no,raw_sha256,outcome,target_key,reason_code) SELECT tenant_id,cohort_id,$3,sequence_no,raw_sha256,'SYNTHETIC_MATCHED','TARGET-0000','EXACT_UNIQUE' FROM fiscal.synthetic_match_source WHERE tenant_id=$1 AND cohort_id=$2 AND sequence_no=0`, p.rc.TenantID, c.ID, partialRun)
	if e != nil {
		t.Fatal(e)
	}
	_, e = p.h.Admin.Exec(t.Context(), `UPDATE fiscal.synthetic_match_run SET next_sequence=1,matched_count=1 WHERE id=$1`, partialRun)
	if e != nil {
		t.Fatal(e)
	}
	if e = p.h.AdminExecErr(`UPDATE fiscal.synthetic_match_run SET matched_count=0,ambiguous_count=1 WHERE id=$1`, partialRun); e == nil {
		t.Fatal("active run category counter forged")
	}
	run, e := p.service.Run(t.Context(), p.rc, c.ID, sealed.RowVersion)
	if e != nil || run.Status != "COMPLETE" || run.NextSequence != 4 || run.MatchedCount != 1 || run.AmbiguousCount != 1 || run.UnknownProviderCount != 1 || run.UnmatchedCount != 1 {
		t.Fatalf("run: %+v %v", run, e)
	}
	if run.ID != partialRun {
		t.Fatalf("resumed a different run: %s / %s", run.ID, partialRun)
	}
	page, e := p.service.Traces(t.Context(), p.rc, run.ID, -1, 2, "")
	if e != nil || len(page.Items) != 2 || page.NextSequence == nil {
		t.Fatalf("page: %+v %v", page, e)
	}
	second, e := p.service.Traces(t.Context(), p.rc, run.ID, *page.NextSequence, 2, "")
	if e != nil || len(second.Items) != 2 {
		t.Fatalf("next: %+v %v", second, e)
	}
	repeat, e := p.service.Run(t.Context(), p.rc, c.ID, sealed.RowVersion)
	if e != nil || repeat.ID != run.ID || repeat.Status != "COMPLETE" {
		t.Fatalf("repeat: %+v %v", repeat, e)
	}
	for _, query := range []string{
		`UPDATE fiscal.synthetic_match_cohort SET sealed_at=sealed_at+interval '1 second',row_version=row_version+1 WHERE id=$1`,
		`UPDATE fiscal.synthetic_match_cohort SET completed_at=completed_at+interval '1 second',row_version=row_version+1 WHERE id=$1`,
	} {
		if e = p.h.AdminExecErr(query, c.ID); e == nil {
			t.Fatal("cohort transition time mutable")
		}
	}
	for _, query := range []string{
		`UPDATE fiscal.synthetic_match_run SET matched_count=0 WHERE id=$1`,
		`UPDATE fiscal.synthetic_match_run SET policy_version='forged' WHERE id=$1`,
		`UPDATE fiscal.synthetic_match_run SET next_sequence=0 WHERE id=$1`,
	} {
		if e = p.h.AdminExecErr(query, run.ID); e == nil {
			t.Fatal("completed run evidence mutable")
		}
	}
	if e = p.h.AdminExecErr(`UPDATE fiscal.synthetic_match_target SET amount_text='999' WHERE cohort_id=$1`, c.ID); e == nil {
		t.Fatal("frozen target mutable")
	}
	otherTenant := p.h.CreateTenant("SMO" + uuid.NewString()[:6])
	tx, txErr := p.h.App.Begin(t.Context())
	if txErr != nil {
		t.Fatal(txErr)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if txErr = db.BindTenant(t.Context(), tx, db.TenantContext{TenantID: otherTenant}); txErr != nil {
		t.Fatal(txErr)
	}
	var visibleCount int
	if txErr = tx.QueryRow(t.Context(), `SELECT count(*) FROM fiscal.synthetic_match_trace WHERE run_id=$1`, run.ID).Scan(&visibleCount); txErr != nil || visibleCount != 0 {
		t.Fatalf("cross-tenant trace visible: %d %v", visibleCount, txErr)
	}
	var financial int
	e = p.h.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM billing.invoice WHERE tenant_id=$1)+(SELECT count(*) FROM billing.invoice_claim WHERE tenant_id=$1)+(SELECT count(*) FROM claim.claim WHERE tenant_id=$1)+(SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1)`, p.rc.TenantID).Scan(&financial)
	if e != nil || financial != 0 {
		t.Fatalf("financial effects: %d %v", financial, e)
	}
	var doc uuid.UUID
	e = p.h.Admin.QueryRow(t.Context(), `SELECT document_id FROM fiscal.synthetic_match_source WHERE tenant_id=$1 AND cohort_id=$2 AND sequence_no=0`, p.rc.TenantID, c.ID).Scan(&doc)
	if e != nil {
		t.Fatal(e)
	}
	p.source.blocked[doc] = true
	if _, e = p.service.GetRun(t.Context(), p.rc, run.ID); !errors.Is(e, fiscal.ErrNotFound) {
		t.Fatalf("hidden source disclosed report: %v", e)
	}
	visible, e := p.service.Create(t.Context(), p.rc, p.provider, matching.ScenarioFull)
	if e != nil {
		t.Fatal(e)
	}
	listed, next, e := p.service.List(t.Context(), p.rc, p.provider, 1, uuid.Nil)
	if e != nil || len(listed) != 1 || listed[0].ID != visible.ID || next != nil {
		t.Fatalf("hidden lookahead affected visible list: %+v next=%v err=%v", listed, next, e)
	}
	financialAfter, e := dbtest.TenantFinancialFingerprint(t.Context(), p.h.Admin, p.rc.TenantID)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(financialBefore, financialAfter) {
		t.Fatalf("synthetic small match changed financial rows: before=%+v after=%+v", financialBefore, financialAfter)
	}
}
func TestSyntheticMatchNativeThousand(t *testing.T) {
	p := newMatchNativePilot(t, true)
	financialBefore, e := dbtest.TenantFinancialFingerprint(t.Context(), p.h.Admin, p.rc.TenantID)
	if e != nil {
		t.Fatal(e)
	}
	c, e := p.service.Create(t.Context(), p.rc, p.provider, matching.ScenarioFull)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < c.SourceCount; i++ {
		c = p.enroll(t, c, i)
		if i%100 == 99 {
			t.Logf("enrolled %d/1000", i+1)
		}
	}
	c, e = p.service.Seal(t.Context(), p.rc, c.ID, c.RowVersion)
	if e != nil {
		t.Fatal(e)
	}
	run, e := p.service.Run(t.Context(), p.rc, c.ID, c.RowVersion)
	if e != nil {
		t.Fatal(e)
	}
	if run.Status != "COMPLETE" || run.NextSequence != 1000 || run.MatchedCount != 960 || run.AmbiguousCount != 20 || run.UnknownProviderCount != 10 || run.UnmatchedCount != 10 || run.InvalidSourceCount != 0 {
		t.Fatalf("1000 report: %+v", run)
	}
	var traces int
	e = p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM fiscal.synthetic_match_trace WHERE tenant_id=$1 AND run_id=$2`, p.rc.TenantID, run.ID).Scan(&traces)
	if e != nil || traces != 1000 {
		t.Fatalf("trace count %d %v", traces, e)
	}
	rows, e := p.h.Admin.Query(t.Context(), `SELECT sequence_no,outcome,coalesce(target_key,'') FROM fiscal.synthetic_match_trace WHERE tenant_id=$1 AND run_id=$2 ORDER BY sequence_no`, p.rc.TenantID, run.ID)
	if e != nil {
		t.Fatal(e)
	}
	seen := 0
	falsePositive, falseNegative := 0, 0
	for rows.Next() {
		var seq int
		var outcome, target string
		if e = rows.Scan(&seq, &outcome, &target); e != nil {
			break
		}
		if seq != seen {
			t.Fatalf("missing/duplicate sequence: got %d want %d", seq, seen)
		}
		want, wantTarget := nativeMatchOracle(seq)
		if outcome != want || target != wantTarget {
			if outcome == matching.Matched {
				falsePositive++
			} else if want == matching.Matched {
				falseNegative++
			}
			t.Errorf("oracle sequence %d got %s/%s want %s/%s", seq, outcome, target, want, wantTarget)
		}
		seen++
	}
	rows.Close()
	if e != nil {
		t.Fatal(e)
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
	if seen != 1000 || falsePositive != 0 || falseNegative != 0 {
		t.Fatalf("oracle result: %d rows, %d false positives, %d false negatives", seen, falsePositive, falseNegative)
	}
	var scanned int
	e = p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM document.object WHERE tenant_id=$1 AND scan_status='CLEAN'`, p.rc.TenantID).Scan(&scanned)
	if e != nil || scanned != 1000 {
		t.Fatalf("document scan pipeline: %d CLEAN, %v", scanned, e)
	}
	var money int
	e = p.h.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM billing.invoice WHERE tenant_id=$1)+(SELECT count(*) FROM billing.invoice_claim WHERE tenant_id=$1)+(SELECT count(*) FROM claim.claim WHERE tenant_id=$1)+(SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1)`, p.rc.TenantID).Scan(&money)
	if e != nil || money != 0 {
		t.Fatalf("financial rows %d %v", money, e)
	}
	financialAfter, e := dbtest.TenantFinancialFingerprint(t.Context(), p.h.Admin, p.rc.TenantID)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(financialBefore, financialAfter) {
		t.Fatalf("1000 synthetic matches changed financial rows: before=%+v after=%+v", financialBefore, financialAfter)
	}
	t.Logf("synthetic oracle receipt: 1000 sources, 960/20/10/10, manifest=%s targetSet=%s", c.ManifestSHA256, c.TargetSetSHA256)
}

// Test-only truth is deliberately separate from the runtime generator/matcher.
func nativeMatchOracle(i int) (string, string) {
	if i < 960 {
		return matching.Matched, fmt.Sprintf("TARGET-%04d", i)
	}
	if i < 980 {
		return matching.Ambiguous, ""
	}
	if i < 990 {
		return matching.UnknownProvider, ""
	}
	return matching.Unmatched, ""
}

func TestSyntheticMatchingMigrationRoundTrip(t *testing.T) {
	h := dbtest.NewAtVersion(t, 96)
	for _, name := range []string{"000096_fiscal_synthetic_matching.down.sql", "000096_fiscal_synthetic_matching.up.sql"} {
		var body []byte
		var e error
		if name == "000096_fiscal_synthetic_matching.up.sql" {
			body, e = migrations.FS.ReadFile(name)
		} else {
			body, e = os.ReadFile(filepath.Join("..", "..", "..", "db", "migrations", name))
		}
		if e != nil {
			t.Fatal(e)
		}
		if _, e = h.Admin.Exec(t.Context(), string(body)); e != nil {
			t.Fatalf("%s: %v", name, e)
		}
	}
	var exists bool
	if e := h.Admin.QueryRow(t.Context(), `SELECT to_regclass('fiscal.synthetic_match_trace') IS NOT NULL`).Scan(&exists); e != nil || !exists {
		t.Fatalf("migration round trip: %v %v", exists, e)
	}
}
