package matching_test

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/celikbros/kapsora/internal/fiscal/matching"
)

// The oracle is independent of the generator's runtime data structures. It
// specifies outcomes by published corpus sequence, never as source fields.
func oracle(i int) (string, string) {
	if i < 960 {
		return matching.Matched, fmt.Sprintf("TARGET-%04d", i)
	}
	if i < 980 {
		return matching.Ambiguous, ""
	}
	if i < 990 {
		return matching.UnknownProvider, ""
	}
	return matching.Unmatched, ""
}

func TestDisclosedThousandAgainstIndependentOracle(t *testing.T) {
	c := matching.Generate1000()
	t.Logf("disclosed corpus hashes: manifest=%s targetSet=%s", c.ManifestSHA256, c.TargetSetSHA256)
	_, smallInfo, smallErr := matching.GenerateScenario(matching.ScenarioSmall)
	if smallErr != nil {
		t.Fatal(smallErr)
	}
	t.Logf("small scenario hashes: manifest=%s targetSet=%s", smallInfo.ManifestSHA256, smallInfo.TargetSetSHA256)
	if len(c.Fixtures) != 1000 || c.ManifestSHA256 == "" || c.TargetSetSHA256 == "" {
		t.Fatalf("corpus identity: %d %+v", len(c.Fixtures), c)
	}
	sources := make([]matching.Source, len(c.Fixtures))
	for i, f := range c.Fixtures {
		s, e := matching.ParseSource(f.Key, f.XML)
		if e != nil || s.ETTN != f.ETTN || s.RawSHA256 != f.SHA256 {
			t.Fatalf("source %d parser: %+v %v", i, s, e)
		}
		sources[i] = s
	}
	got := matching.Evaluate(sources, c.Targets, c.Mappings)
	counts := map[string]int{}
	for i, d := range got {
		want, target := oracle(i)
		if d.Outcome != want || d.TargetID != target {
			t.Fatalf("oracle %d: %+v want %s/%s", i, d, want, target)
		}
		counts[d.Outcome]++
	}
	if counts[matching.Matched] != 960 || counts[matching.Ambiguous] != 20 || counts[matching.UnknownProvider] != 10 || counts[matching.Unmatched] != 10 {
		t.Fatalf("counts: %+v", counts)
	}
	// Reordering targets cannot change the result or select a different winner.
	for i, j := 0, len(c.Targets)-1; i < j; i, j = i+1, j-1 {
		c.Targets[i], c.Targets[j] = c.Targets[j], c.Targets[i]
	}
	again := matching.Evaluate(sources, c.Targets, c.Mappings)
	for i := range got {
		if got[i] != again[i] {
			t.Fatalf("target order changed %d: %+v / %+v", i, got[i], again[i])
		}
	}
}

func TestExactMutationRemovesMatch(t *testing.T) {
	c := matching.Generate1000()
	base, e := matching.ParseSource(c.Fixtures[0].Key, c.Fixtures[0].XML)
	if e != nil {
		t.Fatal(e)
	}
	mutations := []func(*matching.Source){
		func(s *matching.Source) { s.SupplierKey = "UNKNOWN" },
		func(s *matching.Source) { s.ClaimRef = "CLAIM-OTHER" },
		func(s *matching.Source) { s.BatchRef = "BATCH-OTHER" },
		func(s *matching.Source) { s.IssueDate = "2026-11-12" },
		func(s *matching.Source) { s.Currency = "USD" },
		func(s *matching.Source) { s.Amount = "100.000001" },
	}
	for i, mutate := range mutations {
		v := base
		mutate(&v)
		d := matching.Evaluate([]matching.Source{v}, c.Targets, c.Mappings)[0]
		if d.Outcome == matching.Matched {
			t.Fatalf("mutation %d matched: %+v", i, d)
		}
	}
	// Duplicated and malformed extension fields must not be chosen by order.
	raw := c.Fixtures[0].XML
	bad := bytes.Replace(raw, []byte("</sm:ClaimRef>"), []byte("</sm:ClaimRef><sm:ClaimRef>CLAIM-OTHER</sm:ClaimRef>"), 1)
	if _, e = matching.ParseSource("duplicate", bad); e == nil {
		t.Fatal("duplicate reference accepted")
	}
	bad = bytes.Replace(raw, []byte("100.000000"), []byte("100.0000001"), 1)
	if _, e = matching.ParseSource("decimal tail", bad); e != nil {
		t.Fatal(e)
	}
	bad = bytes.Replace(raw, []byte(`schemeID="SYNTHETIC">SUP-A`), []byte(`schemeID="SYNTHETIC">SUP-B`), 1)
	if _, e = matching.ParseSource("supplier mismatch", bad); e == nil {
		t.Fatal("extension supplier overrode invoice supplier")
	}
	bad = append([]byte(`<!DOCTYPE Invoice [<!ENTITY x "SUP-A">]>`), raw...)
	if _, e = matching.ParseSource("DTD", bad); e == nil {
		t.Fatal("DTD accepted")
	}
	bad = bytes.Replace(raw, []byte("</sm:Match>"), []byte("</sm:Match><sm:Match/>"), 1)
	if _, e = matching.ParseSource("multiple matcher containers", bad); e == nil {
		t.Fatal("second matcher container accepted")
	}
}

func TestCandidateEdgeCollisionAndIdentityRefusal(t *testing.T) {
	shared := matching.Target{ID: "T1", ClaimRef: "C1", BatchRef: "B1", ProviderID: "P", IssueDate: "2026-11-11", Currency: "TRY", Amount: "1.000000"}
	second := shared
	second.ID = "T2"
	second.BatchRef = "B2"
	a := matching.Source{Key: "A", ETTN: "a", SupplierKey: "S", ClaimRef: "C1", IssueDate: shared.IssueDate, Currency: shared.Currency, Amount: shared.Amount}
	b := a
	b.Key = "B"
	b.ETTN = "b"
	b.BatchRef = "B1"
	got := matching.Evaluate([]matching.Source{a, b}, []matching.Target{shared, second}, []matching.ProviderMapping{{SupplierKey: "S", ProviderID: "P"}})
	if got[0].Outcome != matching.Ambiguous || got[1].Outcome != matching.Ambiguous {
		t.Fatalf("candidate edge collision: %+v", got)
	}
	if err := matching.ValidateCohort([]matching.Source{a, b}, []matching.Target{shared, second}, []matching.ProviderMapping{{SupplierKey: "S", ProviderID: "P"}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		sources  []matching.Source
		targets  []matching.Target
		mappings []matching.ProviderMapping
	}{
		{"duplicate source key", []matching.Source{a, a}, []matching.Target{shared}, []matching.ProviderMapping{{SupplierKey: "S", ProviderID: "P"}}},
		{"duplicate ETTN", []matching.Source{a, {Key: "B", ETTN: "a"}}, []matching.Target{shared}, []matching.ProviderMapping{{SupplierKey: "S", ProviderID: "P"}}},
		{"duplicate target ID", []matching.Source{a}, []matching.Target{shared, shared}, []matching.ProviderMapping{{SupplierKey: "S", ProviderID: "P"}}},
		{"duplicate supplier mapping", []matching.Source{a}, []matching.Target{shared}, []matching.ProviderMapping{{SupplierKey: "S", ProviderID: "P"}, {SupplierKey: "S", ProviderID: "P"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := matching.ValidateCohort(tc.sources, tc.targets, tc.mappings); err == nil {
				t.Fatal("identity ambiguity accepted")
			}
		})
	}
}
