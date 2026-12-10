package ruleaudit

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func fixture() (Inputs, expected) {
	var nsb strings.Builder
	for _, p := range []string{"sh", "ef", "inv", "apr", "desp", "recp", "cac", "cbc", "ext", "ds", "xades", "hr", "oa", "xsi"} {
		fmt.Fprintf(&nsb, `<ns prefix="%s" uri="%s"/>`, p, officialNamespaces[p])
	}
	main := `<schema xmlns="` + ns + `" queryBinding="xslt3">` + nsb.String() + `<include href="UBL-TR_Codelist.xml#codes"/><include href="UBL-TR_Common_Schematron.xml#abstracts"/><pattern id="p"><rule context="//cbc:ID"><extends rule="A"/></rule></pattern></schema>`
	common := `<schema xmlns="` + ns + `"><pattern id="abstracts"><rule id="A" abstract="true"><assert test="true()">ok</assert></rule></pattern></schema>`
	code := `<schema xmlns="` + ns + `"><pattern id="codes"><let name="x" value="'a'"/></pattern></schema>`
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("schxslt/2.0/pipeline-for-svrl.xsl")
	_, _ = f.Write([]byte("x"))
	_ = z.Close()
	in := Inputs{[]byte(main), []byte(common), []byte(code), b.Bytes()}
	hash := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	exp := expected{hash(in.Main), hash(in.Common), hash(in.Codelist), hash(in.CompilerZIP), 1, 1, 1, 1, 1, 1}
	return in, exp
}

func has(r Report, code string) bool {
	for _, i := range r.Issues {
		if i.Code == code {
			return true
		}
	}
	return false
}

func TestSyntheticCompleteSource(t *testing.T) {
	in, e := fixture()
	r := audit(in, e)
	if !r.SourceAdmissible {
		t.Fatalf("unexpected rejection: %+v", r.Issues)
	}
}

func TestFailClosedChanges(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Inputs)
		code   string
	}{
		{"changed bytes", func(i *Inputs) { i.Main = append(i.Main, ' ') }, "hash_mismatch"},
		{"omitted rule", func(i *Inputs) {
			i.Main = []byte(strings.Replace(string(i.Main), `<rule context="//cbc:ID"><extends rule="A"/></rule>`, "", 1))
		}, "count_mismatch"},
		{"external include", func(i *Inputs) {
			i.Main = []byte(strings.Replace(string(i.Main), "UBL-TR_Codelist.xml#codes", "https://example.invalid/x", 1))
		}, "unsupported_include"},
		{"missing binding", func(i *Inputs) { i.Main = []byte(strings.Replace(string(i.Main), ` queryBinding="xslt3"`, "", 1)) }, "missing_binding"},
		{"top level rule", func(i *Inputs) {
			i.Main = []byte(strings.Replace(string(i.Main), `<pattern id="p"><rule context="//cbc:ID"><extends rule="A"/></rule></pattern>`, `<pattern id="p"/><rule context="//cbc:ID"><extends rule="A"/></rule>`, 1))
		}, "unpatterned_rule"},
		{"unknown extension", func(i *Inputs) { i.Main = []byte(strings.Replace(string(i.Main), `rule="A"`, `rule="B"`, 1)) }, "unknown_extension"},
		{"cycle", func(i *Inputs) {
			i.Common = []byte(strings.Replace(string(i.Common), `<assert test="true()">ok</assert>`, `<extends rule="A"/><assert test="true()">ok</assert>`, 1))
		}, "cyclic_extension"},
		{"namespace change", func(i *Inputs) {
			i.Main = []byte(strings.Replace(string(i.Main), officialNamespaces["cbc"], "urn:wrong", 1))
		}, "unknown_namespace"},
		{"malformed XML", func(i *Inputs) { i.Main = []byte(`<schema xmlns="` + ns + `"><pattern></schema>`) }, "invalid_xml"},
		{"oversized XML", func(i *Inputs) { i.Main = bytes.Repeat([]byte{'x'}, maxXML+1) }, "size_limit"},
		{"nested include", func(i *Inputs) {
			i.Main = []byte(strings.Replace(string(i.Main), `#codes"/>`, `#codes"><rule context="x"/></include>`, 1))
		}, "unsupported_structure"},
		{"text after root", func(i *Inputs) { i.Main = append(i.Main, []byte("unexpected")...) }, "invalid_xml"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in, e := fixture()
			tc.change(&in)
			r := audit(in, e)
			if r.SourceAdmissible || !has(r, tc.code) {
				t.Fatalf("want %s rejection; got %+v", tc.code, r.Issues)
			}
		})
	}
}

func TestSharedExtensionGraphIsBounded(t *testing.T) {
	in, e := fixture()
	// Each node points to the next two nodes, creating exponentially many paths.
	// The memoized graph walk must inspect each node only once.
	var b strings.Builder
	b.WriteString(`<schema xmlns="` + ns + `"><pattern id="abstracts">`)
	for n := 0; n < 24; n++ {
		fmt.Fprintf(&b, `<rule id="N%d" abstract="true">`, n)
		for k := 1; k <= 2; k++ {
			if n+k < 24 {
				fmt.Fprintf(&b, `<extends rule="N%d"/>`, n+k)
			}
		}
		b.WriteString(`<assert test="true()">ok</assert></rule>`)
	}
	b.WriteString(`</pattern></schema>`)
	in.Common = []byte(b.String())
	in.Main = []byte(strings.Replace(string(in.Main), `rule="A"`, `rule="N0"`, 1))
	r := audit(in, e)
	if r.SourceAdmissible || !has(r, "unsupported_structure") {
		t.Fatalf("expected unsupported abstract extensions: %+v", r.Issues)
	}
}

func TestDeterministicReport(t *testing.T) {
	in, e := fixture()
	in.Main = append(in.Main, ' ')
	a, b := audit(in, e), audit(in, e)
	if fmt.Sprint(a) != fmt.Sprint(b) {
		t.Fatalf("reports differ")
	}
}
