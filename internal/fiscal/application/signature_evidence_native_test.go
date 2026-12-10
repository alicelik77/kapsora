package application_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/signature"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
)

type signatureEngineFunc func(context.Context, []byte, signature.Policy) signature.Result

func (f signatureEngineFunc) Verify(ctx context.Context, raw []byte, p signature.Policy) signature.Result {
	return f(ctx, raw, p)
}

func signaturePilot(t *testing.T, raw []byte) *xmlEvidencePilot {
	t.Helper()
	p := xmlPilot(t, raw)
	p.rc.Permissions[fiscal.PermissionSignatureVerify] = struct{}{}
	p.rc.PermissionScopes[fiscal.PermissionSignatureVerify] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: p.item.ProviderOrganizationID, Valid: true}}}
	return p
}

func signatureService(t *testing.T, p *xmlEvidencePilot, engine fiscal.SignatureVerifier, enabled bool) *fiscal.SignatureEvidenceService {
	t.Helper()
	s, err := fiscal.NewSignatureEvidenceService(p.inbox, engine, enabled)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSignatureEvidenceSignedTamperedAndImmutable(t *testing.T) {
	raw, err := signature.SyntheticSignedInvoice()
	if err != nil {
		t.Fatal(err)
	}
	p := signaturePilot(t, raw)
	s := signatureService(t, p, signature.New(), true)
	if err = s.CheckCapabilityAccess(t.Context(), p.rc); err != nil {
		t.Fatal(err)
	}
	view, err := s.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion)
	if err != nil || view.Evidence == nil || view.Evidence.Integrity != signature.Pass || view.Evidence.Signer != signature.Pass || view.Evidence.Revocation != signature.NotChecked || view.Evidence.TrustDomain != signature.SyntheticTest || view.Evidence.CoveredElement != "{urn:oasis:names:specification:ubl:schema:xsd:Invoice-2}Invoice" {
		t.Fatalf("signed source: %+v %v", view, err)
	}
	if view.Evidence.PolicySHA256 == "" || view.Evidence.RootSHA256 == "" || view.Evidence.SignerSHA256 != view.Evidence.AllowedSignerSHA256 || !view.Evidence.EvaluationAt.Equal(signaturePolicyTime(t)) {
		t.Fatalf("policy identity missing: %+v", view.Evidence)
	}
	again, err := s.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion)
	if err != nil || !again.Reused || again.Evidence == nil || again.Evidence.ID != view.Evidence.ID {
		t.Fatalf("reuse: %+v %v", again, err)
	}
	checker := p.rc
	checker.Permissions = make(map[string]struct{}, len(p.rc.Permissions))
	for code := range p.rc.Permissions {
		if code != fiscal.PermissionSignatureVerify {
			checker.Permissions[code] = struct{}{}
		}
	}
	checkerView, err := s.Get(t.Context(), checker, p.item.ID)
	if err != nil || checkerView.Evidence == nil || checkerView.Evidence.ID != view.Evidence.ID {
		t.Fatalf("read-only checker: %+v %v", checkerView, err)
	}
	if _, err = s.Check(t.Context(), checker, p.item.ID, p.item.RowVersion); !errors.Is(err, fiscal.ErrForbidden) {
		t.Fatalf("checker verification denied: %v", err)
	}
	p.src.visible = false
	if _, err = s.Get(t.Context(), checker, p.item.ID); !errors.Is(err, fiscal.ErrNotFound) {
		t.Fatalf("checker hidden source: %v", err)
	}
	p.src.visible = true
	item, err := p.inbox.Get(t.Context(), p.rc, p.item.ID)
	if err != nil || item.Item.RowVersion != p.item.RowVersion || item.Item.TrustStatus != "PARSED_UNVERIFIED" || item.Item.InvoiceID != nil {
		t.Fatalf("trust/financial change: %+v %v", item, err)
	}
	for _, q := range []string{`UPDATE fiscal.signature_evidence SET integrity_outcome='REJECT' WHERE id=$1`, `DELETE FROM fiscal.signature_evidence WHERE id=$1`} {
		if _, err := p.h.Admin.Exec(t.Context(), q, view.Evidence.ID); err == nil {
			t.Fatal("historical evidence was mutable")
		}
	}
	other := p.h.CreateTenant("SVO" + uuid.NewString()[:6])
	tx, err := p.h.App.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err = db.BindTenant(t.Context(), tx, db.TenantContext{TenantID: other}); err != nil {
		t.Fatal(err)
	}
	var visible int
	if err = tx.QueryRow(t.Context(), `SELECT count(*) FROM fiscal.signature_evidence WHERE id=$1`, view.Evidence.ID).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("RLS: %d %v", visible, err)
	}

	// A different source hash is a different evidence identity and cannot reuse PASS.
	tampered := bytes.Replace(raw, []byte("GIB20090000000001"), []byte("GIB20090000000002"), 1)
	if bytes.Equal(tampered, raw) {
		t.Fatal("fixture missing invoice number")
	}
	p2 := signaturePilot(t, tampered)
	v2, err := signatureService(t, p2, signature.New(), true).Check(t.Context(), p2.rc, p2.item.ID, p2.item.RowVersion)
	if err != nil || v2.Evidence == nil || v2.Evidence.Integrity != signature.Reject || v2.Evidence.RawSHA256 == view.Evidence.RawSHA256 {
		t.Fatalf("tampered source: %+v %v", v2, err)
	}
}

