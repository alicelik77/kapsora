// Package matching contains an offline, synthetic-only fiscal rehearsal policy.
// It never resolves real institutions or changes billing/claim records.
package matching

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/celikbros/kapsora/internal/fiscal/intake"
)

const (
	PolicyVersion   = "synthetic-exact-reference-v1"
	ReferenceNS     = "urn:kapsora:synthetic:fiscal-match:v1"
	Matched         = "SYNTHETIC_MATCHED"
	Ambiguous       = "AMBIGUOUS"
	Unmatched       = "UNMATCHED"
	UnknownProvider = "UNKNOWN_PROVIDER"
	InvalidSource   = "INVALID_SOURCE"
)

var ErrSource = errors.New("synthetic match source invalid")
var decimalRE = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)
var refRE = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,63}$`)

type Source struct {
	Key, RawSHA256, ETTN, SupplierKey, ClaimRef, BatchRef string
	IssueDate, Currency, Amount                           string
}
type Target struct {
	ID, ClaimRef, BatchRef, ProviderID, IssueDate, Currency, Amount string
}
type ProviderMapping struct{ SupplierKey, ProviderID string }
type Decision struct{ SourceKey, Outcome, TargetID, ReasonCode string }

// ValidateCohort refuses identity ambiguity before any run is sealed.
func ValidateCohort(sources []Source, targets []Target, mappings []ProviderMapping) error {
	if len(sources) < 1 || len(sources) > 1000 || len(targets) < 1 || len(targets) > 2000 || len(mappings) < 1 || len(mappings) > 64 {
		return ErrSource
	}
	keys, ettns := map[string]bool{}, map[string]bool{}
	for _, s := range sources {
		if s.Key == "" || s.ETTN == "" || keys[s.Key] || ettns[s.ETTN] {
			return ErrSource
		}
		keys[s.Key] = true
		ettns[s.ETTN] = true
	}
	targetKeys := map[string]bool{}
	for _, t := range targets {
		if t.ID == "" || targetKeys[t.ID] || t.ProviderID == "" || t.ClaimRef == "" || t.BatchRef == "" || t.IssueDate == "" || t.Currency == "" {
			return ErrSource
		}
		if _, ok := decimal(t.Amount); !ok {
			return ErrSource
		}
		targetKeys[t.ID] = true
	}
	mappingKeys := map[string]bool{}
	for _, m := range mappings {
		if m.SupplierKey == "" || m.ProviderID == "" || mappingKeys[m.SupplierKey] {
			return ErrSource
		}
		mappingKeys[m.SupplierKey] = true
	}
	return nil
}

func decimal(s string) (string, bool) {
	if !decimalRE.MatchString(s) || len(s) > 64 {
		return "", false
	}
	parts := strings.SplitN(s, ".", 2)
	whole := strings.TrimLeft(parts[0], "0")
	if whole == "" {
		whole = "0"
	}
	if len(parts) == 1 {
		return whole, true
	}
	frac := strings.TrimRight(parts[1], "0")
	if frac == "" {
		return whole, true
	}
	return whole + "." + frac, true
}

// ParseSource recognizes only three matcher-owned extension fields at one
// exact expanded-name path. The normal bounded intake parser supplies invoice
// metadata; this parser rejects duplicate/conflicting synthetic references.
func ParseSource(key string, raw []byte) (Source, error) {
	var out Source
	parsed, err := intake.Parse(raw, intake.Limits{})
	if err != nil {
		return out, ErrSource
	}
	out = Source{Key: key, RawSHA256: parsed.RawSHA256, ETTN: parsed.UUID, IssueDate: parsed.IssueDate, Currency: parsed.Currency, Amount: parsed.PayableAmount}
	if parsed.PayableCurrency != "" && parsed.PayableCurrency != parsed.Currency {
		return Source{}, ErrSource
	}
	if _, ok := decimal(out.Amount); !ok {
		return Source{}, ErrSource
	}
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Strict = true
	path := make([]xml.Name, 0, 12)
	count := 0
	matchContainers := 0
	var active string
	var scalar strings.Builder
	seen := map[string]bool{}
	for {
		tok, e := d.Token()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return Source{}, ErrSource
		}
		switch t := tok.(type) {
		case xml.StartElement:
			path = append(path, t.Name)
			count++
			if len(path) > 64 || count > 10000 || len(t.Attr) > 128 {
				return Source{}, ErrSource
			}
			attrs := map[xml.Name]bool{}
			for _, a := range t.Attr {
				if attrs[a.Name] {
					return Source{}, ErrSource
				}
				attrs[a.Name] = true
			}
			container := len(path) >= 5 && path[0] == (xml.Name{Space: intake.InvoiceNS, Local: "Invoice"}) && path[1] == (xml.Name{Space: "urn:oasis:names:specification:ubl:schema:xsd:CommonExtensionComponents-2", Local: "UBLExtensions"}) && path[2] == (xml.Name{Space: "urn:oasis:names:specification:ubl:schema:xsd:CommonExtensionComponents-2", Local: "UBLExtension"}) && path[3] == (xml.Name{Space: "urn:oasis:names:specification:ubl:schema:xsd:CommonExtensionComponents-2", Local: "ExtensionContent"}) && path[4] == (xml.Name{Space: ReferenceNS, Local: "Match"})
			if len(path) == 5 && container {
				matchContainers++
				if matchContainers != 1 || len(t.Attr) != 0 {
					return Source{}, ErrSource
				}
			}
			if active != "" {
				return Source{}, ErrSource
			}
			if len(path) == 6 && container && path[5].Space == ReferenceNS {
				switch path[5].Local {
				case "SupplierKey", "ClaimRef", "BatchRef":
					active = path[5].Local
				default:
					return Source{}, ErrSource
				}
				if seen[active] || len(t.Attr) != 0 {
					return Source{}, ErrSource
				}
				seen[active] = true
				scalar.Reset()
			} else if t.Name.Space == ReferenceNS && (len(path) != 5 || !container) {
				return Source{}, ErrSource
			}
		case xml.CharData:
			if active != "" {
				if scalar.Len()+len(t) > 128 {
					return Source{}, ErrSource
				}
				scalar.Write(t)
			}
		case xml.EndElement:
			if active != "" && len(path) == 6 && path[5].Space == ReferenceNS && path[5].Local == active {
				v := strings.TrimSpace(scalar.String())
				if !refRE.MatchString(v) {
					return Source{}, ErrSource
				}
				switch active {
				case "SupplierKey":
					out.SupplierKey = v
				case "ClaimRef":
					out.ClaimRef = v
				case "BatchRef":
					out.BatchRef = v
				}
				active = ""
			}
			if len(path) == 0 {
				return Source{}, ErrSource
			}
			path = path[:len(path)-1]
		case xml.Directive:
			return Source{}, ErrSource
		case xml.ProcInst:
			if strings.ToLower(t.Target) != "xml" {
				return Source{}, ErrSource
			}
		}
	}
	if len(path) != 0 || matchContainers != 1 || !seen["SupplierKey"] || (!seen["ClaimRef"] && !seen["BatchRef"]) {
		return Source{}, ErrSource
	}
	// The matcher extension cannot nominate a different supplier from the
	// invoice's own synthetic party identifier.
	partyIDs := 0
	for _, id := range parsed.Supplier.IDs {
		if id.Scheme == "SYNTHETIC" {
			partyIDs++
			if id.Value != out.SupplierKey {
				return Source{}, ErrSource
			}
		}
	}
	if partyIDs != 1 {
		return Source{}, ErrSource
	}
	return out, nil
}

// Evaluate compares exact normalized decimals and references over a complete
// sealed cohort. It resolves all rows before detecting many-to-one collisions.
func Evaluate(sources []Source, targets []Target, mappings []ProviderMapping) []Decision {
	results := make([]Decision, len(sources))
	provider := map[string]string{}
	conflict := map[string]bool{}
	for _, m := range mappings {
		if _, ok := provider[m.SupplierKey]; ok {
			conflict[m.SupplierKey] = true
		}
		provider[m.SupplierKey] = m.ProviderID
	}
	byTarget := map[string][]int{}
	for i, s := range sources {
		d := Decision{SourceKey: s.Key, Outcome: Unmatched, ReasonCode: "NO_EXACT_TARGET"}
		p, ok := provider[s.SupplierKey]
		if !ok || p == "" || conflict[s.SupplierKey] {
			d.Outcome = UnknownProvider
			d.ReasonCode = "PROVIDER_MAPPING_UNRESOLVED"
			results[i] = d
			continue
		}
		amount, valid := decimal(s.Amount)
		if !valid || s.ClaimRef == "" && s.BatchRef == "" || s.IssueDate == "" || s.Currency == "" {
			d.Outcome = InvalidSource
			d.ReasonCode = "INVALID_SOURCE_FIELDS"
			results[i] = d
			continue
		}
		var candidates []string
		for _, t := range targets {
			if t.ProviderID != p || t.IssueDate != s.IssueDate || t.Currency != s.Currency {
				continue
			}
			v, valid := decimal(t.Amount)
			if !valid || v != amount {
				continue
			}
			if s.ClaimRef != "" && t.ClaimRef != s.ClaimRef {
				continue
			}
			if s.BatchRef != "" && t.BatchRef != s.BatchRef {
				continue
			}
			candidates = append(candidates, t.ID)
		}
		for _, id := range candidates {
			byTarget[id] = append(byTarget[id], i)
		}
		switch len(candidates) {
		case 0:
		case 1:
			d.Outcome = Matched
			d.TargetID = candidates[0]
			d.ReasonCode = "EXACT_UNIQUE"
		default:
			d.Outcome = Ambiguous
			d.ReasonCode = "MULTIPLE_EXACT_TARGETS"
		}
		results[i] = d
	}
	for _, indices := range byTarget {
		if len(indices) > 1 {
			for _, i := range indices {
				if results[i].Outcome == Matched {
					results[i].Outcome = Ambiguous
					results[i].TargetID = ""
					results[i].ReasonCode = "TARGET_COLLISION"
				}
			}
		}
	}
	return results
}
