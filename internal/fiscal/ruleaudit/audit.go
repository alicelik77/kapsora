// Package ruleaudit checks the exact public Schematron inputs before any compiler
// is allowed to turn them into executable rules. It does not execute rules.
package ruleaudit

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

const ns = "http://purl.oclc.org/dsdl/schematron"

var officialNamespaces = map[string]string{
	"sh":    "http://www.unece.org/cefact/namespaces/StandardBusinessDocumentHeader",
	"ef":    "http://www.efatura.gov.tr/package-namespace",
	"inv":   "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2",
	"apr":   "urn:oasis:names:specification:ubl:schema:xsd:ApplicationResponse-2",
	"desp":  "urn:oasis:names:specification:ubl:schema:xsd:DespatchAdvice-2",
	"recp":  "urn:oasis:names:specification:ubl:schema:xsd:ReceiptAdvice-2",
	"cac":   "urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2",
	"cbc":   "urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2",
	"ext":   "urn:oasis:names:specification:ubl:schema:xsd:CommonExtensionComponents-2",
	"ds":    "http://www.w3.org/2000/09/xmldsig#",
	"xades": "http://uri.etsi.org/01903/v1.3.2#",
	"hr":    "http://www.hr-xml.org/3",
	"oa":    "http://www.openapplications.org/oagis/9",
	"xsi":   "http://www.w3.org/2001/XMLSchema-instance",
}

type Inputs struct {
	Main, Common, Codelist, CompilerZIP []byte
}

type Issue struct {
	Code     string `json:"code"`
	Artifact string `json:"artifact"`
	Detail   string `json:"detail,omitempty"`
}

