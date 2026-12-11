package application

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func evidenceFixture() SourceEvidence {
	return SourceEvidence{SourceID: "MEDIGAP-1.9", Title: "Facility guide", Revision: "1.9", SHA256: strings.Repeat("a", 64), Locator: "physical page 19", SourceRuleID: "MED-BATCH-001", Basis: "PROJECT_BASELINE"}
}

func TestSourceEvidenceValidationAndCoverage(t *testing.T) {
	base := evidenceFixture()
	if SourceCoverage(nil) != SourceCoverageUnreferenced {
		t.Fatal("empty evidence must be unreferenced")
	}
	if SourceCoverage([]SourceEvidence{base}) != SourceCoverageReferenced {
		t.Fatal("baseline entry must be referenced")
	}
	inter := base
	inter.Basis, inter.Note, inter.Locator = "INTERPRETATION", "Population is not institution verified", "section 2"
	if SourceCoverage([]SourceEvidence{base, inter}) != SourceCoverageInterpretationPresent {
		t.Fatal("interpretation must dominate")
	}
	if out, err := CanonicalSourceEvidence(nil, nil); err != nil || out != nil {
		t.Fatalf("empty normalization: %+v %v", out, err)
	}
	if out, err := CanonicalSourceEvidence([]SourceEvidence{inter, base}, nil); err != nil || out[0].Locator != "physical page 19" {
		t.Fatalf("canonical order: %+v %v", out, err)
	}
	for name, bad := range map[string]SourceEvidence{
		"hash":                func() SourceEvidence { x := base; x.SHA256 = strings.Repeat("A", 64); return x }(),
		"id":                  func() SourceEvidence { x := base; x.SourceID = "bad id"; return x }(),
		"control":             func() SourceEvidence { x := base; x.Title = "title\nname"; return x }(),
		"whitespace":          func() SourceEvidence { x := base; x.Locator = " page 19 "; return x }(),
		"interpretation note": func() SourceEvidence { x := base; x.Basis = "INTERPRETATION"; return x }(),
		"unknown basis":       func() SourceEvidence { x := base; x.Basis = "APPROVED"; return x }(),
		"url query":           func() SourceEvidence { x := base; x.URL = "https://example.org/guide?a=1"; return x }(),
		"url credentials":     func() SourceEvidence { x := base; x.URL = "https://alice@example.org/guide"; return x }(),
		"url raw unicode":     func() SourceEvidence { x := base; x.URL = "https://example.org/rehber/ölçüm"; return x }(),
		"invalid utf8":        func() SourceEvidence { x := base; x.Title = string([]byte{0xff}); return x }(),
		"oversize":            func() SourceEvidence { x := base; x.Note = strings.Repeat("x", 1001); return x }(),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := CanonicalSourceEvidence([]SourceEvidence{bad}, nil); err == nil {
				t.Fatal("invalid evidence accepted")
			}
		})
	}
	if _, err := CanonicalSourceEvidence([]SourceEvidence{base, base}, nil); err == nil {
		t.Fatal("duplicate tuple accepted")
	}
	withID := base
	ruleID := uuid.New()
	withID.RuleID = &ruleID
	if _, err := CanonicalSourceEvidence([]SourceEvidence{withID}, nil); err == nil {
		t.Fatal("scalar accepted rule ID")
	}
	if _, err := CanonicalSourceEvidence([]SourceEvidence{base}, map[uuid.UUID]struct{}{ruleID: {}}); err == nil {
		t.Fatal("schedule accepted missing rule ID")
	}
	if _, err := CanonicalSourceEvidence([]SourceEvidence{withID}, map[uuid.UUID]struct{}{}); err == nil {
		t.Fatal("schedule accepted foreign rule ID")
	}
	if _, err := CanonicalSourceEvidence([]SourceEvidence{withID}, map[uuid.UUID]struct{}{ruleID: {}}); err != nil {
		t.Fatalf("owned rule ID: %v", err)
	}
}

func TestSourceEvidenceStrictOptionalJSON(t *testing.T) {
	for _, raw := range []string{
		`{"sourceId":"x","note":null}`,
		`{"sourceId":"x","url":null}`,
		`{"sourceId":"x","ruleId":null}`,
		`{"sourceId":"x","unknown":true}`,
	} {
		var entry SourceEvidence
		if err := json.Unmarshal([]byte(raw), &entry); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
