package revocation

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/fiscal/signature"
)

func TestPublicV2Fixture(t *testing.T) {
	base := filepath.Join("..", "signature", "testdata", "v2")
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	cert := func(name string) *x509.Certificate {
		t.Helper()
		block, rest := pem.Decode(read(name))
		if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
			t.Fatalf("bad PEM %s", name)
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	root, leaf := cert("root.cert.txt"), cert("leaf.cert.txt")
	checkHash := func(name string, b []byte, want string) {
		t.Helper()
		h := sha256.Sum256(b)
		if got := hex.EncodeToString(h[:]); got != want {
			t.Fatalf("%s hash %s", name, got)
		}
	}
	checkHash("root DER", root.Raw, "b000f8531c1d001efbace4625c00f14439781fccf7058b54faaa5bf95b312247")
	checkHash("leaf DER", leaf.Raw, "eb1a8f081beb8ba55bc98a468033bcd96a4db900b75f1e1b0d9e4d98cf031c73")
	raw := read("signed_invoice.xml")
	checkHash("invoice", raw, "87d59982bad7f0915be129f44dfa33cf07c929019280d3519aad64c20182ee62")
	at := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	sig := signature.New().Verify(context.Background(), raw, signature.Policy{Roots: []*x509.Certificate{root}, AllowedSignerSHA256: []string{"eb1a8f081beb8ba55bc98a468033bcd96a4db900b75f1e1b0d9e4d98cf031c73"}, EvaluationTime: at})
	if sig.Integrity != signature.Pass || sig.Signer != signature.Pass {
		t.Fatalf("signature: %+v", sig)
	}
	for _, tc := range []struct{ name, hash, outcome string }{
		{"good.crl.der", "d56b4c16ec1fe9637802fb8b4d8131e2ce21e72c8fccb908889e46e099128a65", Good},
		{"revoked.crl.der", "86ba29be5a2c375654fdb88607d2206f5fe0953a19c7101c4ed853cc59adf0a0", Revoked},
	} {
		crl := read(tc.name)
		checkHash(tc.name, crl, tc.hash)
		e := Check(context.Background(), Input{IssuerDER: root.Raw, LeafDER: leaf.Raw, CRLDER: crl, EvaluationTime: at})
		if e.Outcome != tc.outcome {
			t.Fatalf("%s: %+v", tc.name, e)
		}
	}
}
