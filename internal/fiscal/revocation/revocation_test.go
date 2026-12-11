package revocation

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"testing"
	"time"
)

var testTime = time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)

type fixture struct {
	in     Input
	issuer *x509.Certificate
	key    ed25519.PrivateKey
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{3}, 32)))
	issuerDER, err := x509.CreateCertificate(bytes.NewReader(bytes.Repeat([]byte{7}, 64)), &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test issuer"},
		NotBefore: testTime.Add(-48 * time.Hour), NotAfter: testTime.Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId: []byte{1, 2, 3, 4},
	}, &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test issuer"},
		NotBefore: testTime.Add(-48 * time.Hour), NotAfter: testTime.Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId: []byte{1, 2, 3, 4}}, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := x509.ParseCertificate(issuerDER)
	if err != nil {
		t.Fatal(err)
	}
	_, leafKey, _ := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{4}, 32)))
	leafDER, err := x509.CreateCertificate(bytes.NewReader(bytes.Repeat([]byte{8}, 64)), &x509.Certificate{
		SerialNumber: big.NewInt(42), Subject: pkix.Name{CommonName: "test leaf"},
		NotBefore: testTime.Add(-24 * time.Hour), NotAfter: testTime.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}, issuer, leafKey.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{in: Input{IssuerDER: issuerDER, LeafDER: leafDER, EvaluationTime: testTime}, issuer: issuer, key: key}
	f.crl(t, nil, nil, testTime.Add(-time.Hour), testTime.Add(time.Hour))
	return f
}

func (f *fixture) crl(t *testing.T, entries []x509.RevocationListEntry, extra []pkix.Extension, from, to time.Time) {
	t.Helper()
	der, err := x509.CreateRevocationList(bytes.NewReader(bytes.Repeat([]byte{9}, 64)), &x509.RevocationList{
		Number: big.NewInt(1), ThisUpdate: from, NextUpdate: to,
		RevokedCertificateEntries: entries, ExtraExtensions: extra,
	}, f.issuer, f.key)
	if err != nil {
		t.Fatal(err)
	}
	f.in.CRLDER = der
}

func TestDirectCRL(t *testing.T) {
	f := newFixture(t)
	good := Check(context.Background(), f.in)
	if good.Outcome != Good || good.Reason != "SERIAL_NOT_LISTED" || good.CRLNumber != "1" {
		t.Fatalf("good: %+v", good)
	}
	if again := Check(context.Background(), f.in); again != good {
		t.Fatalf("nondeterministic: %+v %+v", good, again)
	}
	f.crl(t, []x509.RevocationListEntry{{SerialNumber: big.NewInt(42), RevocationTime: testTime.Add(-2 * time.Hour)}}, nil, testTime.Add(-time.Hour), testTime.Add(time.Hour))
	if got := Check(context.Background(), f.in); got.Outcome != Revoked {
		t.Fatalf("revoked: %+v", got)
	}
}

