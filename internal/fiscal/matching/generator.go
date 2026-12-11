package matching

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
)

const GeneratorVersion = "synthetic-match-corpus-v1"
const CorpusSize = 1000
const ScenarioFull = "synthetic-match-1000-v1"
const ScenarioSmall = "synthetic-match-small-v1"
const FullManifestSHA256 = "e535bddb2d5672e8fd3628ef2ca1208213031bb38e8227019302637ea5c6f62f"
const FullTargetSetSHA256 = "d08a26cf410dd2c1088153269315dcf533d4788c18d4d663ff2b1cfea6fbff1e"
const SmallManifestSHA256 = "b4b09ac9c9fda21366821b562c0a16b9c727f33e173bdfac3d41e15dc8e9d01e"
const SmallTargetSetSHA256 = "e45a0d0cb9c66b2379b4c00f5b064e6141dc2c9e3c27f98b8960a10232dde428"

// Fixture carries no expected result label. The acceptance oracle is kept in
// test-only code and is never read by Evaluate or generated runtime data.
type Fixture struct {
	Key, ETTN, SHA256 string
	XML               []byte
}
type Corpus struct {
	Fixtures        []Fixture
	Targets         []Target
	Mappings        []ProviderMapping
	ManifestSHA256  string
	TargetSetSHA256 string
}

func writeFields(h hash.Hash, fields ...string) {
	for _, v := range fields {
		_, _ = fmt.Fprintf(h, "%d:%s", len(v), v)
	}
}

