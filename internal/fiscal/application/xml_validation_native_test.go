package application_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/validation"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

type xmlEngineFunc func(context.Context, []byte) validation.Result

func (f xmlEngineFunc) Validate(ctx context.Context, raw []byte) validation.Result {
	return f(ctx, raw)
}

type xmlEvidencePilot struct {
	h       *dbtest.Harness
	inbox   *fiscal.Service
	rc      identity.RequestContext
	item    fiscal.Item
	src     *source
	revoked atomic.Bool
}

func xmlPilot(t *testing.T, raw []byte) *xmlEvidencePilot {
	t.Helper()
	h := dbtest.New(t)
	p := &xmlEvidencePilot{h: h, src: &source{raw: raw, visible: true, blocked: map[uuid.UUID]bool{}}}
	tenant := h.CreateTenant("XVE" + uuid.NewString()[:6])
	actor := h.CreateActor("xve-"+uuid.NewString()[:8], "XML evidence tester")
	h.CreateMembership(tenant, actor)
	provider := h.CreateTenantOrganization(tenant, "XML provider", "PROVIDER")
	p.rc = testRC(tenant, actor, provider)
	var doc uuid.UUID
	digest := sha256.Sum256(raw)
	if err := h.Admin.QueryRow(t.Context(), `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'synthetic.xml','application/xml',$4,$5,'secure','CLEAN') RETURNING id`, tenant, provider, "xml-evidence/"+uuid.NewString(), len(raw), digest[:]).Scan(&doc); err != nil {
		t.Fatal(err)
	}
	codec, err := httpx.NewCursorCodec([]byte("xml-validation-native-cursor-key"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: h.App, Repo: billingpg.New(), Cursors: codec})
	if err != nil {
		t.Fatal(err)
	}
	p.inbox, err = fiscal.New(h.App, p.src, func(_ context.Context, _ pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		if p.revoked.Load() {
			return identity.RequestContext{}, fiscal.ErrForbidden
		}
		return rc, nil
	}, auditpg.New(), billing)
	if err != nil {
		t.Fatal(err)
	}
	p.item, _, err = p.inbox.Import(t.Context(), p.rc, doc, provider)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *xmlEvidencePilot) checker(t *testing.T, engine fiscal.XMLValidator) *fiscal.XMLValidationService {
	t.Helper()
	s, err := fiscal.NewXMLValidationService(p.inbox, engine)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func xmlResult(raw []byte, outcome string) validation.Result {
	h := sha256.Sum256(raw)
	return validation.Result{RawSHA256: hex.EncodeToString(h[:]), SchemaManifestSHA256: validation.SchemaManifestSHA256, SchemaArchiveSHA256: validation.SchemaArchiveSHA256, EngineVersion: validation.EngineVersion, PolicyVersion: validation.PolicyVersion, XSD: outcome, Rules: validation.RulesUnavailable, Signature: validation.SignatureNotChecked}
}

func TestXMLValidationEvidenceRejectAndReuse(t *testing.T) {
	p := xmlPilot(t, []byte(xmlFixture))
	engine, err := validation.Default()
	if err != nil {
		t.Fatal(err)
	}
	s := p.checker(t, engine)
	empty, err := s.Get(t.Context(), p.rc, p.item.ID)
	if err != nil || empty.Evidence != nil {
		t.Fatalf("initial evidence: %+v %v", empty, err)
	}
	first, err := s.Check(t.Context(), p.rc, p.item.ID)
	if err != nil || first.Evidence == nil || first.Evidence.XSD != validation.Reject || first.Reused {
		t.Fatalf("minimal metadata XSD rejection: %+v %v", first, err)
	}
	second, err := s.Check(t.Context(), p.rc, p.item.ID)
	if err != nil || second.Evidence == nil || !second.Reused || second.Evidence.ID != first.Evidence.ID {
		t.Fatalf("reuse: %+v %v", second, err)
	}
	item, err := p.inbox.Get(t.Context(), p.rc, p.item.ID)
	if err != nil || item.Item.TrustStatus != "PARSED_UNVERIFIED" || item.Item.RowVersion != p.item.RowVersion || item.Item.InvoiceID != nil {
		t.Fatalf("XML check changed review authority: %+v %v", item, err)
	}
	var events int
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM audit.event WHERE tenant_id=$1 AND resource_id=$2 AND action_code='fiscal.inbox.xml_check'`, p.rc.TenantID, p.item.ID).Scan(&events); err != nil || events != 1 {
		t.Fatalf("check audit: %d %v", events, err)
	}
	p.src.visible = false
	if _, err := s.Get(t.Context(), p.rc, p.item.ID); !errors.Is(err, fiscal.ErrNotFound) {
		t.Fatalf("source denial: %v", err)
	}
	if err := s.CheckStoredAccess(t.Context(), p.rc, p.item.ID); !errors.Is(err, fiscal.ErrNotFound) {
		t.Fatalf("receipt source denial: %v", err)
	}
}

func TestXMLValidationEvidenceOfficialPass(t *testing.T) {
	raw, err := os.ReadFile("../validation/testdata/TemelFaturaOrnegi.xml")
	if err != nil {
		t.Fatal(err)
	}
	start := bytes.Index(raw, []byte(` xsi:schemaLocation="`))
	if start < 0 {
		t.Fatal("expected fixture hint")
	}
	offset := start + len(` xsi:schemaLocation="`)
	end := bytes.IndexByte(raw[offset:], '"') + offset + 1
	raw = append(append([]byte(nil), raw[:start]...), raw[end:]...)
	// The intake policy also refuses external stylesheet processing instructions.
	// This derivative retains all invoice data and structural schema content.
	raw = bytes.Replace(raw, []byte(`<?xml-stylesheet type="text/xsl" href="general.xslt"?>`), nil, 1)
	p := xmlPilot(t, raw)
	engine, err := validation.Default()
	if err != nil {
		t.Fatal(err)
	}
	result, err := p.checker(t, engine).Check(t.Context(), p.rc, p.item.ID)
	if err != nil || result.Evidence == nil || result.Evidence.XSD != validation.Pass || result.Evidence.Rules != validation.RulesUnavailable || result.Evidence.Signature != validation.SignatureNotChecked || result.Evidence.RawSHA256 != p.item.RawSHA256 {
		t.Fatalf("official structure check: %+v %v", result, err)
	}
}

func TestXMLValidationFailureDoesNotBecomeVerdict(t *testing.T) {
	p := xmlPilot(t, []byte(xmlFixture))
	failed, err := p.checker(t, nil).Check(t.Context(), p.rc, p.item.ID)
	if err != nil || failed.Evidence != nil || failed.Attempt == nil || failed.Attempt.Outcome != validation.Unavailable {
		t.Fatalf("unavailable: %+v %v", failed, err)
	}
	forged := xmlEngineFunc(func(_ context.Context, raw []byte) validation.Result {
		r := xmlResult(raw, validation.Pass)
		r.RawSHA256 = "forged"
		return r
	})
	failed, err = p.checker(t, forged).Check(t.Context(), p.rc, p.item.ID)
	if err != nil || failed.Evidence != nil || failed.Attempt == nil || failed.Attempt.Outcome != validation.Internal {
		t.Fatalf("forged verdict: %+v %v", failed, err)
	}
	read, err := p.checker(t, forged).Get(t.Context(), p.rc, p.item.ID)
	if err != nil || read.Evidence != nil || read.Attempt == nil || read.Attempt.ID != failed.Attempt.ID {
		t.Fatalf("latest incomplete attempt was not retained: %+v %v", read, err)
	}
	engine, err := validation.Default()
	if err != nil {
		t.Fatal(err)
	}
	result, err := p.checker(t, engine).Check(t.Context(), p.rc, p.item.ID)
	if err != nil || result.Evidence == nil || result.Evidence.XSD != validation.Reject {
		t.Fatalf("retry: %+v %v", result, err)
	}
	read, err = p.checker(t, engine).Get(t.Context(), p.rc, p.item.ID)
	if err != nil || read.Evidence == nil || read.Evidence.ID != result.Evidence.ID || read.Attempt != nil {
		t.Fatalf("completed evidence did not supersede incomplete attempts: %+v %v", read, err)
	}
}

func TestXMLValidationEvidenceDatabaseBoundaries(t *testing.T) {
	p := xmlPilot(t, []byte(xmlFixture))
	s := p.checker(t, xmlEngineFunc(func(_ context.Context, raw []byte) validation.Result {
		return xmlResult(raw, validation.Reject)
	}))
	result, err := s.Check(t.Context(), p.rc, p.item.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`UPDATE fiscal.xml_validation_evidence SET xsd_outcome='PASS' WHERE id=$1`,
		`DELETE FROM fiscal.xml_validation_evidence WHERE id=$1`,
	} {
		if _, err := p.h.Admin.Exec(t.Context(), query, result.Evidence.ID); err == nil {
			t.Fatal("historical structural evidence was mutable")
		}
	}
	otherTenant := p.h.CreateTenant("XVO" + uuid.NewString()[:6])
	tx, err := p.h.App.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err = db.BindTenant(t.Context(), tx, db.TenantContext{TenantID: otherTenant}); err != nil {
		t.Fatal(err)
	}
	var visible int
	if err = tx.QueryRow(t.Context(), `SELECT count(*) FROM fiscal.xml_validation_evidence WHERE id=$1`, result.Evidence.ID).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("evidence crossed tenant boundary: %d %v", visible, err)
	}
}

