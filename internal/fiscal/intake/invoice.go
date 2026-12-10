// Package intake extracts bounded metadata from untrusted UBL Invoice XML.
// Parsing is not fiscal, schema, Schematron, or signature validation.
package intake

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"
)

const (
	InvoiceNS    = "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"
	BasicNS      = "urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2"
	AggregateNS  = "urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2"
	StatusParsed = "PARSED"
)

var ErrInvalidInvoice = errors.New("invalid or unsupported UBL invoice XML")
var ErrLimit = errors.New("UBL invoice XML exceeds intake limit")

// Limits are local resource protections, not GİB rules. Zero values use defaults.
type Limits struct {
	MaxBytes, MaxDepth, MaxElements, MaxLines, MaxScalarBytes, MaxReferences, MaxPartyIDs int
}

func (l Limits) defaults() Limits {
	if l.MaxBytes == 0 {
		l.MaxBytes = 2 << 20
	}
	if l.MaxDepth == 0 {
		l.MaxDepth = 64
	}
	if l.MaxElements == 0 {
		l.MaxElements = 10000
	}
	if l.MaxLines == 0 {
		l.MaxLines = 50000
	}
	if l.MaxScalarBytes == 0 {
		l.MaxScalarBytes = 4096
	}
	if l.MaxReferences == 0 {
		l.MaxReferences = 64
	}
	if l.MaxPartyIDs == 0 {
		l.MaxPartyIDs = 32
	}
	return l
}

type Identifier struct{ Scheme, Value string }
type Reference struct{ Kind, ID string }
type Party struct{ IDs []Identifier }

// Invoice is untrusted extracted data. Consumers must independently establish
// provenance, authorization, full UBL validity, signature trust, and matching.
type Invoice struct {
	Status                                                    string
	RawSHA256                                                 string
	ID, UUID, IssueDate, ProfileID, InvoiceTypeCode, Currency string
	PayableAmount                                             string // exact XML decimal text, never binary floating point
	PayableCurrency                                           string
	Supplier, Customer                                        Party
	References                                                []Reference
}

type field int

const (
	ignore field = iota
	idField
	uuidField
	dateField
	profileField
	typeField
	currencyField
	payableField
	supplierIDField
	customerIDField
	orderRefField
	billingRefField
	additionalRefField
)

func pathIs(path []xml.Name, names ...xml.Name) bool {
	if len(path) != len(names) {
		return false
	}
	for i := range names {
		if path[i] != names[i] {
			return false
		}
	}
	return true
}
func n(ns, local string) xml.Name { return xml.Name{Space: ns, Local: local} }

func classify(p []xml.Name) field {
	r := n(InvoiceNS, "Invoice")
	b := func(s string) xml.Name { return n(BasicNS, s) }
	a := func(s string) xml.Name { return n(AggregateNS, s) }
	switch {
	case pathIs(p, r, b("ID")):
		return idField
	case pathIs(p, r, b("UUID")):
		return uuidField
	case pathIs(p, r, b("IssueDate")):
		return dateField
	case pathIs(p, r, b("ProfileID")):
		return profileField
	case pathIs(p, r, b("InvoiceTypeCode")):
		return typeField
	case pathIs(p, r, b("DocumentCurrencyCode")):
		return currencyField
	case pathIs(p, r, a("LegalMonetaryTotal"), b("PayableAmount")):
		return payableField
	case pathIs(p, r, a("AccountingSupplierParty"), a("Party"), a("PartyIdentification"), b("ID")):
		return supplierIDField
	case pathIs(p, r, a("AccountingCustomerParty"), a("Party"), a("PartyIdentification"), b("ID")):
		return customerIDField
	case pathIs(p, r, a("OrderReference"), b("ID")):
		return orderRefField
	case pathIs(p, r, a("BillingReference"), a("InvoiceDocumentReference"), b("ID")):
		return billingRefField
	case pathIs(p, r, a("AdditionalDocumentReference"), b("ID")):
		return additionalRefField
	default:
		return ignore
	}
}

