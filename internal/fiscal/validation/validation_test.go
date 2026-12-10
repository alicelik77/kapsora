package validation

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func sample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func withoutHint(raw []byte) []byte {
	start := bytes.Index(raw, []byte(` xsi:schemaLocation="`))
	if start < 0 {
		return raw
	}
	end := bytes.IndexByte(raw[start+len(` xsi:schemaLocation="`):], '"')
	if end < 0 {
		return raw
	}
	end += start + len(` xsi:schemaLocation="`) + 1
	return append(append([]byte(nil), raw[:start]...), raw[end:]...)
}

func TestOfficialSamplesAndPolicy(t *testing.T) {
	v, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"TemelFaturaOrnegi.xml", "TicariFaturaOrnegi.xml", "IadeFaturasiOrnegi.xml"} {
		t.Run(name, func(t *testing.T) {
			raw := sample(t, name)
			if got := v.Validate(context.Background(), raw); got.XSD != Unsupported {
				t.Fatalf("hint policy: %+v", got)
			}
			got := v.Validate(context.Background(), withoutHint(raw))
			if got.XSD != Pass {
				t.Fatalf("XSD: %+v", got)
			}
			if got.Rules != RulesUnavailable || got.Signature != SignatureNotChecked || got.SchemaManifestSHA256 != SchemaManifestSHA256 {
				t.Fatalf("trust boundary: %+v", got)
			}
		})
	}
}

func TestRejectAndResourceLimits(t *testing.T) {
	v, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	good := withoutHint(sample(t, "TemelFaturaOrnegi.xml"))
	version := []byte("<cbc:UBLVersionID>2.1</cbc:UBLVersionID>")
	customization := []byte("<cbc:CustomizationID>TR1.2</cbc:CustomizationID>")
	// Keep the original bytes when the official sample changes: each mutation
	// must really exercise the intended condition.
	if !bytes.Contains(good, version) || !bytes.Contains(good, customization) {
		t.Fatal("fixture layout changed")
	}
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"required", bytes.Replace(good, []byte("<cbc:UBLVersionID>2.1</cbc:UBLVersionID>"), nil, 1), Reject},
		{"order", bytes.Replace(bytes.Replace(good, version, nil, 1), customization, append(append([]byte(nil), customization...), version...), 1), Reject},
		{"cardinality", bytes.Replace(good, version, append(append([]byte(nil), version...), version...), 1), Reject},
		{"type", bytes.Replace(good, []byte("<cbc:IssueDate>2009-01-05</cbc:IssueDate>"), []byte("<cbc:IssueDate>bad</cbc:IssueDate>"), 1), Reject},
		{"namespace", bytes.Replace(good, []byte("urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"), []byte("urn:wrong"), 1), Reject},
		{"duplicate attribute", bytes.Replace(good, []byte("<Invoice "), []byte("<Invoice id=\"a\" id=\"b\" "), 1), Reject},
		{"doctype", append([]byte("<!DOCTYPE Invoice [<!ENTITY e 'x'>]>"), good...), Unsupported},
		{"undeclared entity", bytes.Replace(good, []byte("<cbc:InvoiceTypeCode>SATIS</cbc:InvoiceTypeCode>"), []byte("<cbc:InvoiceTypeCode>&unknown;</cbc:InvoiceTypeCode>"), 1), Reject},
		{"size", bytes.Repeat([]byte("x"), maxBytes+1), ResourceLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := v.Validate(context.Background(), tc.raw); got.XSD != tc.want {
				t.Fatalf("got %s want %s", got.XSD, tc.want)
			}
		})
	}
}

type damagedFS struct{ fs.FS }

func (d damagedFS) Open(name string) (fs.File, error) {
	if name == "schema/common/UBL-CommonBasicComponents-2.1.xsd" {
		return nil, fs.ErrNotExist
	}
	return d.FS.Open(name)
}

func TestBundleFailureClosed(t *testing.T) {
	if _, err := newFromFS(damagedFS{schemaFiles}); err == nil {
		t.Fatal("missing schema admitted")
	}
	corrupt := fstest.MapFS{}
	for _, name := range sortedSchemaNames() {
		b, err := fs.ReadFile(schemaFiles, "schema/"+name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "common/UBL-CommonBasicComponents-2.1.xsd" {
			b = append(append([]byte(nil), b...), ' ')
		}
		corrupt["schema/"+name] = &fstest.MapFile{Data: b}
	}
	if _, err := newFromFS(corrupt); err == nil {
		t.Fatal("altered schema admitted")
	}
	r := (&Validator{}).Validate(context.Background(), []byte("<Invoice/>"))
	if r.XSD != Unavailable {
		t.Fatalf("got %s", r.XSD)
	}
	resolver := &closedResolver{sources: map[string][]byte{"common/ok.xsd": []byte("ok")}}
	for _, location := range []string{"http://example.com/x.xsd", "/etc/passwd", "../../etc/passwd", "file:///etc/passwd", "missing.xsd"} {
		if _, _, err := resolver.Resolve("", location, "maindoc/invoice.xsd"); err == nil {
			t.Fatalf("resolved %s", location)
		}
	}
}

func TestDeterministicConcurrent(t *testing.T) {
	v, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	raw := withoutHint(sample(t, "TemelFaturaOrnegi.xml"))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := v.Validate(context.Background(), raw)
			if got.XSD != Pass && got.XSD != ResourceLimit {
				t.Errorf("unexpected %s", got.XSD)
			}
		}()
	}
	wg.Wait()
	first := v.Validate(context.Background(), raw)
	second := v.Validate(context.Background(), raw)
	if first != second || first.XSD != Pass {
		t.Fatalf("nondeterministic: %+v %+v", first, second)
	}
	if got := v.Validate(context.Background(), []byte(strings.Repeat("x", maxBytes+1))); got.RawSHA256 != "" {
		t.Fatal("oversize input hashed")
	}
}

func TestCanceledAndAdmission(t *testing.T) {
	v, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	raw := withoutHint(sample(t, "TemelFaturaOrnegi.xml"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := v.Validate(ctx, raw); got.XSD != ResourceLimit {
		t.Fatalf("canceled: %s", got.XSD)
	}
	v.gate <- struct{}{}
	v.gate <- struct{}{}
	if got := v.Validate(context.Background(), raw); got.XSD != ResourceLimit {
		t.Fatalf("admission: %s", got.XSD)
	}
	<-v.gate
	<-v.gate
}

func BenchmarkValidateOfficial(b *testing.B) {
	v, err := Default()
	if err != nil {
		b.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/TemelFaturaOrnegi.xml")
	if err != nil {
		b.Fatal(err)
	}
	raw = withoutHint(raw)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := v.Validate(context.Background(), raw); got.XSD != Pass {
			b.Fatalf("got %s", got.XSD)
		}
	}
}