func signaturePolicyTime(t *testing.T) (atTime time.Time) {
	t.Helper()
	_, info, err := signature.SyntheticPolicy()
	if err != nil {
		t.Fatal(err)
	}
	return info.EvaluationTime
}

func TestSignatureEvidenceNoFalsePassAndCurrentGates(t *testing.T) {
	raw, err := signature.SyntheticSignedInvoice()
	if err != nil {
		t.Fatal(err)
	}
	p := signaturePilot(t, raw)
	version := p.item.RowVersion
	s := signatureService(t, p, nil, true)
	if _, err = s.Check(t.Context(), p.rc, p.item.ID, version+1); !errors.Is(err, fiscal.ErrVersion) {
		t.Fatalf("stale ETag: %v", err)
	}
	if err = s.CheckStoredAccess(t.Context(), p.rc, p.item.ID, version+1); !errors.Is(err, fiscal.ErrVersion) {
		t.Fatalf("stale replay ETag: %v", err)
	}
	view, err := s.Check(t.Context(), p.rc, p.item.ID, version)
	if err != nil || view.Evidence != nil || view.Attempt == nil || view.Attempt.Outcome != signature.Unavailable {
		t.Fatalf("unavailable verdict: %+v %v", view, err)
	}
	forged := signatureEngineFunc(func(ctx context.Context, b []byte, policy signature.Policy) signature.Result {
		r := signature.New().Verify(ctx, b, policy)
		r.RawSHA256 = hex.EncodeToString(sha256.New().Sum(nil))
		return r
	})
	view, err = signatureService(t, p, forged, true).Check(t.Context(), p.rc, p.item.ID, version)
	if err != nil || view.Evidence != nil || view.Attempt == nil {
		t.Fatalf("forged verdict persisted: %+v %v", view, err)
	}
	for _, deny := range []string{"source", "grant"} {
		t.Run(deny, func(t *testing.T) {
			q := signaturePilot(t, raw)
			eng := signatureEngineFunc(func(ctx context.Context, b []byte, policy signature.Policy) signature.Result {
				switch deny {
				case "source":
					q.src.visible = false
				case "grant":
					q.revoked.Store(true)
				}
				return signature.New().Verify(ctx, b, policy)
			})
			_, err := signatureService(t, q, eng, true).Check(t.Context(), q.rc, q.item.ID, q.item.RowVersion)
			if !errors.Is(err, fiscal.ErrNotFound) && !errors.Is(err, fiscal.ErrForbidden) {
				t.Fatalf("late denial: %v", err)
			}
			var n int
			if err = q.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM fiscal.signature_evidence WHERE tenant_id=$1`, q.rc.TenantID).Scan(&n); err != nil || n != 0 {
				t.Fatalf("denied result persisted: %d %v", n, err)
			}
		})
	}
	p.src.visible = false
	if err = s.CheckStoredAccess(t.Context(), p.rc, p.item.ID, version); !errors.Is(err, fiscal.ErrNotFound) {
		t.Fatalf("replay source denial: %v", err)
	}
}

func TestSignatureEvidenceRuntimeAndPermission(t *testing.T) {
	raw, err := signature.SyntheticSignedInvoice()
	if err != nil {
		t.Fatal(err)
	}
	p := signaturePilot(t, raw)
	s := signatureService(t, p, signature.New(), false)
	if _, err = s.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion); !errors.Is(err, fiscal.ErrSignatureUnavailable) {
		t.Fatalf("runtime disable: %v", err)
	}
	delete(p.rc.Permissions, fiscal.PermissionSignatureVerify)
	if err = s.CheckCapabilityAccess(t.Context(), p.rc); !errors.Is(err, fiscal.ErrForbidden) {
		t.Fatalf("capability permission: %v", err)
	}
}
