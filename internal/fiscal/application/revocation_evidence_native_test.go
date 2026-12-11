package application_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/google/uuid"

	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/signature"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestSyntheticCRLEvidenceBoundHistoryAndFinancialIsolation(t *testing.T) {
	raw, err := signature.SyntheticSignedInvoiceV2()
	if err != nil {
		t.Fatal(err)
	}
	p := signaturePilot(t, raw)
	before, err := dbtest.TenantFinancialFingerprint(t.Context(), p.h.Admin, p.rc.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	sig := signatureService(t, p, signature.New(), true)
	signed, err := sig.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion)
	if err != nil || signed.Evidence == nil || signed.Evidence.Integrity != signature.Pass || signed.Evidence.Signer != signature.Pass {
		t.Fatalf("v2 signature: %+v %v", signed, err)
	}
	_, info, err := signature.SyntheticPolicyV2()
	if err != nil {
		t.Fatal(err)
	}
	if signed.Evidence.PolicySHA256 != info.PolicySHA256 || signed.Evidence.PolicyVersion != info.Version || signed.Evidence.FixtureKey != signature.SyntheticFixtureKeyV2 {
		t.Fatalf("v2 policy mismatch: %+v", signed.Evidence)
	}
	svc := fiscal.NewRevocationEvidenceService(sig)
	good, err := signature.SyntheticCRLV2(false)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := signature.SyntheticCRLV2(true)
	if err != nil {
		t.Fatal(err)
	}
	first, err := svc.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion, signed.Evidence.ID, good)
	if err != nil || first.Evidence.Outcome != "GOOD" || first.Reused {
		t.Fatalf("good: %+v %v", first, err)
	}
	second, err := svc.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion, signed.Evidence.ID, bad)
	if err != nil || second.Evidence.Outcome != "REVOKED" || second.Evidence.ID == first.Evidence.ID {
		t.Fatalf("revoked: %+v %v", second, err)
	}
	again, err := svc.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion, signed.Evidence.ID, good)
	if err != nil || !again.Reused || again.Evidence.ID != first.Evidence.ID {
		t.Fatalf("reuse: %+v %v", again, err)
	}
	history, err := svc.Get(t.Context(), p.rc, p.item.ID, uuid.Nil)
	if err != nil || len(history.Evidence) != 2 || history.NextCursor != "" {
		t.Fatalf("history: %+v %v", history, err)
	}
	var stored []byte
	if err = p.h.Admin.QueryRow(t.Context(), `SELECT crl_der FROM fiscal.revocation_evidence WHERE id=$1`, first.Evidence.ID).Scan(&stored); err != nil || !bytes.Equal(stored, good) {
		t.Fatalf("immutable source bytes: %v", err)
	}
	for _, q := range []string{`UPDATE fiscal.revocation_evidence SET outcome='REVOKED' WHERE id=$1`, `DELETE FROM fiscal.revocation_evidence WHERE id=$1`} {
		if _, err = p.h.Admin.Exec(t.Context(), q, first.Evidence.ID); err == nil {
			t.Fatal("CRL evidence mutable")
		}
	}
	if _, err = svc.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion, uuid.New(), good); !errors.Is(err, fiscal.ErrRevocationSignature) {
		t.Fatalf("foreign signature ID: %v", err)
	}
	if _, err = svc.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion+1, signed.Evidence.ID, good); !errors.Is(err, fiscal.ErrVersion) {
		t.Fatalf("stale version: %v", err)
	}
	if _, err = svc.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion, signed.Evidence.ID, []byte("bad")); !errors.Is(err, fiscal.ErrRevocationMalformed) {
		t.Fatalf("malformed CRL: %v", err)
	}
	p.src.visible = false
	if _, err = svc.Get(t.Context(), p.rc, p.item.ID, uuid.Nil); !errors.Is(err, fiscal.ErrNotFound) {
		t.Fatalf("hidden source: %v", err)
	}
	if _, err = svc.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion, signed.Evidence.ID, good); !errors.Is(err, fiscal.ErrNotFound) {
		t.Fatalf("hidden check: %v", err)
	}
	p.src.visible = true
	after, err := dbtest.TenantFinancialFingerprint(t.Context(), p.h.Admin, p.rc.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("financial fingerprint changed")
	}
}

func TestSyntheticCRLEvidenceConcurrentAndRuntimeDisabled(t *testing.T) {
	raw, err := signature.SyntheticSignedInvoiceV2()
	if err != nil {
		t.Fatal(err)
	}
	p := signaturePilot(t, raw)
	sig := signatureService(t, p, signature.New(), true)
	signed, err := sig.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion)
	if err != nil || signed.Evidence == nil {
		t.Fatalf("signature: %v", err)
	}
	good, err := signature.SyntheticCRLV2(false)
	if err != nil {
		t.Fatal(err)
	}
	svc := fiscal.NewRevocationEvidenceService(sig)
	var wg sync.WaitGroup
	results := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := svc.Check(context.Background(), p.rc, p.item.ID, p.item.RowVersion, signed.Evidence.ID, good)
			if e == nil && v.Evidence.Outcome != "GOOD" {
				e = errors.New("wrong outcome")
			}
			results <- e
		}()
	}
	wg.Wait()
	close(results)
	for e := range results {
		if e != nil {
			t.Fatalf("concurrent check: %v", e)
		}
	}
	var n int
	if err = p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM fiscal.revocation_evidence WHERE tenant_id=$1 AND inbox_id=$2`, p.rc.TenantID, p.item.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("duplicate rows: %d %v", n, err)
	}
	disabled := fiscal.NewRevocationEvidenceService(signatureService(t, p, signature.New(), false))
	if _, err = disabled.Check(t.Context(), p.rc, p.item.ID, p.item.RowVersion, signed.Evidence.ID, good); !errors.Is(err, fiscal.ErrRevocationUnavailable) {
		t.Fatalf("disabled: %v", err)
	}
}