type Artifact struct {
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

type Report struct {
	SourceAdmissible bool                `json:"source_admissible"`
	Artifacts        map[string]Artifact `json:"artifacts"`
	Counts           map[string]int      `json:"counts"`
	Issues           []Issue             `json:"issues"`
}

type expected struct {
	main, common, codelist, compiler                               string
	patterns, mainRules, commonRules, assertions, extensions, lets int
}

var official = expected{
	main:     "a0a2794374108a3ebd4e472c748629d5e398ea9f63e67d3330fc1673999a4dab",
	common:   "44daa43d9c13bbf02c55db104c7199138779d329ab74d2c4b2ed751742dea8a4",
	codelist: "60aa2e531c21f99b522a2b72872f07bedebc57e00b0a1a6816a74dcd50100292",
	compiler: "e141fabd4804a0ea527945dc7253dd38f9ef8957d9b219b94e13d16859cff7f0",
	patterns: 9, mainRules: 120, commonRules: 130, assertions: 296, extensions: 202, lets: 40,
}

const maxXML = 1 << 20
const maxZIP = 2 << 20
const maxNodes = 10000
const maxDepth = 32

// Audit is deterministic and never opens a path, resolves an XML entity, or runs
// the compiler. A pass would only certify these source-admission checks.
func Audit(in Inputs) Report { return audit(in, official) }

func audit(in Inputs, exp expected) Report {
	r := Report{Artifacts: map[string]Artifact{}, Counts: map[string]int{}, Issues: []Issue{}}
	files := []struct {
		name  string
		data  []byte
		hash  string
		limit int
	}{
		{"main", in.Main, exp.main, maxXML}, {"common", in.Common, exp.common, maxXML},
		{"codelist", in.Codelist, exp.codelist, maxXML}, {"compiler", in.CompilerZIP, exp.compiler, maxZIP},
	}
	for _, f := range files {
		if len(f.data) == 0 || len(f.data) > f.limit {
			r.Artifacts[f.name] = Artifact{Bytes: len(f.data)}
			r.add("size_limit", f.name, "missing or over limit")
			continue
		}
		h := sha256.Sum256(f.data)
		sum := hex.EncodeToString(h[:])
		r.Artifacts[f.name] = Artifact{SHA256: sum, Bytes: len(f.data)}
		if sum != f.hash {
			r.add("hash_mismatch", f.name, "bytes differ from reviewed artifact")
		}
	}
	if len(in.CompilerZIP) > 0 && len(in.CompilerZIP) <= maxZIP {
		auditZIP(in.CompilerZIP, &r)
	}
	main := parse("main", in.Main, &r)
	common := parse("common", in.Common, &r)
	code := parse("codelist", in.Codelist, &r)
	if main != nil {
		inspectMain(main, &r)
	}
	if common != nil {
		inspectCommon(common, &r)
	}
	if code != nil {
		inspectCode(code, &r)
	}
	if main != nil && common != nil {
		inspectExtensions(main, common, &r)
	}
	checks := map[string]int{"main_patterns": exp.patterns, "main_rules": exp.mainRules, "common_rules": exp.commonRules, "common_assertions": exp.assertions, "main_extensions": exp.extensions, "codelist_variables": exp.lets}
	for key, want := range checks {
		if r.Counts[key] != want {
			r.add("count_mismatch", key, fmt.Sprintf("observed %d, expected %d", r.Counts[key], want))
		}
	}
	sort.Slice(r.Issues, func(i, j int) bool {
		a, b := r.Issues[i], r.Issues[j]
		if a.Artifact != b.Artifact {
			return a.Artifact < b.Artifact
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Detail < b.Detail
	})
	r.SourceAdmissible = len(r.Issues) == 0
	return r
}

func (r *Report) add(code, artifact, detail string) {
	r.Issues = append(r.Issues, Issue{code, artifact, detail})
}

type node struct {
	tag      string
	attrs    map[string]string
	children []*node
}

func parse(label string, data []byte, r *Report) *node {
	if len(data) == 0 || len(data) > maxXML {
		return nil
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	var root *node
	stack := []*node{}
	count := 0
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			r.add("invalid_xml", label, "XML decoding failed")
			return nil
		}
		switch x := t.(type) {
		case xml.StartElement:
			count++
			if count > maxNodes || len(stack) >= maxDepth {
				r.add("xml_budget", label, "node or depth limit exceeded")
				return nil
			}
			if x.Name.Space != ns {
				r.add("unknown_namespace", label, "element outside Schematron namespace")
			}
			n := &node{tag: x.Name.Local, attrs: map[string]string{}}
			for _, a := range x.Attr {
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" && a.Name.Space == "" {
					continue
				}
				if a.Name.Space != "" {
					r.add("unknown_namespace", label, "namespaced attribute")
					continue
				}
				if _, ok := n.attrs[a.Name.Local]; ok {
					r.add("duplicate_attribute", label, a.Name.Local)
				}
				n.attrs[a.Name.Local] = a.Value
			}
			if len(stack) == 0 {
				if root != nil {
					r.add("invalid_xml", label, "multiple roots")
					return nil
				}
				root = n
			} else {
				p := stack[len(stack)-1]
				p.children = append(p.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) == 0 {
				r.add("invalid_xml", label, "unbalanced element")
				return nil
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 && len(bytes.TrimSpace(x)) != 0 {
				r.add("invalid_xml", label, "text outside root")
			}
		case xml.Directive:
			r.add("unsupported_directive", label, "XML directive")
		case xml.ProcInst:
			if x.Target != "xml" {
				r.add("unsupported_instruction", label, "processing instruction")
			}
		}
	}
	if root == nil || root.tag != "schema" {
		r.add("unsupported_root", label, "expected sch:schema")
		return nil
	}
	return root
}

func auditZIP(data []byte, r *Report) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		r.add("invalid_zip", "compiler", "archive cannot be read")
		return
	}
	seen := map[string]bool{}
	pipeline := false
	if len(z.File) > 256 {
		r.add("zip_budget", "compiler", "too many entries")
		return
	}
	for _, f := range z.File {
		if seen[f.Name] || strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, "\\") || strings.Contains(f.Name, ":") || f.Mode()&os.ModeSymlink != 0 {
			r.add("unsafe_zip_entry", "compiler", "duplicate or unsafe entry")
			continue
		}
		seen[f.Name] = true
		if f.UncompressedSize64 > maxZIP {
			r.add("zip_budget", "compiler", "entry too large")
		}
		if strings.HasSuffix(f.Name, "2.0/pipeline-for-svrl.xsl") {
			pipeline = true
		}
	}
	if !pipeline {
		r.add("missing_pipeline", "compiler", "SchXslt 2.0 SVRL pipeline absent")
	}
}

func allowed(r *Report, label string, n *node, parent string, attrs ...string) {
	a := map[string]bool{}
	for _, v := range attrs {
		a[v] = true
	}
	for k := range n.attrs {
		if !a[k] {
			r.add("unsupported_attribute", label, parent+"/"+n.tag+"@"+k)
		}
	}
}

