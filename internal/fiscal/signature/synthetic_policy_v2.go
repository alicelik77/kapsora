package signature

import (
	"crypto/sha256"
	"crypto/x509"
	"embed"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"time"
)

//go:embed testdata/v2/root.cert.txt testdata/v2/leaf.cert.txt testdata/v2/signed_invoice.xml testdata/v2/good.crl.der testdata/v2/revoked.crl.der
var publicV2Fixtures embed.FS

const SyntheticPolicyIDV2 = "kapsora-synthetic-signature-policy-v2"
const SyntheticPolicyVersionV2 = "kapsora-synthetic-invoice-signature-v2"
const SyntheticFixtureKeyV2 = "signed-invoice-v2"
const SyntheticSignedInvoiceV2SHA256 = "87d59982bad7f0915be129f44dfa33cf07c929019280d3519aad64c20182ee62"
const SyntheticRootV2SHA256 = "b000f8531c1d001efbace4625c00f14439781fccf7058b54faaa5bf95b312247"
const SyntheticLeafV2SHA256 = "eb1a8f081beb8ba55bc98a468033bcd96a4db900b75f1e1b0d9e4d98cf031c73"
const SyntheticGoodCRLV2SHA256 = "d56b4c16ec1fe9637802fb8b4d8131e2ce21e72c8fccb908889e46e099128a65"
const SyntheticRevokedCRLV2SHA256 = "86ba29be5a2c375654fdb88607d2206f5fe0953a19c7101c4ed853cc59adf0a0"

func SyntheticPolicyV2() (Policy, SyntheticPolicyInfo, error) {
	var empty Policy
	var info SyntheticPolicyInfo
	root, err := publicV2Cert("testdata/v2/root.cert.txt")
	if err != nil {
		return empty, info, err
	}
	leaf, err := publicV2Cert("testdata/v2/leaf.cert.txt")
	if err != nil {
		return empty, info, err
	}
	rh := sha256.Sum256(root.Raw)
	lh := sha256.Sum256(leaf.Raw)
	if hex.EncodeToString(rh[:]) != SyntheticRootV2SHA256 || hex.EncodeToString(lh[:]) != SyntheticLeafV2SHA256 {
		return empty, info, errors.New("synthetic v2 certificate fixture unavailable")
	}
	info = SyntheticPolicyInfo{ID: SyntheticPolicyIDV2, Version: SyntheticPolicyVersionV2, TrustDomain: SyntheticTest, RootSHA256: hex.EncodeToString(rh[:]), AllowedSignerSHA256: hex.EncodeToString(lh[:]), EvaluationTime: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)}
	ph := sha256.Sum256([]byte(info.ID + "\x00" + info.Version + "\x00" + info.RootSHA256 + "\x00" + info.AllowedSignerSHA256 + "\x00" + info.EvaluationTime.Format(time.RFC3339Nano) + "\x00" + SyntheticFixtureKeyV2 + "\x00" + SyntheticSignedInvoiceV2SHA256))
	info.PolicySHA256 = hex.EncodeToString(ph[:])
	return Policy{Roots: []*x509.Certificate{root}, AllowedSignerSHA256: []string{info.AllowedSignerSHA256}, EvaluationTime: info.EvaluationTime}, info, nil
}
func publicV2Cert(name string) (*x509.Certificate, error) {
	b, err := publicV2Fixtures.ReadFile(name)
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(b)
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		return nil, errors.New("synthetic certificate unavailable")
	}
	return x509.ParseCertificate(block.Bytes)
}
func SyntheticLeafV2DER() []byte {
	leaf, err := publicV2Cert("testdata/v2/leaf.cert.txt")
	if err != nil {
		return nil
	}
	return append([]byte(nil), leaf.Raw...)
}
func SyntheticSignedInvoiceV2() ([]byte, error) {
	b, err := publicV2Fixtures.ReadFile("testdata/v2/signed_invoice.xml")
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != SyntheticSignedInvoiceV2SHA256 {
		return nil, errors.New("synthetic signature fixture unavailable")
	}
	return append([]byte(nil), b...), nil
}
func SyntheticCRLV2(revoked bool) ([]byte, error) {
	name := "testdata/v2/good.crl.der"
	if revoked {
		name = "testdata/v2/revoked.crl.der"
	}
	b, err := publicV2Fixtures.ReadFile(name)
	if err != nil {
		return nil, err
	}
	want := SyntheticGoodCRLV2SHA256
	if revoked {
		want = SyntheticRevokedCRLV2SHA256
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != want {
		return nil, errors.New("synthetic v2 CRL fixture unavailable")
	}
	return append([]byte(nil), b...), nil
}
