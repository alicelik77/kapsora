package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const SourceEvidenceVersion = 1

const (
	SourceCoverageUnreferenced          = "UNREFERENCED"
	SourceCoverageReferenced            = "REFERENCED"
	SourceCoverageInterpretationPresent = "INTERPRETATION_PRESENT"
)

var sourceEvidenceID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var sourceEvidenceSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)
var sourceEvidenceURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[^?#]*)?$`)

// SourceEvidence describes the source for one immutable policy revision. It is
// advisory provenance, never a resolver input or an institution approval claim.
type SourceEvidence struct {
	SourceID     string     `json:"sourceId"`
	Title        string     `json:"title"`
	Revision     string     `json:"revision"`
	SHA256       string     `json:"sha256"`
	Locator      string     `json:"locator"`
	SourceRuleID string     `json:"sourceRuleId"`
	Basis        string     `json:"basis"`
	Note         string     `json:"note,omitempty"`
	URL          string     `json:"url,omitempty"`
	RuleID       *uuid.UUID `json:"ruleId,omitempty"`
}

func (e *SourceEvidence) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return ErrInvalid
	}
	for _, name := range []string{"note", "url", "ruleId"} {
		if value, ok := fields[name]; ok && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return ErrInvalid
		}
	}
	type alias SourceEvidence
	var decoded alias
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&decoded); err != nil {
		return ErrInvalid
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return ErrInvalid
	}
	*e = SourceEvidence(decoded)
	return nil
}

func SourceCoverage(entries []SourceEvidence) string {
	if len(entries) == 0 {
		return SourceCoverageUnreferenced
	}
	for _, entry := range entries {
		if entry.Basis == "INTERPRETATION" {
			return SourceCoverageInterpretationPresent
		}
	}
	return SourceCoverageReferenced
}

func ValidSourceEvidenceVersion(v *int) bool { return v == nil || *v == SourceEvidenceVersion }

func SourceEvidenceAcknowledged(v *int) bool { return v != nil && *v == SourceEvidenceVersion }

func cleanEvidenceText(s string, max int, required bool) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max || strings.TrimSpace(s) != s || required && s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// CanonicalSourceEvidence validates and sorts entries for stable receipt hashes.
// ruleIDs is nil for scalar content and the exact schedule rule set otherwise.
func CanonicalSourceEvidence(entries []SourceEvidence, ruleIDs map[uuid.UUID]struct{}) ([]SourceEvidence, error) {
	if len(entries) > 16 {
		return nil, ErrInvalid
	}
	if len(entries) == 0 {
		return nil, nil
	}
	out := append([]SourceEvidence(nil), entries...)
	seen := make(map[string]struct{}, len(out))
	for _, entry := range out {
		if !sourceEvidenceID.MatchString(entry.SourceID) || !sourceEvidenceID.MatchString(entry.SourceRuleID) ||
			!sourceEvidenceSHA.MatchString(entry.SHA256) || !cleanEvidenceText(entry.Title, 256, true) ||
			!cleanEvidenceText(entry.Revision, 128, true) || !cleanEvidenceText(entry.Locator, 256, true) ||
			!cleanEvidenceText(entry.Note, 1000, entry.Basis == "INTERPRETATION") {
			return nil, ErrInvalid
		}
		switch entry.Basis {
		case "PROJECT_BASELINE", "INTERPRETATION", "SYNTHETIC":
		default:
			return nil, ErrInvalid
		}
		if entry.URL != "" {
			if len(entry.URL) > 2048 || strings.TrimSpace(entry.URL) != entry.URL || !sourceEvidenceURL.MatchString(entry.URL) {
				return nil, ErrInvalid
			}
			for _, r := range entry.URL {
				if r > 127 || unicode.IsSpace(r) || unicode.IsControl(r) {
					return nil, ErrInvalid
				}
			}
			u, err := url.Parse(entry.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
				return nil, ErrInvalid
			}
		}
		if ruleIDs == nil {
			if entry.RuleID != nil {
				return nil, ErrInvalid
			}
		} else if entry.RuleID == nil {
			return nil, ErrInvalid
		} else if _, ok := ruleIDs[*entry.RuleID]; !ok {
			return nil, ErrInvalid
		}
		key := fmt.Sprintf("%v\x00%s\x00%s\x00%s", entry.RuleID, entry.SourceID, entry.SourceRuleID, entry.Locator)
		if _, ok := seen[key]; ok {
			return nil, ErrInvalid
		}
		seen[key] = struct{}{}
	}
	sort.Slice(out, func(i, j int) bool {
		key := func(e SourceEvidence) string {
			if e.RuleID == nil {
				return ""
			}
			return e.RuleID.String()
		}
		a, b := out[i], out[j]
		if key(a) != key(b) {
			return key(a) < key(b)
		}
		if a.SourceID != b.SourceID {
			return a.SourceID < b.SourceID
		}
		if a.SourceRuleID != b.SourceRuleID {
			return a.SourceRuleID < b.SourceRuleID
		}
		return a.Locator < b.Locator
	})
	return out, nil
}
