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

//go:embed testdata/root.cert.txt testdata/leaf.cert.txt testdata/signed_invoice.xml
var publicTestCertificates embed.FS

const SyntheticPolicyID = "kapsora-synthetic-signature-policy-v1"
const SyntheticFixtureKey = "signed-invoice-v1"
const SyntheticSignedInvoiceSHA256 = "5dc9f9c82383033806221317af028f059674039f3567d443e27ec1474b290e56"

// SyntheticPolicyInfo contains public fixture identity only. The fixed
// evaluation time is part of this test policy, not a claim about current time.
type SyntheticPolicyInfo struct {
	ID                  string    `json:"id"`
	Version             string    `json:"version"`
	TrustDomain         string    `json:"trustDomain"`
	RootSHA256          string    `json:"rootSha256"`
	AllowedSignerSHA256 string    `json:"allowedSignerSha256"`
	EvaluationTime      time.Time `json:"evaluationTime"`
	PolicySHA256        string    `json:"policySha256"`
}

func SyntheticPolicy() (Policy, SyntheticPolicyInfo, error) {
	var empty Policy
	var info SyntheticPolicyInfo
	root, err := publicCert("testdata/root.cert.txt")
	if err != nil {
		return empty, info, err
	}
	leaf, err := publicCert("testdata/leaf.cert.txt")
	if err != nil {
		return empty, info, err
	}
	rh := sha256.Sum256(root.Raw)
	lh := sha256.Sum256(leaf.Raw)
	info = SyntheticPolicyInfo{ID: SyntheticPolicyID, Version: PolicyVersion, TrustDomain: SyntheticTest, RootSHA256: hex.EncodeToString(rh[:]), AllowedSignerSHA256: hex.EncodeToString(lh[:]), EvaluationTime: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)}
	ph := sha256.Sum256([]byte(info.ID + "\x00" + info.Version + "\x00" + info.RootSHA256 + "\x00" + info.AllowedSignerSHA256 + "\x00" + info.EvaluationTime.Format(time.RFC3339Nano) + "\x00" + SyntheticFixtureKey + "\x00" + SyntheticSignedInvoiceSHA256))
	info.PolicySHA256 = hex.EncodeToString(ph[:])
	return Policy{Roots: []*x509.Certificate{root}, AllowedSignerSHA256: []string{info.AllowedSignerSHA256}, EvaluationTime: info.EvaluationTime}, info, nil
}

func publicCert(name string) (*x509.Certificate, error) {
	b, err := publicTestCertificates.ReadFile(name)
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(b)
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		return nil, errors.New("synthetic certificate unavailable")
	}
	return x509.ParseCertificate(block.Bytes)
}

// SyntheticSignedInvoice returns a copy of the public, immutable example.
// It is never imported automatically or used as a trust anchor.
func SyntheticSignedInvoice() ([]byte, error) {
	b, err := publicTestCertificates.ReadFile("testdata/signed_invoice.xml")
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != SyntheticSignedInvoiceSHA256 {
		return nil, errors.New("synthetic signature fixture unavailable")
	}
	return append([]byte(nil), b...), nil
}