func TestXMLValidationRechecksSourceAndGrantAfterEngine(t *testing.T) {
	for _, name := range []string{"source", "grant"} {
		t.Run(name, func(t *testing.T) {
			p := xmlPilot(t, []byte(xmlFixture))
			engine := xmlEngineFunc(func(_ context.Context, raw []byte) validation.Result {
				if name == "source" {
					p.src.visible = false
				} else {
					p.revoked.Store(true)
				}
				return xmlResult(raw, validation.Pass)
			})
			_, err := p.checker(t, engine).Check(t.Context(), p.rc, p.item.ID)
			if !errors.Is(err, fiscal.ErrNotFound) && !errors.Is(err, fiscal.ErrForbidden) {
				t.Fatalf("late denial: %v", err)
			}
			var count int
			if err := p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM fiscal.xml_validation_evidence WHERE tenant_id=$1`, p.rc.TenantID).Scan(&count); err != nil || count != 0 {
				t.Fatalf("persisted denied result: %d %v", count, err)
			}
		})
	}
}

func TestXMLValidationDuplicateAdmissionAndBytes(t *testing.T) {
	p := xmlPilot(t, []byte(xmlFixture))
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s := p.checker(t, xmlEngineFunc(func(ctx context.Context, raw []byte) validation.Result {
		calls.Add(1)
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return xmlResult(raw, validation.Reject)
	}))
	done := make(chan error, 1)
	go func() { _, err := s.Check(t.Context(), p.rc, p.item.ID); done <- err }()
	<-entered
	_, err := s.Check(t.Context(), p.rc, p.item.ID)
	close(release)
	if !errors.Is(err, fiscal.ErrValidationBusy) {
		t.Fatalf("duplicate admission: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("engine calls %d", calls.Load())
	}
	other := xmlPilot(t, []byte(xmlFixture))
	other.src.raw = []byte("changed source")
	_, err = other.checker(t, nil).Check(t.Context(), other.rc, other.item.ID)
	if !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("changed bytes admitted: %v", err)
	}
}