func leaf(r *Report, label string, n *node) {
	if len(n.children) != 0 {
		r.add("unsupported_structure", label, n.tag+" has child elements")
	}
}

func inspectMain(root *node, r *Report) {
	allowed(r, "main", root, "", "queryBinding")
	if root.attrs["queryBinding"] == "" {
		r.add("missing_binding", "main", "queryBinding is absent")
	} else if root.attrs["queryBinding"] != "xslt3" {
		r.add("unsupported_binding", "main", root.attrs["queryBinding"])
	}
	includes := map[string]bool{}
	nsSeen := map[string]bool{}
	for _, n := range root.children {
		switch n.tag {
		case "ns":
			allowed(r, "main", n, "schema", "prefix", "uri")
			leaf(r, "main", n)
			p := n.attrs["prefix"]
			if p == "" || n.attrs["uri"] == "" || nsSeen[p] {
				r.add("invalid_namespace", "main", "missing or duplicate namespace binding")
			}
			if officialNamespaces[p] != n.attrs["uri"] {
				r.add("unknown_namespace", "main", "binding differs from reviewed source")
			}
			nsSeen[p] = true
			r.Counts["main_namespaces"]++
		case "include":
			allowed(r, "main", n, "schema", "href")
			leaf(r, "main", n)
			href := n.attrs["href"]
			if href != "UBL-TR_Codelist.xml#codes" && href != "UBL-TR_Common_Schematron.xml#abstracts" {
				r.add("unsupported_include", "main", "include is outside pinned fragments")
			}
			if includes[href] {
				r.add("duplicate_include", "main", "fragment included more than once")
			}
			includes[href] = true
			r.Counts["main_includes"]++
		case "let":
			inspectLet(n, "main", r)
		case "pattern":
			allowed(r, "main", n, "schema", "id")
			r.Counts["main_patterns"]++
			for _, c := range n.children {
				if c.tag != "rule" {
					r.add("unsupported_structure", "main", "pattern child "+c.tag)
					continue
				}
				inspectMainRule(c, r)
			}
		case "rule":
			r.add("unpatterned_rule", "main", "rule directly under schema")
			inspectMainRule(n, r)
		default:
			r.add("unsupported_structure", "main", "schema child "+n.tag)
		}
	}
	for _, href := range []string{"UBL-TR_Codelist.xml#codes", "UBL-TR_Common_Schematron.xml#abstracts"} {
		if !includes[href] {
			r.add("missing_include", "main", href)
		}
	}
	if r.Counts["main_namespaces"] != 14 {
		r.add("count_mismatch", "main_namespaces", fmt.Sprintf("observed %d, expected 14", r.Counts["main_namespaces"]))
	}
}

func inspectMainRule(n *node, r *Report) {
	allowed(r, "main", n, "pattern", "context", "id")
	if n.attrs["context"] == "" {
		r.add("missing_context", "main", "rule context absent")
	}
	r.Counts["main_rules"]++
	for _, c := range n.children {
		if c.tag != "extends" {
			r.add("unsupported_structure", "main", "rule child "+c.tag)
			continue
		}
		allowed(r, "main", c, "rule", "rule")
		leaf(r, "main", c)
		if c.attrs["rule"] == "" {
			r.add("missing_extension", "main", "abstract target absent")
		}
		r.Counts["main_extensions"]++
	}
}

