// Package validation gives a bounded, offline XSD-only result for one UBL-TR
// Invoice. It does not establish Schematron, signature, provenance or fiscal
// validity, and is deliberately not wired into the fiscal application.
package validation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/knroy/go-xml/xdm"
	"github.com/knroy/go-xml/xsd"
)

//go:embed schema
var schemaFiles embed.FS

const (
	Pass                = "PASS"
	Reject              = "REJECT"
	Unsupported         = "UNSUPPORTED"
	ResourceLimit       = "RESOURCE_LIMIT"
	Unavailable         = "UNAVAILABLE"
	Internal            = "INTERNAL"
	RulesUnavailable    = "UNAVAILABLE"
	SignatureNotChecked = "NOT_CHECKED"
	maxBytes            = 2 << 20
	maxDepth            = 64
	maxElements         = 10000
	maxNodes            = 20000
	maxAttributes       = 128
	maxScalarBytes      = 64 << 10
	maxErrors           = 8
	maxConcurrent       = 2
)

// Result is evidence only. No value here is a trusted fiscal document status.
type Result struct {
	RawSHA256            string
	SchemaManifestSHA256 string
	SchemaArchiveSHA256  string
	EngineVersion        string
	PolicyVersion        string
	XSD                  string
	Rules                string
	Signature            string
}

type Validator struct {
	schema *xsd.Schema
	gate   chan struct{}
}