func TestFailClosed(t *testing.T) {
	f := newFixture(t)
	base := f.in
	assert := func(name string, in Input, reason string) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			got := Check(context.Background(), in)
			if got.Outcome != Indeterminate || got.Reason != reason {
				t.Fatalf("%+v", got)
			}
		})
	}
	assert("truncated", Input{IssuerDER: base.IssuerDER, LeafDER: base.LeafDER, CRLDER: base.CRLDER[:len(base.CRLDER)-1], EvaluationTime: testTime}, "CRL_MALFORMED")
	in := base
	in.CRLDER = append(bytes.Clone(base.CRLDER), 0)
	assert("trailing", in, "CRL_MALFORMED")
	in = base
	in.CRLDER = make([]byte, maxCRLBytes+1)
	assert("limit", in, "INPUT_LIMIT")
	in = base
	in.EvaluationTime = testTime.Add(-2 * time.Hour)
	assert("future", in, "CRL_TIME_INVALID")
	in = base
	in.EvaluationTime = testTime.Add(2 * time.Hour)
	assert("stale", in, "CRL_TIME_INVALID")
	in = base
	in.EvaluationTime = testTime.Add(time.Hour)
	assert("exact next update", in, "CRL_TIME_INVALID")
	f.crl(t, nil, nil, testTime.Add(-49*time.Hour), testTime.Add(time.Hour))
	assert("issuer not valid when CRL issued", f.in, "ISSUER_NOT_VALID_AT_CRL_ISSUANCE")
	in = base
	in.EvaluationTime = testTime.Add(25 * time.Hour)
	assert("leaf expired", in, "CERTIFICATE_TIME_INVALID")
	for _, tc := range []struct {
		name string
		oid  asn1.ObjectIdentifier
	}{{"delta", oidDeltaCRL}, {"scope", oidIssuingDP}, {"freshest", oidFreshestCRL}} {
		f.crl(t, nil, []pkix.Extension{{Id: tc.oid, Value: []byte{5, 0}}}, testTime.Add(-time.Hour), testTime.Add(time.Hour))
		assert(tc.name, f.in, "UNSUPPORTED_CRL_SCOPE_OR_EXTENSION")
	}
	f.crl(t, []x509.RevocationListEntry{{SerialNumber: big.NewInt(42), RevocationTime: testTime.Add(-2 * time.Hour), ExtraExtensions: []pkix.Extension{{Id: oidCertificateIssuer, Value: []byte{5, 0}}}}}, nil, testTime.Add(-time.Hour), testTime.Add(time.Hour))
	assert("indirect entry", f.in, "UNSUPPORTED_CRL_SCOPE_OR_EXTENSION")
	for _, reason := range []int{7, 8, 11} {
		f.crl(t, []x509.RevocationListEntry{{SerialNumber: big.NewInt(42), RevocationTime: testTime.Add(-2 * time.Hour), ReasonCode: reason}}, nil, testTime.Add(-time.Hour), testTime.Add(time.Hour))
		assert("unsupported reason "+big.NewInt(int64(reason)).String(), f.in, "CRL_REASON_UNSUPPORTED")
	}
	f.crl(t, nil, []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 2, 3, 4}, Critical: true, Value: []byte{5, 0}}}, testTime.Add(-time.Hour), testTime.Add(time.Hour))
	assert("critical", f.in, "UNSUPPORTED_CRL_SCOPE_OR_EXTENSION")
	// Change only the CRL signature while preserving parseable DER.
	in = base
	in.CRLDER = bytes.Clone(base.CRLDER)
	in.CRLDER[len(in.CRLDER)-1] ^= 1
	assert("signature", in, "CRL_SIGNATURE_INVALID")
	in = base
	in.LeafDER = bytes.Clone(base.LeafDER)
	in.LeafDER[len(in.LeafDER)-1] ^= 1
	assert("leaf signature", in, "LEAF_ISSUER_MISMATCH")
	_, otherKey, _ := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{5}, 32)))
	otherDER, err := x509.CreateCertificate(bytes.NewReader(bytes.Repeat([]byte{6}, 64)), &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "other issuer"},
		NotBefore: testTime.Add(-48 * time.Hour), NotAfter: testTime.Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId: []byte{5, 6, 7, 8},
	}, &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "other issuer"},
		NotBefore: testTime.Add(-48 * time.Hour), NotAfter: testTime.Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId: []byte{5, 6, 7, 8},
	}, otherKey.Public(), otherKey)
	if err != nil {
		t.Fatal(err)
	}
	in = base
	in.IssuerDER = otherDER
	assert("wrong issuer", in, "LEAF_ISSUER_MISMATCH")
	badIssuerDER, err := x509.CreateCertificate(bytes.NewReader(bytes.Repeat([]byte{10}, 64)), &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: f.issuer.Subject,
		NotBefore: testTime.Add(-48 * time.Hour), NotAfter: testTime.Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		SubjectKeyId: bytes.Clone(f.issuer.SubjectKeyId),
	}, f.issuer, f.key.Public(), f.key)
	if err != nil {
		t.Fatal(err)
	}
	in = base
	in.IssuerDER = badIssuerDER
	assert("issuer lacks CRL signing", in, "ISSUER_NOT_AUTHORIZED")
	f.crl(t, []x509.RevocationListEntry{
		{SerialNumber: big.NewInt(42), RevocationTime: testTime.Add(-2 * time.Hour)},
		{SerialNumber: big.NewInt(42), RevocationTime: testTime.Add(-2 * time.Hour)},
	}, nil, testTime.Add(-time.Hour), testTime.Add(time.Hour))
	assert("duplicate serial even when revoked", f.in, "CRL_ENTRY_DUPLICATE")
	oldSKI := bytes.Clone(f.issuer.SubjectKeyId)
	f.issuer.SubjectKeyId = []byte{9, 9, 9}
	f.crl(t, nil, nil, testTime.Add(-time.Hour), testTime.Add(time.Hour))
	f.issuer.SubjectKeyId = oldSKI
	assert("authority key mismatch", f.in, "CRL_ISSUER_MISMATCH")
	globalGate <- struct{}{}
	globalGate <- struct{}{}
	assert("admission", base, "RESOURCE_BUSY")
	<-globalGate
	<-globalGate
	if boundedKey(&struct{}{}) {
		t.Fatal("unsupported key accepted")
	}
	if boundedKey(&rsa.PublicKey{N: new(big.Int).Lsh(big.NewInt(1), 1023), E: 65537}) || boundedKey(&rsa.PublicKey{N: new(big.Int).Lsh(big.NewInt(1), 4096), E: 65537}) {
		t.Fatal("oversized or undersized RSA accepted")
	}
	if supportedExtensions(&x509.RevocationList{Extensions: []pkix.Extension{{Id: oidCRLNumber}, {Id: oidCRLNumber}}}) {
		t.Fatal("duplicate CRL extension accepted")
	}
	got := Check(context.Background(), base)
	if got.Outcome != Good {
		t.Fatalf("base: %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := Check(ctx, base); got.Outcome != Indeterminate || got.Reason != "CANCELED" {
		t.Fatalf("cancel: %+v", got)
	}
}
