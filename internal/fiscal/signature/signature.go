// Package signature provides bounded, offline XMLDSig evidence for a single
// synthetic UBL Invoice. It does not establish fiscal validity or revocation.
package signature

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
)

const (
	Pass          = "PASS"
	Reject        = "REJECT"
	Unsupported   = "UNSUPPORTED"
	ResourceLimit = "RESOURCE_LIMIT"
	Unavailable   = "UNAVAILABLE"
	NotChecked    = "NOT_CHECKED"
	SyntheticTest = "SYNTHETIC_TEST"
	Unconfigured  = "UNCONFIGURED"
	PolicyVersion = "kapsora-synthetic-invoice-signature-v1"
	EngineVersion = "github.com/russellhaering/goxmldsig@v1.6.1"
	maxBytes      = 2 << 20
	maxDepth      = 64
	maxElements   = 10000
	maxNodes      = 20000
	maxAttrs      = 128
	maxScalar     = 64 << 10
	invoiceNS     = "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"
	extNS         = "urn:oasis:names:specification:ubl:schema:xsd:CommonExtensionComponents-2"
	dsigNS        = "http://www.w3.org/2000/09/xmldsig#"
	algExcC14N    = "http://www.w3.org/2001/10/xml-exc-c14n#"
	algEnveloped  = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
	algRSASHA256  = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
	algSHA256     = "http://www.w3.org/2001/04/xmlenc#sha256"
)

// Policy is an explicit, synthetic-only trust configuration. Roots and signer
// fingerprints are supplied by the caller; KeyInfo never supplies a root.
type Policy struct {
	Roots               []*x509.Certificate
	AllowedSignerSHA256 []string
	EvaluationTime      time.Time
}

type Result struct {
	RawSHA256      string
	EngineVersion  string
	PolicyVersion  string
	Integrity      string
	Signer         string
	Revocation     string
	TrustDomain    string
	SignerSHA256   string
	CoveredElement string
}

type Verifier struct{}

// All instances share one admission limit within a process.
var globalGate = make(chan struct{}, 2)

func New() *Verifier { return &Verifier{} }

func (v *Verifier) Verify(ctx context.Context, raw []byte, policy Policy) Result {
	r := Result{EngineVersion: EngineVersion, PolicyVersion: PolicyVersion, Integrity: Unavailable, Signer: Unavailable, Revocation: NotChecked, TrustDomain: Unconfigured}
	if len(policy.Roots) > 0 && len(policy.AllowedSignerSHA256) > 0 && !policy.EvaluationTime.IsZero() {
		r.TrustDomain = SyntheticTest
	}
	if v == nil {
		return r
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if len(raw) > maxBytes {
		r.Integrity = ResourceLimit
		r.Signer = ResourceLimit
		return r
	}
	h := sha256.Sum256(raw)
	r.RawSHA256 = hex.EncodeToString(h[:])
	select {
	case globalGate <- struct{}{}:
		defer func() { <-globalGate }()
	default:
		r.Integrity = ResourceLimit
		r.Signer = ResourceLimit
		return r
	}
	if ctx.Err() != nil {
		r.Integrity = ResourceLimit
		r.Signer = ResourceLimit
		return r
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	certDER, outcome := inspect(bounded, raw)
	if outcome != Pass {
		r.Integrity = outcome
		r.Signer = outcome
		return r
	}
	if len(policy.Roots) == 0 || len(policy.AllowedSignerSHA256) == 0 || policy.EvaluationTime.IsZero() {
		return r
	}
	if len(policy.Roots) > 4 || len(policy.AllowedSignerSHA256) > 8 {
		r.Integrity = ResourceLimit
		r.Signer = ResourceLimit
		return r
	}
	for _, root := range policy.Roots {
		if root != nil && len(root.Raw) > 12<<10 {
			r.Integrity = ResourceLimit
			r.Signer = ResourceLimit
			return r
		}
	}
	leaf, err := x509.ParseCertificate(certDER)
	if err != nil {
		r.Integrity = Reject
		r.Signer = Reject
		return r
	}
	f := sha256.Sum256(leaf.Raw)
	r.SignerSHA256 = hex.EncodeToString(f[:])
	if err = checkSigner(leaf, policy, r.SignerSHA256); err != nil {
		r.Integrity = NotChecked
		r.Signer = Reject
		return r
	}
	r.Signer = Pass
	if bounded.Err() != nil {
		r.Integrity = ResourceLimit
		return r
	}
	doc := etree.NewDocument()
	doc.ReadSettings.MaxDepth = maxDepth
	if err = doc.ReadFromBytes(raw); err != nil || doc.Root() == nil {
		r.Integrity = Reject
		return r
	}
	ctxSig := dsig.NewDefaultValidationContext(&dsig.MemoryX509CertificateStore{Roots: []*x509.Certificate{leaf}})
	ctxSig.Clock = dsig.NewFakeClockAt(policy.EvaluationTime)
	verified, err := ctxSig.Validate(doc.Root())
	if bounded.Err() != nil {
		r.Integrity = ResourceLimit
		return r
	}
	if err != nil || verified == nil {
		r.Integrity = Reject
		return r
	}
	// The only admitted Reference is URI="" and therefore covers the root
	// passed to Validate. Its root identity was checked before tree parsing.
	r.Integrity = Pass
	r.CoveredElement = "{" + invoiceNS + "}Invoice"
	return r
}

func checkSigner(leaf *x509.Certificate, p Policy, fingerprint string) error {
	if leaf.IsCA || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 || leaf.PublicKeyAlgorithm != x509.RSA {
		return errors.New("signer policy")
	}
	rsaKey, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok || rsaKey.N.BitLen() < 2048 {
		return errors.New("signer key")
	}
	allowed := false
	for _, f := range p.AllowedSignerSHA256 {
		if strings.EqualFold(f, fingerprint) {
			allowed = true
			break
		}
	}
	if !allowed {
		return errors.New("signer identity")
	}
	roots := x509.NewCertPool()
	for _, root := range p.Roots {
		if root == nil || !root.IsCA || root.KeyUsage&x509.KeyUsageCertSign == 0 || bytes.Equal(root.Raw, leaf.Raw) {
			return errors.New("root policy")
		}
		roots.AddCert(root)
	}
	_, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: p.EvaluationTime, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}})
	return err
}

