// Package revocation checks a supplied, complete and direct CRL offline.
// It does not establish a production trust anchor or fetch revocation data.
package revocation

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"time"
)

const EngineVersion = "offline-direct-crl-v1"

const (
	Good          = "GOOD"
	Revoked       = "REVOKED"
	Indeterminate = "INDETERMINATE"
)

const (
	maxCertificateBytes = 64 << 10
	maxCRLBytes         = 1 << 20
	maxEntries          = 10000
)

var (
	oidAuthorityKeyID    = asn1.ObjectIdentifier{2, 5, 29, 35}
	oidCRLNumber         = asn1.ObjectIdentifier{2, 5, 29, 20}
	oidDeltaCRL          = asn1.ObjectIdentifier{2, 5, 29, 27}
	oidIssuingDP         = asn1.ObjectIdentifier{2, 5, 29, 28}
	oidFreshestCRL       = asn1.ObjectIdentifier{2, 5, 29, 46}
	oidCertificateIssuer = asn1.ObjectIdentifier{2, 5, 29, 29}
	oidReasonCode        = asn1.ObjectIdentifier{2, 5, 29, 21}
	globalGate           = make(chan struct{}, 2)
)

// Input contains only caller-supplied bytes. IssuerDER is an explicit CRL
// issuer, not an implicitly trusted root. EvaluationTime must be nonzero.
type Input struct {
	IssuerDER      []byte
	LeafDER        []byte
	CRLDER         []byte
	EvaluationTime time.Time
}

// Evidence is deterministic for identical input. GOOD means this one CRL
// covers the direct issuer and does not list the leaf at EvaluationTime.
// It does not establish chain trust, certificate policy, or live status.
type Evidence struct {
	EngineVersion  string
	Outcome        string
	Reason         string
	IssuerSHA256   string
	LeafSHA256     string
	CRLSHA256      string
	EvaluationTime time.Time
	ThisUpdate     time.Time
	NextUpdate     time.Time
	CRLNumber      string
}