func inspectCommon(root *node, r *Report) {
	allowed(r, "common", root, "")
	ids := map[string]bool{}
	for _, p := range root.children {
		if p.tag != "pattern" {
			r.add("unsupported_structure", "common", "schema child "+p.tag)
			continue
		}
		allowed(r, "common", p, "schema", "id", "abstract", "name")
		if p.attrs["id"] != "abstracts" {
			r.add("invalid_fragment", "common", "expected abstracts pattern")
		}
		r.Counts["common_patterns"]++
		for _, n := range p.children {
			switch n.tag {
			case "p":
				allowed(r, "common", n, "pattern", "name")
				if len(n.children) > 0 {
					r.add("unsupported_structure", "common", "p has elements")
				}
			case "rule":
				allowed(r, "common", n, "pattern", "id", "abstract")
				id := n.attrs["id"]
				if id == "" || ids[id] {
					r.add("invalid_abstract_id", "common", "missing or duplicate id")
				}
				ids[id] = true
				if n.attrs["abstract"] != "true" {
					r.add("nonabstract_rule", "common", "fragment rule must be abstract")
				}
				r.Counts["common_rules"]++
				for _, c := range n.children {
					if c.tag != "assert" {
						r.add("unsupported_structure", "common", "rule child "+c.tag)
						continue
					}
					allowed(r, "common", c, "rule", "test")
					if c.attrs["test"] == "" {
						r.add("missing_test", "common", "assert test absent")
					}
					r.Counts["common_assertions"]++
					for _, v := range c.children {
						if v.tag != "value-of" && v.tag != "name" {
							r.add("unsupported_structure", "common", "assert child "+v.tag)
							continue
						}
						if v.tag == "value-of" {
							allowed(r, "common", v, "assert", "select")
						} else {
							allowed(r, "common", v, "assert")
						}
						if len(v.children) > 0 {
							r.add("unsupported_structure", "common", "nested assertion markup")
						}
					}
				}
			default:
				r.add("unsupported_structure", "common", "pattern child "+n.tag)
			}
		}
	}
	if r.Counts["common_patterns"] != 1 {
		r.add("count_mismatch", "common_patterns", fmt.Sprintf("observed %d, expected 1", r.Counts["common_patterns"]))
	}
}

func inspectCode(root *node, r *Report) {
	allowed(r, "codelist", root, "")
	for _, p := range root.children {
		if p.tag != "pattern" {
			r.add("unsupported_structure", "codelist", "schema child "+p.tag)
			continue
		}
		allowed(r, "codelist", p, "schema", "id", "name")
		if p.attrs["id"] != "codes" {
			r.add("invalid_fragment", "codelist", "expected codes pattern")
		}
		r.Counts["codelist_patterns"]++
		for _, n := range p.children {
			if n.tag != "let" {
				r.add("unsupported_structure", "codelist", "pattern child "+n.tag)
				continue
			}
			inspectLet(n, "codelist", r)
			r.Counts["codelist_variables"]++
		}
	}
	if r.Counts["codelist_patterns"] != 1 {
		r.add("count_mismatch", "codelist_patterns", fmt.Sprintf("observed %d, expected 1", r.Counts["codelist_patterns"]))
	}
}

func inspectLet(n *node, label string, r *Report) {
	allowed(r, label, n, "pattern", "name", "value")
	if n.attrs["name"] == "" || n.attrs["value"] == "" || len(n.children) > 0 {
		r.add("invalid_variable", label, "name/value absent or nested elements")
	}
}

func inspectExtensions(main, common *node, r *Report) {
	ids := map[string]*node{}
	for _, p := range common.children {
		for _, n := range p.children {
			if n.tag == "rule" && n.attrs["id"] != "" {
				ids[n.attrs["id"]] = n
			}
		}
	}
	// Each abstract node and edge is visited once. Malformed shared graphs cannot
	// multiply work by the number of main rule references.
	state := map[string]uint8{}
	var visit func(string)
	visit = func(id string) {
		if state[id] == 1 {
			r.add("cyclic_extension", "common", "abstract extension cycle")
			return
		}
		if state[id] == 2 {
			return
		}
		n, ok := ids[id]
		if !ok {
			r.add("unknown_extension", "common", "abstract target missing")
			return
		}
		state[id] = 1
		for _, c := range n.children {
			if c.tag == "extends" {
				visit(c.attrs["rule"])
			}
		}
		state[id] = 2
	}
	keys := make([]string, 0, len(ids))
	for id := range ids {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	for _, id := range keys {
		visit(id)
	}
	for _, p := range main.children {
		switch p.tag {
		case "pattern":
			for _, n := range p.children {
				for _, c := range n.children {
					if c.tag == "extends" {
						if _, ok := ids[c.attrs["rule"]]; !ok {
							r.add("unknown_extension", "main", "abstract target missing")
						}
					}
				}
			}
		case "rule":
			for _, c := range p.children {
				if c.tag == "extends" {
					if _, ok := ids[c.attrs["rule"]]; !ok {
						r.add("unknown_extension", "main", "abstract target missing")
					}
				}
			}
		}
	}
}