type sigShape struct {
	counts     map[string]int
	children   map[string][]string
	transforms []string
	certText   strings.Builder
}

// inspect uses the namespace-aware standard parser before the signature
// engine. It admits a deliberately tiny transform/reference profile.
func inspect(ctx context.Context, raw []byte) ([]byte, string) {
	if len(raw) == 0 {
		return nil, Reject
	}
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Strict = true
	stack := make([]xml.Name, 0, 16)
	elements, nodes, roots := 0, 0, 0
	scalars := make([]int, 0, 16)
	s := sigShape{counts: map[string]int{}, children: map[string][]string{}}
	for {
		if ctx.Err() != nil {
			return nil, ResourceLimit
		}
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, Reject
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) > 0 && stack[len(stack)-1].Space == dsigNS && t.Name.Space != dsigNS {
				return nil, Unsupported
			}
			if len(stack) == 0 {
				roots++
				if roots != 1 || t.Name != (xml.Name{Space: invoiceNS, Local: "Invoice"}) {
					return nil, Reject
				}
			}
			stack = append(stack, t.Name)
			elements++
			nodes += 1 + len(t.Attr)
			if len(stack) > maxDepth || elements > maxElements || len(t.Attr) > maxAttrs {
				return nil, ResourceLimit
			}
			seen := map[xml.Name]bool{}
			for _, a := range t.Attr {
				if seen[a.Name] {
					return nil, Reject
				}
				seen[a.Name] = true
				if len(a.Value) > maxScalar {
					return nil, ResourceLimit
				}
				if strings.EqualFold(a.Name.Local, "id") || a.Name.Space == "http://www.w3.org/XML/1998/namespace" && a.Name.Local == "base" {
					return nil, Unsupported
				}
				if a.Name.Space == "http://www.w3.org/2001/XMLSchema-instance" && (a.Name.Local == "schemaLocation" || a.Name.Local == "noNamespaceSchemaLocation") {
					return nil, Unsupported
				}
			}
			scalars = append(scalars, 0)
			if t.Name.Space == invoiceNS && t.Name.Local == "Invoice" && len(stack) != 1 {
				return nil, Reject
			}
			if t.Name.Space == dsigNS {
				if outcome := s.start(stack, t); outcome != Pass {
					return nil, outcome
				}
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, Reject
			}
			stack = stack[:len(stack)-1]
			scalars = scalars[:len(scalars)-1]
		case xml.CharData:
			nodes++
			if len(stack) == 0 {
				if strings.TrimSpace(string(t)) != "" {
					return nil, Reject
				}
				break
			}
			scalars[len(scalars)-1] += len(t)
			if scalars[len(scalars)-1] > maxScalar {
				return nil, ResourceLimit
			}
			if stack[len(stack)-1] == (xml.Name{Space: dsigNS, Local: "X509Certificate"}) {
				if s.certText.Len()+len(t) > 16<<10 {
					return nil, ResourceLimit
				}
				s.certText.Write(t)
			}
		case xml.Comment, xml.ProcInst:
			nodes++
		case xml.Directive:
			return nil, Unsupported
		}
		if nodes > maxNodes {
			return nil, ResourceLimit
		}
	}
	if roots != 1 || len(stack) != 0 {
		return nil, Reject
	}
	for k, n := range map[string]int{"Signature": 1, "SignedInfo": 1, "CanonicalizationMethod": 1, "SignatureMethod": 1, "Reference": 1, "Transforms": 1, "Transform": 2, "DigestMethod": 1, "DigestValue": 1, "SignatureValue": 1, "KeyInfo": 1, "X509Data": 1, "X509Certificate": 1} {
		if s.counts[k] != n {
			return nil, Reject
		}
	}
	for parent, want := range map[string][]string{
		"Signature":  {"SignedInfo", "SignatureValue", "KeyInfo"},
		"SignedInfo": {"CanonicalizationMethod", "SignatureMethod", "Reference"},
		"Reference":  {"Transforms", "DigestMethod", "DigestValue"},
		"Transforms": {"Transform", "Transform"},
		"KeyInfo":    {"X509Data"},
		"X509Data":   {"X509Certificate"},
	} {
		got := s.children[parent]
		if len(got) != len(want) {
			return nil, Reject
		}
		for i := range want {
			if got[i] != want[i] {
				return nil, Reject
			}
		}
	}
	if len(s.transforms) != 2 || s.transforms[0] != algEnveloped || s.transforms[1] != algExcC14N {
		return nil, Unsupported
	}
	encoded := strings.Join(strings.Fields(s.certText.String()), "")
	der, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(der) == 0 {
		return nil, Reject
	}
	if len(der) > 12<<10 {
		return nil, ResourceLimit
	}
	return der, Pass
}