// Parse reads one complete XML document from raw bytes. Error messages never
// include source text, party details, or identifiers.
func Parse(raw []byte, limits Limits) (Invoice, error) {
	l := limits.defaults()
	var out Invoice
	if l.MaxBytes < 1 || l.MaxDepth < 1 || l.MaxElements < 1 || l.MaxLines < 1 || l.MaxScalarBytes < 1 || l.MaxReferences < 1 || l.MaxPartyIDs < 1 {
		return out, ErrLimit
	}
	if len(raw) == 0 {
		return out, ErrInvalidInvoice
	}
	// Count CR and LF independently. This conservatively charges CRLF twice.
	if len(raw) > l.MaxBytes || bytes.Count(raw, []byte{'\n'})+bytes.Count(raw, []byte{'\r'})+1 > l.MaxLines {
		return out, ErrLimit
	}
	h := sha256.Sum256(raw)
	out.RawSHA256 = hex.EncodeToString(h[:])
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Strict = true
	var path []xml.Name
	var scalar strings.Builder
	var active field
	var scheme, payableCurrency string
	seen := map[field]bool{}
	seenContainer := map[xml.Name]bool{}
	elements := 0
	finished := false
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Invoice{}, ErrInvalidInvoice
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if finished || active != ignore {
				return Invoice{}, ErrInvalidInvoice
			}
			// encoding/xml accepts duplicate attributes, including competing
			// currencyID/schemeID values. Reject repeated expanded names before
			// any field extraction can choose one value silently.
			attributes := make(map[xml.Name]struct{}, len(t.Attr))
			for _, a := range t.Attr {
				if _, duplicate := attributes[a.Name]; duplicate {
					return Invoice{}, ErrInvalidInvoice
				}
				attributes[a.Name] = struct{}{}
			}
			path = append(path, t.Name)
			elements++
			if len(path) > l.MaxDepth || elements > l.MaxElements {
				return Invoice{}, ErrLimit
			}
			if len(path) == 1 && t.Name != n(InvoiceNS, "Invoice") {
				return Invoice{}, ErrInvalidInvoice
			}
			if len(path) == 2 && t.Name.Space == AggregateNS {
				switch t.Name.Local {
				case "AccountingSupplierParty", "AccountingCustomerParty", "LegalMonetaryTotal":
					if seenContainer[t.Name] {
						return Invoice{}, ErrInvalidInvoice
					}
					seenContainer[t.Name] = true
				}
			}
			active = classify(path)
			scalar.Reset()
			scheme = ""
			payableCurrency = ""
			if active != ignore {
				if active <= payableField && seen[active] {
					return Invoice{}, ErrInvalidInvoice
				}
				if active <= payableField {
					seen[active] = true
				}
				for _, a := range t.Attr {
					if a.Name == n("", "schemeID") {
						scheme = a.Value
					}
					if a.Name == n("", "currencyID") {
						payableCurrency = a.Value
					}
				}
			}
		case xml.CharData:
			if len(path) == 0 {
				if len(bytes.TrimSpace(t)) != 0 {
					return Invoice{}, ErrInvalidInvoice
				}
				continue
			}
			if active != ignore {
				if scalar.Len()+len(t) > l.MaxScalarBytes {
					return Invoice{}, ErrLimit
				}
				scalar.Write(t)
			}
		case xml.EndElement:
			if len(path) == 0 || path[len(path)-1] != t.Name {
				return Invoice{}, ErrInvalidInvoice
			}
			if active != ignore {
				v := strings.TrimSpace(scalar.String())
				if v == "" {
					return Invoice{}, ErrInvalidInvoice
				}
				switch active {
				case idField:
					out.ID = v
				case uuidField:
					out.UUID = v
				case dateField:
					if !validDate(v) {
						return Invoice{}, ErrInvalidInvoice
					}
					out.IssueDate = v
				case profileField:
					out.ProfileID = v
				case typeField:
					out.InvoiceTypeCode = v
				case currencyField:
					out.Currency = v
				case payableField:
					if !validDecimal(v) {
						return Invoice{}, ErrInvalidInvoice
					}
					out.PayableAmount = v
					out.PayableCurrency = payableCurrency
				case supplierIDField:
					if len(out.Supplier.IDs) >= l.MaxPartyIDs {
						return Invoice{}, ErrLimit
					}
					out.Supplier.IDs = append(out.Supplier.IDs, Identifier{scheme, v})
				case customerIDField:
					if len(out.Customer.IDs) >= l.MaxPartyIDs {
						return Invoice{}, ErrLimit
					}
					out.Customer.IDs = append(out.Customer.IDs, Identifier{scheme, v})
				case orderRefField, billingRefField, additionalRefField:
					if len(out.References) >= l.MaxReferences {
						return Invoice{}, ErrLimit
					}
					kind := map[field]string{orderRefField: "ORDER", billingRefField: "BILLING", additionalRefField: "ADDITIONAL"}[active]
					out.References = append(out.References, Reference{kind, v})
				}
				active = ignore
			}
			path = path[:len(path)-1]
			if len(path) == 0 {
				finished = true
			}
		case xml.Directive:
			return Invoice{}, ErrInvalidInvoice // DOCTYPE, entities, and other directives
		case xml.ProcInst:
			if t.Target != "xml" || elements != 0 {
				return Invoice{}, ErrInvalidInvoice
			}
		case xml.Comment:
			// Comments are ignored within the resource limits on raw input.
		}
	}
	if !finished || out.ID == "" || out.UUID == "" || out.IssueDate == "" || out.Currency == "" || out.PayableAmount == "" {
		return Invoice{}, ErrInvalidInvoice
	}
	out.Status = StatusParsed
	return out, nil
}

func validDate(s string) bool {
	t, e := time.Parse("2006-01-02", s)
	return e == nil && t.Format("2006-01-02") == s
}
func validDecimal(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' {
		i++
	}
	if i == len(s) {
		return false
	}
	digits := 0
	dot := false
	after := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c == '.' && !dot {
			dot = true
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
		digits++
		if dot {
			after++
		}
	}
	return digits > 0 && (!dot || after > 0)
}