// Check rejects malformed, stale, mismatched, unsupported, and over-limit
// input as INDETERMINATE. No network access or system root store is used.
func Check(ctx context.Context, in Input) Evidence {
	e := Evidence{EngineVersion: EngineVersion, Outcome: Indeterminate,
		EvaluationTime: in.EvaluationTime.UTC()}
	fail := func(reason string) Evidence { e.Reason = reason; return e }
	if ctx == nil || ctx.Err() != nil {
		return fail("CANCELED")
	}
	if len(in.IssuerDER) == 0 || len(in.IssuerDER) > maxCertificateBytes || len(in.LeafDER) == 0 || len(in.LeafDER) > maxCertificateBytes || len(in.CRLDER) == 0 || len(in.CRLDER) > maxCRLBytes {
		return fail("INPUT_LIMIT")
	}
	e.IssuerSHA256, e.LeafSHA256, e.CRLSHA256 = digest(in.IssuerDER), digest(in.LeafDER), digest(in.CRLDER)
	select {
	case globalGate <- struct{}{}:
		defer func() { <-globalGate }()
	default:
		return fail("RESOURCE_BUSY")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if in.EvaluationTime.IsZero() {
		return fail("EVALUATION_TIME_REQUIRED")
	}
	issuer, err := x509.ParseCertificate(in.IssuerDER)
	if err != nil || len(issuer.Raw) != len(in.IssuerDER) {
		return fail("ISSUER_MALFORMED")
	}
	leaf, err := x509.ParseCertificate(in.LeafDER)
	if err != nil || len(leaf.Raw) != len(in.LeafDER) {
		return fail("LEAF_MALFORMED")
	}
	if len(issuer.UnhandledCriticalExtensions) != 0 || len(leaf.UnhandledCriticalExtensions) != 0 {
		return fail("CERTIFICATE_EXTENSION_UNSUPPORTED")
	}
	if !boundedKey(issuer.PublicKey) || !boundedKey(leaf.PublicKey) {
		return fail("KEY_UNSUPPORTED")
	}
	crl, err := x509.ParseRevocationList(in.CRLDER)
	if err != nil || len(crl.Raw) != len(in.CRLDER) {
		return fail("CRL_MALFORMED")
	}
	e.ThisUpdate, e.NextUpdate = crl.ThisUpdate.UTC(), crl.NextUpdate.UTC()
	if crl.Number != nil {
		e.CRLNumber = crl.Number.String()
	}
	if ctx.Err() != nil {
		return fail("CANCELED")
	}
	if len(crl.RevokedCertificateEntries) > maxEntries {
		return fail("ENTRY_LIMIT")
	}
	if !issuer.IsCA || issuer.KeyUsage&x509.KeyUsageCRLSign == 0 || issuer.KeyUsage&x509.KeyUsageCertSign == 0 {
		return fail("ISSUER_NOT_AUTHORIZED")
	}
	if !bytes.Equal(leaf.RawIssuer, issuer.RawSubject) || leaf.CheckSignatureFrom(issuer) != nil {
		return fail("LEAF_ISSUER_MISMATCH")
	}
	if ctx.Err() != nil {
		return fail("CANCELED")
	}
	if len(issuer.SubjectKeyId) == 0 || len(crl.AuthorityKeyId) == 0 || !bytes.Equal(crl.RawIssuer, issuer.RawSubject) || !bytes.Equal(crl.AuthorityKeyId, issuer.SubjectKeyId) || (len(leaf.AuthorityKeyId) != 0 && !bytes.Equal(leaf.AuthorityKeyId, issuer.SubjectKeyId)) {
		return fail("CRL_ISSUER_MISMATCH")
	}
	if crl.CheckSignatureFrom(issuer) != nil {
		return fail("CRL_SIGNATURE_INVALID")
	}
	if ctx.Err() != nil {
		return fail("CANCELED")
	}
	if !supportedExtensions(crl) {
		return fail("UNSUPPORTED_CRL_SCOPE_OR_EXTENSION")
	}
	t := in.EvaluationTime
	if t.Before(issuer.NotBefore) || t.After(issuer.NotAfter) || t.Before(leaf.NotBefore) || t.After(leaf.NotAfter) {
		return fail("CERTIFICATE_TIME_INVALID")
	}
	if crl.ThisUpdate.Before(issuer.NotBefore) || crl.ThisUpdate.After(issuer.NotAfter) {
		return fail("ISSUER_NOT_VALID_AT_CRL_ISSUANCE")
	}
	if crl.ThisUpdate.IsZero() || crl.NextUpdate.IsZero() || !crl.NextUpdate.After(crl.ThisUpdate) || t.Before(crl.ThisUpdate) || !t.Before(crl.NextUpdate) {
		return fail("CRL_TIME_INVALID")
	}
	if leaf.SerialNumber == nil || leaf.SerialNumber.Sign() <= 0 {
		return fail("LEAF_SERIAL_INVALID")
	}
	seen := make(map[string]struct{}, len(crl.RevokedCertificateEntries))
	revoked := false
	for _, entry := range crl.RevokedCertificateEntries {
		if ctx.Err() != nil {
			return fail("CANCELED")
		}
		if entry.SerialNumber == nil || entry.SerialNumber.Sign() <= 0 || entry.RevocationTime.IsZero() || entry.RevocationTime.After(crl.ThisUpdate) {
			return fail("CRL_ENTRY_INVALID")
		}
		if !supportedReason(entry) {
			return fail("CRL_REASON_UNSUPPORTED")
		}
		key := entry.SerialNumber.String()
		if _, ok := seen[key]; ok {
			return fail("CRL_ENTRY_DUPLICATE")
		}
		seen[key] = struct{}{}
		if entry.SerialNumber.Cmp(leaf.SerialNumber) == 0 && !entry.RevocationTime.After(t) {
			revoked = true
		}
	}
	if revoked {
		e.Outcome, e.Reason = Revoked, "SERIAL_REVOKED"
		return e
	}
	e.Outcome, e.Reason = Good, "SERIAL_NOT_LISTED"
	return e
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func supportedExtensions(crl *x509.RevocationList) bool {
	seen := map[string]bool{}
	for _, ext := range crl.Extensions {
		id := ext.Id.String()
		if seen[id] {
			return false
		}
		seen[id] = true
		if ext.Id.Equal(oidDeltaCRL) || ext.Id.Equal(oidIssuingDP) || ext.Id.Equal(oidFreshestCRL) {
			return false
		}
		if !ext.Id.Equal(oidAuthorityKeyID) && !ext.Id.Equal(oidCRLNumber) {
			return false
		}
		if ext.Critical {
			return false
		}
	}
	for _, entry := range crl.RevokedCertificateEntries {
		entrySeen := map[string]bool{}
		for _, ext := range entry.Extensions {
			id := ext.Id.String()
			if entrySeen[id] || ext.Id.Equal(oidCertificateIssuer) || !ext.Id.Equal(oidReasonCode) || ext.Critical {
				return false
			}
			entrySeen[id] = true
		}
	}
	return true
}

func supportedReason(entry x509.RevocationListEntry) bool {
	// removeFromCRL is a delta-CRL operation. Values 7 and above 10 are
	// unassigned; applying them to a complete list is unsafe.
	if entry.ReasonCode == 7 || entry.ReasonCode == 8 || entry.ReasonCode < 0 || entry.ReasonCode > 10 {
		return false
	}
	return true
}

func boundedKey(key any) bool {
	switch k := key.(type) {
	case *rsa.PublicKey:
		return k.N != nil && k.N.BitLen() >= 2048 && k.N.BitLen() <= 4096 && k.E >= 3 && k.E <= 65537
	case *ecdsa.PublicKey:
		return k.Curve == elliptic.P256() || k.Curve == elliptic.P384()
	case ed25519.PublicKey:
		return len(k) == ed25519.PublicKeySize
	default:
		return false
	}
}