func (s *sigShape) start(stack []xml.Name, t xml.StartElement) string {
	name := t.Name.Local
	s.counts[name]++
	parent := xml.Name{}
	if len(stack) > 1 {
		parent = stack[len(stack)-2]
	}
	parentName := map[string]string{"SignedInfo": "Signature", "CanonicalizationMethod": "SignedInfo", "SignatureMethod": "SignedInfo", "Reference": "SignedInfo", "Transforms": "Reference", "Transform": "Transforms", "DigestMethod": "Reference", "DigestValue": "Reference", "SignatureValue": "Signature", "KeyInfo": "Signature", "X509Data": "KeyInfo", "X509Certificate": "X509Data"}
	if name == "Signature" {
		if len(stack) != 5 || stack[1] != (xml.Name{Space: extNS, Local: "UBLExtensions"}) || stack[2] != (xml.Name{Space: extNS, Local: "UBLExtension"}) || stack[3] != (xml.Name{Space: extNS, Local: "ExtensionContent"}) {
			return Unsupported
		}
	} else if want, ok := parentName[name]; !ok || parent != (xml.Name{Space: dsigNS, Local: want}) {
		return Unsupported
	}
	if parent.Space == dsigNS {
		s.children[parent.Local] = append(s.children[parent.Local], name)
	}
	attrs := map[string]string{}
	for _, a := range t.Attr {
		if a.Name.Space == "xmlns" || a.Name == (xml.Name{Local: "xmlns"}) {
			continue
		}
		allowed := false
		switch name {
		case "Reference":
			allowed = a.Name == (xml.Name{Local: "URI"})
		case "CanonicalizationMethod", "SignatureMethod", "DigestMethod", "Transform":
			allowed = a.Name == (xml.Name{Local: "Algorithm"})
		}
		if !allowed {
			return Unsupported
		}
		if a.Name.Space == "" {
			attrs[a.Name.Local] = a.Value
		}
	}
	switch name {
	case "Reference":
		if val, ok := attrs["URI"]; !ok || val != "" {
			return Unsupported
		}
	case "CanonicalizationMethod":
		if attrs["Algorithm"] != algExcC14N {
			return Unsupported
		}
	case "SignatureMethod":
		if attrs["Algorithm"] != algRSASHA256 {
			return Unsupported
		}
	case "DigestMethod":
		if attrs["Algorithm"] != algSHA256 {
			return Unsupported
		}
	case "Transform":
		s.transforms = append(s.transforms, attrs["Algorithm"])
	}
	return Pass
}