func sortedSchemaNames() []string {
	names := make([]string, 0, len(schemaHashes))
	for name := range schemaHashes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

var defaultOnce sync.Once
var defaultValidator *Validator
var defaultErr error

// Default verifies the embedded schema manifest and compiles a closed XSD
// graph once. A failure is persistent, never replaced by a partial graph.
func Default() (*Validator, error) {
	defaultOnce.Do(func() { defaultValidator, defaultErr = newFromFS(schemaFiles) })
	return defaultValidator, defaultErr
}

func newFromFS(files fs.FS) (*Validator, error) {
	content := make(map[string][]byte, len(schemaHashes))
	h := sha256.New()
	for _, name := range sortedSchemaNames() {
		b, err := fs.ReadFile(files, "schema/"+name)
		if err != nil || len(b) == 0 || len(b) > 512<<10 {
			return nil, errors.New("schema bundle unavailable")
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != schemaHashes[name] {
			return nil, errors.New("schema bundle unavailable")
		}
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(b)
		h.Write([]byte{0})
		content[name] = b
	}
	if hex.EncodeToString(h.Sum(nil)) != SchemaManifestSHA256 {
		return nil, errors.New("schema bundle unavailable")
	}
	root, err := xdm.ParseString(string(content["maindoc/UBL-Invoice-2.1.xsd"]), xdm.ParseOptions{
		MaxBytes: 512 << 10, MaxDepth: 64, MaxNodes: 20000,
	})
	if err != nil {
		return nil, errors.New("schema bundle unavailable")
	}
	resolver := &closedResolver{sources: content}
	schema, err := xsd.Load(root.Root, "maindoc/UBL-Invoice-2.1.xsd", xsd.Options{
		Resolver: resolver, MaxDocuments: len(content), MaxContentModelPositions: 8192,
		ParseOptions: xdm.ParseOptions{AllowDOCTYPE: true, MaxBytes: 512 << 10, MaxDepth: 64, MaxNodes: 20000},
	})
	if err != nil || resolver.used != len(content)-1 {
		return nil, errors.New("schema bundle unavailable")
	}
	return &Validator{schema: schema, gate: make(chan struct{}, maxConcurrent)}, nil
}

// closedResolver permits only the exact relative paths reachable within the
// pinned manifest. It never reads a path, URL, or instance-provided hint.
type closedResolver struct {
	sources map[string][]byte
	seen    map[string]struct{}
	used    int
}

func (r *closedResolver) Resolve(_ string, location, base string) (io.ReadCloser, string, error) {
	if location == "" || strings.ContainsAny(location, "\\:") || strings.HasPrefix(location, "/") || strings.HasPrefix(base, "/") {
		return nil, "", errors.New("unapproved schema reference")
	}
	name := path.Clean(path.Join(path.Dir(base), location))
	if name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return nil, "", errors.New("unapproved schema reference")
	}
	b, ok := r.sources[name]
	if !ok {
		return nil, "", errors.New("unapproved schema reference")
	}
	if r.seen == nil {
		r.seen = make(map[string]struct{})
	}
	if _, was := r.seen[name]; !was {
		r.seen[name] = struct{}{}
		r.used++
	}
	return io.NopCloser(bytes.NewReader(b)), name, nil
}

// Validate admits at most two concurrent calls and never queues work. A
// deadline cancels the library validation synchronously; no worker survives
// the return. The bounded parser stage is synchronous as well.
func (v *Validator) Validate(ctx context.Context, raw []byte) Result {
	r := Result{SchemaManifestSHA256: SchemaManifestSHA256, SchemaArchiveSHA256: SchemaArchiveSHA256,
		EngineVersion: EngineVersion, PolicyVersion: PolicyVersion, XSD: Unavailable, Rules: RulesUnavailable, Signature: SignatureNotChecked}
	if v == nil || v.schema == nil {
		return r
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if len(raw) > maxBytes {
		r.XSD = ResourceLimit
		return r
	}
	sum := sha256.Sum256(raw)
	r.RawSHA256 = hex.EncodeToString(sum[:])
	select {
	case v.gate <- struct{}{}:
		defer func() { <-v.gate }()
	default:
		r.XSD = ResourceLimit
		return r
	}
	if err := ctx.Err(); err != nil {
		r.XSD = ResourceLimit
		return r
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if outcome := preflight(bounded, raw); outcome != Pass {
		r.XSD = outcome
		return r
	}
	doc, err := xdm.ParseString(string(raw), xdm.ParseOptions{MaxBytes: maxBytes, MaxDepth: maxDepth, MaxNodes: maxNodes})
	if err != nil {
		if errors.Is(err, xdm.ErrResourceLimit) {
			r.XSD = ResourceLimit
		} else {
			r.XSD = Reject
		}
		return r
	}
	if bounded.Err() != nil {
		r.XSD = ResourceLimit
		return r
	}
	err = v.schema.ValidateContext(bounded, doc.Root, xsd.ValidateOptions{MaxErrors: maxErrors, MaxDepth: maxDepth})
	switch {
	case err == nil:
		r.XSD = Pass
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, xdm.ErrResourceLimit):
		r.XSD = ResourceLimit
	default:
		var invalid *xsd.ValidationErrors
		if errors.As(err, &invalid) {
			r.XSD = Reject
		} else {
			r.XSD = Internal
		}
	}
	return r
}

func preflight(ctx context.Context, raw []byte) string {
	if len(raw) == 0 {
		return Reject
	}
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Strict = true
	depth, elements, nodes := 0, 0, 0
	scalars := make([]int, 0, 16)
	for {
		if ctx.Err() != nil {
			return ResourceLimit
		}
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Reject
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			elements++
			nodes += 1 + len(t.Attr)
			// This package validates Invoice documents, not arbitrary roots with
			// an xsi:type naming a type from the loaded schema graph. The engine
			// permits the latter; enforce the declared document element here.
			if elements == 1 && (t.Name.Space != "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2" || t.Name.Local != "Invoice") {
				return Reject
			}
			if depth > maxDepth || elements > maxElements || len(t.Attr) > maxAttributes {
				return ResourceLimit
			}
			attrs := make(map[xml.Name]struct{}, len(t.Attr))
			for _, a := range t.Attr {
				if len(a.Value) > maxScalarBytes {
					return ResourceLimit
				}
				if _, duplicate := attrs[a.Name]; duplicate {
					return Reject
				}
				attrs[a.Name] = struct{}{}
				if a.Name.Space == "http://www.w3.org/2001/XMLSchema-instance" &&
					(a.Name.Local == "schemaLocation" || a.Name.Local == "noNamespaceSchemaLocation") {
					return Unsupported
				}
			}
			scalars = append(scalars, 0)
		case xml.CharData:
			nodes++
			if depth > 0 {
				scalars[depth-1] += len(t)
				if scalars[depth-1] > maxScalarBytes {
					return ResourceLimit
				}
			}
		case xml.EndElement:
			depth--
			if depth < 0 {
				return Reject
			}
			scalars = scalars[:depth]
		case xml.Directive:
			return Unsupported // includes every DOCTYPE, without expansion
		case xml.Comment, xml.ProcInst:
			// The tree parser's MaxNodes does not charge these node kinds.
			// Bound them before building a tree from untrusted bytes.
			nodes++
		}
		if nodes > maxNodes {
			return ResourceLimit
		}
	}
	if depth != 0 || elements == 0 {
		return Reject
	}
	return Pass
}
