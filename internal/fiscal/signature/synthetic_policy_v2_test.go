package signature

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"testing"
)

const v2InvoiceUUID = "9EC7C81D-2D3F-4D8A-BC78-3F60E5A2974C"

func TestDistinctV2InvoiceIdentityAndBothPolicies(t *testing.T) {
	v1, v1Info, err := SyntheticPolicy()
	if err != nil {
		t.Fatal(err)
	}
	v2, v2Info, err := SyntheticPolicyV2()
	if err != nil {
		t.Fatal(err)
	}
	v1Raw, err := SyntheticSignedInvoice()
	if err != nil {
		t.Fatal(err)
	}
	v2Raw, err := SyntheticSignedInvoiceV2()
	if err != nil {
		t.Fatal(err)
	}
	if v1Info.ID == v2Info.ID || v1Info.Version == v2Info.Version || v1Info.PolicySHA256 == v2Info.PolicySHA256 || bytes.Equal(v1Raw, v2Raw) {
		t.Fatal("v1 and v2 identities overlap")
	}
	if got := rootInvoiceUUID(t, v2Raw); got != v2InvoiceUUID {
		t.Fatalf("v2 UUID %q", got)
	}
	if got := rootInvoiceUUID(t, v1Raw); got == v2InvoiceUUID {
		t.Fatal("v2 reused v1 UUID")
	}
	for _, tc := range []struct {
		name   string
		raw    []byte
		policy Policy
		hash   string
	}{
		{"v1", v1Raw, v1, SyntheticSignedInvoiceSHA256},
		{"v2", v2Raw, v2, SyntheticSignedInvoiceV2SHA256},
	} {
		h := sha256.Sum256(tc.raw)
		if hex.EncodeToString(h[:]) != tc.hash {
			t.Fatalf("%s hash changed", tc.name)
		}
		r := New().Verify(context.Background(), tc.raw, tc.policy)
		if r.Integrity != Pass || r.Signer != Pass || r.Revocation != NotChecked || r.TrustDomain != SyntheticTest {
			t.Fatalf("%s: %+v", tc.name, r)
		}
	}
}

func rootInvoiceUUID(t *testing.T, raw []byte) string {
	t.Helper()
	const invoiceNS = "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"
	const cbcNS = "urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2"
	d := xml.NewDecoder(bytes.NewReader(raw))
	depth := 0
	count := 0
	value := ""
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 && (v.Name.Space != invoiceNS || v.Name.Local != "Invoice") {
				t.Fatal("not invoice root")
			}
			if depth == 2 && v.Name.Space == cbcNS && v.Name.Local == "UUID" {
				count++
				var text string
				if err := d.DecodeElement(&text, &v); err != nil {
					t.Fatal(err)
				}
				value = text
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
	if count != 1 {
		t.Fatalf("root UUID count %d", count)
	}
	return value
}
