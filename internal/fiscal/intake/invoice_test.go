package intake

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

// Synthetic values and the element layout are adapted from the GİB
// UBL-TR1.2.1 package's TemelFaturaOrnegi.xml. No real party data is used.
const invoiceXML = `<?xml version="1.0" encoding="UTF-8"?>
<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2" xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2" xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2">
<cbc:ProfileID>TEMELFATURA</cbc:ProfileID><cbc:ID>SYN2026000000001</cbc:ID><cbc:UUID>00000000-0000-4000-8000-000000000001</cbc:UUID><cbc:IssueDate>2026-11-11</cbc:IssueDate><cbc:InvoiceTypeCode>SATIS</cbc:InvoiceTypeCode><cbc:DocumentCurrencyCode>TRY</cbc:DocumentCurrencyCode>
<cac:OrderReference><cbc:ID>ORDER-SYN</cbc:ID></cac:OrderReference>
<cac:AccountingSupplierParty><cac:Party><cac:PartyIdentification><cbc:ID schemeID="VKN">0000000000</cbc:ID></cac:PartyIdentification></cac:Party></cac:AccountingSupplierParty>
<cac:AccountingCustomerParty><cac:Party><cac:PartyIdentification><cbc:ID schemeID="VKN">1111111111</cbc:ID></cac:PartyIdentification></cac:Party></cac:AccountingCustomerParty>
<cac:LegalMonetaryTotal><cbc:PayableAmount currencyID="TRY">00012.3400</cbc:PayableAmount></cac:LegalMonetaryTotal>
</Invoice>`

func TestParseSyntheticInvoice(t *testing.T) {
	raw := []byte(invoiceXML)
	got, err := Parse(raw, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(raw)
	if got.Status != StatusParsed || got.RawSHA256 != hex.EncodeToString(h[:]) || got.ID != "SYN2026000000001" || got.IssueDate != "2026-11-11" || got.PayableAmount != "00012.3400" || got.PayableCurrency != "TRY" {
		t.Fatalf("extraction mismatch: %+v", got)
	}
	if len(got.Supplier.IDs) != 1 || got.Supplier.IDs[0].Scheme != "VKN" || len(got.Customer.IDs) != 1 || len(got.References) != 1 || got.References[0].Kind != "ORDER" {
		t.Fatalf("party/reference extraction mismatch: %+v", got)
	}
}

func TestNamespacePrefixAlias(t *testing.T) {
	raw := strings.ReplaceAll(invoiceXML, "cbc:", "basic:")
	raw = strings.Replace(raw, "xmlns:cbc=", "xmlns:basic=", 1)
	got, err := Parse([]byte(raw), Limits{})
	if err != nil || got.ID != "SYN2026000000001" {
		t.Fatalf("prefix alias should preserve namespace meaning: %v", err)
	}
}

func TestRejectAdversarialXML(t *testing.T) {
	tests := map[string]string{
		"wrong root namespace":         strings.Replace(invoiceXML, "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2", "urn:attacker:Invoice-2", 1),
		"spoofed basic namespace":      strings.Replace(invoiceXML, "urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2", "urn:attacker:cbc", 1),
		"duplicate id":                 strings.Replace(invoiceXML, "<cbc:UUID>", "<cbc:ID>EVIL</cbc:ID><cbc:UUID>", 1),
		"duplicate supplier":           strings.Replace(invoiceXML, "<cac:AccountingCustomerParty>", "<cac:AccountingSupplierParty></cac:AccountingSupplierParty><cac:AccountingCustomerParty>", 1),
		"nested scalar":                strings.Replace(invoiceXML, "SYN2026000000001", "<x xmlns=\"urn:attacker\">SYN2026000000001</x>", 1),
		"doctype":                      strings.Replace(invoiceXML, "<Invoice ", "<!DOCTYPE Invoice [<!ENTITY xxe SYSTEM \"file:///etc/passwd\">]><Invoice ", 1),
		"malformed":                    strings.Replace(invoiceXML, "</Invoice>", "</Other>", 1),
		"invalid date":                 strings.Replace(invoiceXML, "2026-11-11", "2026-02-30", 1),
		"exponent decimal":             strings.Replace(invoiceXML, "00012.3400", "1e5", 1),
		"multiple roots":               invoiceXML + invoiceXML,
		"duplicate expanded attribute": strings.Replace(invoiceXML, "<Invoice ", `<Invoice xmlns:a="urn:synthetic:attr" xmlns:b="urn:synthetic:attr" a:flag="one" b:flag="two" `, 1),
		"duplicate namespace binding":  strings.Replace(invoiceXML, "<Invoice ", `<Invoice xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2" `, 1),
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(raw), Limits{})
			if !errors.Is(err, ErrInvalidInvoice) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestResourceLimits(t *testing.T) {
	tests := map[string]Limits{
		"bytes": {MaxBytes: 100}, "lines": {MaxLines: 2}, "elements": {MaxElements: 3}, "depth": {MaxDepth: 2}, "scalar": {MaxScalarBytes: 3}, "party IDs": {MaxPartyIDs: 1}, "references": {MaxReferences: 1},
	}
	for name, limit := range tests {
		raw := invoiceXML
		if name == "party IDs" {
			raw = strings.Replace(raw, "</cac:PartyIdentification>", "</cac:PartyIdentification><cac:PartyIdentification><cbc:ID schemeID=\"VKN\">2222222222</cbc:ID></cac:PartyIdentification>", 1)
		}
		if name == "references" {
			raw = strings.Replace(raw, "<cac:AccountingSupplierParty>", "<cac:OrderReference><cbc:ID>ORDER-TWO</cbc:ID></cac:OrderReference><cac:AccountingSupplierParty>", 1)
		}
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(raw), limit)
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
