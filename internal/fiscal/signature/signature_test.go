package signature

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/" + name)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func testPolicy(t *testing.T) Policy {
	t.Helper()
	rb, _ := pem.Decode(fixture(t, "root.cert.txt"))
	lb, _ := pem.Decode(fixture(t, "leaf.cert.txt"))
	if rb == nil || lb == nil {
		t.Fatal("PEM")
	}
	root, e := x509.ParseCertificate(rb.Bytes)
	if e != nil {
		t.Fatal(e)
	}
	leaf, e := x509.ParseCertificate(lb.Bytes)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(leaf.Raw)
	return Policy{Roots: []*x509.Certificate{root}, AllowedSignerSHA256: []string{hex.EncodeToString(h[:])}, EvaluationTime: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)}
}
func replaceOnce(t *testing.T, raw []byte, old, new string) []byte {
	t.Helper()
	if !bytes.Contains(raw, []byte(old)) {
		t.Fatalf("fixture missing %q", old)
	}
	return bytes.Replace(raw, []byte(old), []byte(new), 1)
}
func TestIndependentSignedInvoiceAndPolicy(t *testing.T) {
	v := New()
	p := testPolicy(t)
	raw := fixture(t, "signed_invoice.xml")
	r := v.Verify(context.Background(), raw, p)
	if r.Integrity != Pass || r.Signer != Pass || r.Revocation != NotChecked || r.TrustDomain != SyntheticTest || r.CoveredElement != "{"+invoiceNS+"}Invoice" {
		t.Fatalf("positive synthetic signature: %+v", r)
	}
	if r.RawSHA256 == "" || r.SignerSHA256 == "" {
		t.Fatalf("missing provenance: %+v", r)
	}
	badPolicy := p
	badPolicy.Roots = []*x509.Certificate{p.Roots[0]}
	badPolicy.AllowedSignerSHA256 = []string{strings.Repeat("0", 64)}
	if got := v.Verify(context.Background(), raw, badPolicy); got.Signer != Reject || got.Integrity == Pass {
		t.Fatalf("unknown signer: %+v", got)
	}
	badPolicy = p
	badPolicy.Roots = []*x509.Certificate{p.Roots[0], nil}
	if got := v.Verify(context.Background(), raw, badPolicy); got.Signer != Reject {
		t.Fatalf("invalid root set: %+v", got)
	}
	badPolicy = p
	badPolicy.EvaluationTime = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	if got := v.Verify(context.Background(), raw, badPolicy); got.Signer != Reject {
		t.Fatalf("not yet valid: %+v", got)
	}
	badPolicy = p
	badPolicy.EvaluationTime = time.Date(2027, 11, 12, 12, 0, 0, 0, time.UTC)
	if got := v.Verify(context.Background(), raw, badPolicy); got.Signer != Reject {
		t.Fatalf("expired: %+v", got)
	}
	badPolicy = p
	badPolicy.Roots = nil
	if got := v.Verify(context.Background(), raw, badPolicy); got.Signer != Unavailable || got.Integrity != Unavailable || got.TrustDomain != Unconfigured {
		t.Fatalf("unconfigured trust: %+v", got)
	}
}
func TestSignatureRejectsTamperAndAmbiguity(t *testing.T) {
	v := New()
	p := testPolicy(t)
	raw := fixture(t, "signed_invoice.xml")
	sigStart := bytes.Index(raw, []byte("<ds:Signature "))
	sigEnd := bytes.Index(raw, []byte("</ds:Signature>")) + len("</ds:Signature>")
	if sigStart < 0 || sigEnd < len("</ds:Signature>") {
		t.Fatal("signature fixture shape")
	}
	twoSignatures := append(append(append([]byte{}, raw[:sigEnd]...), raw[sigStart:sigEnd]...), raw[sigEnd:]...)
	unsigned := append(append([]byte{}, raw[:sigStart]...), raw[sigEnd:]...)
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"content", replaceOnce(t, raw, "GIB20090000000001", "XIB20090000000001"), Reject},
		{"digest", replaceOnce(t, raw, "<ds:DigestValue>Y", "<ds:DigestValue>Z"), Reject},
		{"signature", replaceOnce(t, raw, "<ds:SignatureValue>P", "<ds:SignatureValue>Q"), Reject},
		{"external reference", replaceOnce(t, raw, `Reference URI=""`, `Reference URI="https://example.invalid/a"`), Unsupported},
		{"unknown algorithm", replaceOnce(t, raw, algRSASHA256, "urn:unsupported-signature"), Unsupported},
		{"unknown canonicalization", replaceOnce(t, raw, algExcC14N, "urn:unsupported-canonicalization"), Unsupported},
		{"unknown transform", replaceOnce(t, raw, algEnveloped, "urn:unsupported-transform"), Unsupported},
		{"second signed external reference", fixture(t, "second_reference_invoice.xml"), Unsupported},
		{"second signed root reference", replaceOnce(t, fixture(t, "second_reference_invoice.xml"), `URI="#missing"`, `URI=""`), Reject},
		{"two signatures", twoSignatures, Reject},
		{"missing signature", unsigned, Reject},
		{"wrong root", bytes.Replace(bytes.Replace(raw, []byte("<Invoice "), []byte("<Other "), 1), []byte("</Invoice>"), []byte("</Other>"), 1), Reject},
		{"duplicate ID", replaceOnce(t, raw, "<Invoice ", `<Invoice Id="x" `), Unsupported},
		{"duplicate expanded attribute", replaceOnce(t, raw, "<Invoice ", `<Invoice xmlns:a="urn:dup" xmlns:b="urn:dup" a:x="1" b:x="2" `), Reject},
		{"malformed UTF8", bytes.Replace(raw, []byte("GIB20090000000001"), []byte{'G', 'I', 'B', 0xff}, 1), Reject},
		{"nested invoice wrapping", replaceOnce(t, raw, "<ds:Signature ", `<Invoice xmlns="`+invoiceNS+`"/><ds:Signature `), Reject},
		{"doctype", append([]byte(`<!DOCTYPE Invoice [<!ENTITY e "x">]>`), raw...), Unsupported},
		{"oversize", bytes.Repeat([]byte("x"), maxBytes+1), ResourceLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := v.Verify(context.Background(), tc.raw, p)
			if got.Integrity != tc.want {
				t.Fatalf("got %s want %s (signer %s)", got.Integrity, tc.want, got.Signer)
			}
			if got.Revocation != NotChecked || got.TrustDomain != SyntheticTest {
				t.Fatalf("trust promoted: %+v", got)
			}
		})
	}
}
func TestSignatureBoundsAndCancellation(t *testing.T) {
	v := New()
	p := testPolicy(t)
	raw := fixture(t, "signed_invoice.xml")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := v.Verify(ctx, raw, p); got.Integrity != ResourceLimit {
		t.Fatalf("cancel: %+v", got)
	}
	globalGate <- struct{}{}
	globalGate <- struct{}{}
	if got := New().Verify(context.Background(), raw, p); got.Integrity != ResourceLimit {
		t.Fatalf("admission: %+v", got)
	}
	<-globalGate
	<-globalGate
	// Compact comments are charged before etree builds its tree.
	comments := replaceOnce(t, raw, "<ds:Signature ", strings.Repeat("<!--x-->", maxNodes)+"<ds:Signature ")
	if got := v.Verify(context.Background(), comments, p); got.Integrity != ResourceLimit {
		t.Fatalf("node cap: %+v", got)
	}
	deep := replaceOnce(t, raw, "<ds:Signature ", strings.Repeat("<x>", maxDepth)+"<ds:Signature ")
	if got := v.Verify(context.Background(), deep, p); got.Integrity != ResourceLimit {
		t.Fatalf("depth cap: %+v", got)
	}
	// Exclusive C14N omits comments. A nearly 2 MiB signed Invoice remains
	// valid, so the bound is exercised on accepted content rather than only
	// on an early-rejected string.
	largeComment := append([]byte("<!--"), bytes.Repeat([]byte("x"), 1900000)...)
	largeComment = append(largeComment, []byte("-->")...)
	large := bytes.Replace(raw, []byte("<ds:Signature "), append(largeComment, []byte("<ds:Signature ")...), 1)
	if len(large) > maxBytes {
		t.Fatalf("fixture too large: %d", len(large))
	}
	if got := v.Verify(context.Background(), large, p); got.Integrity != Pass || got.Signer != Pass {
		t.Fatalf("near-maximum signed invoice (%d bytes): %+v", len(large), got)
	}
}

func TestSignerUsagePolicy(t *testing.T) {
	p := testPolicy(t)
	block, _ := pem.Decode(fixture(t, "leaf.cert.txt"))
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(leaf.Raw)
	f := hex.EncodeToString(h[:])
	wrongUsage := *leaf
	wrongUsage.KeyUsage = x509.KeyUsageKeyEncipherment
	if err := checkSigner(&wrongUsage, p, f); err == nil {
		t.Fatal("wrong key usage accepted")
	}
	wrongUsage = *leaf
	wrongUsage.IsCA = true
	if err := checkSigner(&wrongUsage, p, f); err == nil {
		t.Fatal("CA as signer accepted")
	}
}

func TestPolicyRootCap(t *testing.T) {
	p := testPolicy(t)
	p.Roots = []*x509.Certificate{p.Roots[0], p.Roots[0], p.Roots[0], p.Roots[0], p.Roots[0]}
	if got := New().Verify(context.Background(), fixture(t, "signed_invoice.xml"), p); got.Signer != ResourceLimit {
		t.Fatalf("root count: %+v", got)
	}
}