func TargetSetHash(targets []Target, mappings []ProviderMapping) string {
	h := sha256.New()
	for _, target := range targets {
		writeFields(h, target.ID, target.ClaimRef, target.BatchRef, target.ProviderID, target.IssueDate, target.Currency, target.Amount)
	}
	for _, mapping := range mappings {
		writeFields(h, mapping.SupplierKey, mapping.ProviderID)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Generate1000 has a finite, disclosed distribution. The public generator
// defines inputs only; independent acceptance tests hold the expected labels.
func Generate1000() Corpus {
	c := Corpus{Fixtures: make([]Fixture, 0, CorpusSize), Targets: make([]Target, 0, CorpusSize+10), Mappings: []ProviderMapping{{SupplierKey: "SUP-A", ProviderID: "PROVIDER-A"}}}
	addTarget := func(id, claim, batch, date, currency, amount string) {
		c.Targets = append(c.Targets, Target{ID: id, ClaimRef: claim, BatchRef: batch, ProviderID: "PROVIDER-A", IssueDate: date, Currency: currency, Amount: amount})
	}
	for i := 0; i < CorpusSize; i++ {
		key := fmt.Sprintf("match-%04d", i)
		claim := fmt.Sprintf("CLAIM-%04d", i)
		batch := fmt.Sprintf("BATCH-%04d", i)
		amount := fmt.Sprintf("%d.%06d", 100+i, i%1000)
		date, currency, supplier := "2026-11-11", "TRY", "SUP-A"
		switch {
		case i < 960:
			addTarget(fmt.Sprintf("TARGET-%04d", i), claim, batch, date, currency, amount)
		case i < 970:
			addTarget(fmt.Sprintf("TARGET-%04d-A", i), claim, batch, date, currency, amount)
			addTarget(fmt.Sprintf("TARGET-%04d-B", i), claim, batch, date, currency, amount)
		case i < 980:
			// Two different invoices compete for the same synthetic target.
			pair := 970 + (i-970)/2*2
			claim = fmt.Sprintf("CLAIM-%04d", pair)
			batch = fmt.Sprintf("BATCH-%04d", pair)
			amount = fmt.Sprintf("%d.%06d", 100+pair, pair%1000)
			if i == pair {
				addTarget(fmt.Sprintf("TARGET-%04d", pair), claim, batch, date, currency, amount)
			}
		case i < 990:
			supplier = fmt.Sprintf("UNKNOWN-%04d", i)
			addTarget(fmt.Sprintf("TARGET-%04d", i), claim, batch, date, currency, amount)
		case i < 993:
			addTarget(fmt.Sprintf("TARGET-%04d", i), claim, batch, "2026-11-12", currency, amount)
		case i < 996:
			addTarget(fmt.Sprintf("TARGET-%04d", i), claim, batch, date, "USD", amount)
		case i < 998:
			addTarget(fmt.Sprintf("TARGET-%04d", i), claim, batch, date, currency, amount+"1")
		default:
			addTarget(fmt.Sprintf("TARGET-%04d-A", i), claim, "BATCH-OTHER", date, currency, amount)
			addTarget(fmt.Sprintf("TARGET-%04d-B", i), "CLAIM-OTHER", batch, date, currency, amount)
		}
		ettn := fmt.Sprintf("30000000-0000-4000-8000-%012d", i+1)
		raw := []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2" xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2" xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2" xmlns:ext="urn:oasis:names:specification:ubl:schema:xsd:CommonExtensionComponents-2" xmlns:sm="%s"><ext:UBLExtensions><ext:UBLExtension><ext:ExtensionContent><sm:Match><sm:SupplierKey>%s</sm:SupplierKey><sm:ClaimRef>%s</sm:ClaimRef><sm:BatchRef>%s</sm:BatchRef></sm:Match></ext:ExtensionContent></ext:UBLExtension></ext:UBLExtensions><cbc:ProfileID>TICARIFATURA</cbc:ProfileID><cbc:ID>SYNMATCH%04d</cbc:ID><cbc:UUID>%s</cbc:UUID><cbc:IssueDate>%s</cbc:IssueDate><cbc:InvoiceTypeCode>SATIS</cbc:InvoiceTypeCode><cbc:DocumentCurrencyCode>%s</cbc:DocumentCurrencyCode><cac:AccountingSupplierParty><cac:Party><cac:PartyIdentification><cbc:ID schemeID="SYNTHETIC">%s</cbc:ID></cac:PartyIdentification></cac:Party></cac:AccountingSupplierParty><cac:LegalMonetaryTotal><cbc:PayableAmount currencyID="%s">%s</cbc:PayableAmount></cac:LegalMonetaryTotal></Invoice>`, ReferenceNS, supplier, claim, batch, i, ettn, date, currency, supplier, currency, amount))
		digest := sha256.Sum256(raw)
		c.Fixtures = append(c.Fixtures, Fixture{Key: key, ETTN: ettn, SHA256: hex.EncodeToString(digest[:]), XML: raw})
	}
	m := sha256.New()
	writeFields(m, GeneratorVersion, PolicyVersion)
	for _, f := range c.Fixtures {
		writeFields(m, f.Key, f.ETTN, f.SHA256)
	}
	t := sha256.New()
	for _, target := range c.Targets {
		writeFields(t, target.ID, target.ClaimRef, target.BatchRef, target.ProviderID, target.IssueDate, target.Currency, target.Amount)
	}
	for _, mapping := range c.Mappings {
		writeFields(t, mapping.SupplierKey, mapping.ProviderID)
	}
	c.TargetSetSHA256 = hex.EncodeToString(t.Sum(nil))
	writeFields(m, c.TargetSetSHA256)
	c.ManifestSHA256 = hex.EncodeToString(m.Sum(nil))
	return c
}

type ScenarioInfo struct {
	Key              string `json:"key"`
	GeneratorVersion string `json:"generatorVersion"`
	PolicyVersion    string `json:"policyVersion"`
	SourceCount      int    `json:"sourceCount"`
	TargetCount      int    `json:"targetCount"`
	ManifestSHA256   string `json:"manifestSha256"`
	TargetSetSHA256  string `json:"targetSetSha256"`
}

// GenerateScenario is a finite catalog. The small journey preserves one
// example of each disclosed category with the same parser and matcher policy.
func GenerateScenario(key string) (Corpus, ScenarioInfo, error) {
	full := Generate1000()
	if full.ManifestSHA256 != FullManifestSHA256 || full.TargetSetSHA256 != FullTargetSetSHA256 {
		return Corpus{}, ScenarioInfo{}, ErrSource
	}
	var c Corpus
	switch key {
	case ScenarioFull:
		c = full
	case ScenarioSmall:
		for _, i := range []int{0, 960, 980, 990} {
			c.Fixtures = append(c.Fixtures, full.Fixtures[i])
		}
		for _, target := range full.Targets {
			if target.ID == "TARGET-0000" || target.ID == "TARGET-0960-A" || target.ID == "TARGET-0960-B" || target.ID == "TARGET-0980" || target.ID == "TARGET-0990" {
				c.Targets = append(c.Targets, target)
			}
		}
		c.Mappings = append(c.Mappings, full.Mappings...)
		m := sha256.New()
		writeFields(m, GeneratorVersion, PolicyVersion, key)
		for _, f := range c.Fixtures {
			writeFields(m, f.Key, f.ETTN, f.SHA256)
		}
		t := sha256.New()
		for _, target := range c.Targets {
			writeFields(t, target.ID, target.ClaimRef, target.BatchRef, target.ProviderID, target.IssueDate, target.Currency, target.Amount)
		}
		for _, mapping := range c.Mappings {
			writeFields(t, mapping.SupplierKey, mapping.ProviderID)
		}
		c.TargetSetSHA256 = hex.EncodeToString(t.Sum(nil))
		writeFields(m, c.TargetSetSHA256)
		c.ManifestSHA256 = hex.EncodeToString(m.Sum(nil))
	default:
		return Corpus{}, ScenarioInfo{}, ErrSource
	}
	if key == ScenarioSmall && (c.ManifestSHA256 != SmallManifestSHA256 || c.TargetSetSHA256 != SmallTargetSetSHA256) {
		return Corpus{}, ScenarioInfo{}, ErrSource
	}
	return c, ScenarioInfo{Key: key, GeneratorVersion: GeneratorVersion, PolicyVersion: PolicyVersion, SourceCount: len(c.Fixtures), TargetCount: len(c.Targets), ManifestSHA256: c.ManifestSHA256, TargetSetSHA256: c.TargetSetSHA256}, nil
}

func CatalogFixture(scenario string, sequence int) (Fixture, error) {
	c, _, err := GenerateScenario(scenario)
	if err != nil || sequence < 0 || sequence >= len(c.Fixtures) {
		return Fixture{}, ErrSource
	}
	f := c.Fixtures[sequence]
	f.XML = append([]byte(nil), f.XML...)
	return f, nil
}
