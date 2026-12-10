package validation

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func reviewBase(t *testing.T) []byte {
	t.Helper()
	return withoutHint(sample(t, "TemelFaturaOrnegi.xml"))
}

func reviewExtension(t *testing.T, replacement []byte) []byte {
	t.Helper()
	base := reviewBase(t)
	needle := []byte("<n4:auto-generated_for_wildcard/>")
	if !bytes.Contains(base, needle) {
		t.Fatal("official extension fixture changed")
	}
	return bytes.Replace(base, needle, replacement, 1)
}

func TestReviewLimitsAndAdversarialInputs(t *testing.T) {
	v, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	base := reviewBase(t)
	longText := bytes.Repeat([]byte("x"), maxScalarBytes+1)
	deep := []byte(strings.Repeat("<n4:a>", maxDepth) + strings.Repeat("</n4:a>", maxDepth))
	wide := []byte("<n4:a>" + strings.Repeat("<n4:b/>", maxElements) + "</n4:a>")
	attrs := []byte("<n4:a" + strings.Repeat(` a="x"`, maxAttributes+1) + "/>")
	wrongRoot := bytes.Replace(base, []byte("<Invoice "), []byte(`<NotInvoice xmlns:inv="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2" xsi:type="inv:InvoiceType" `), 1)
	wrongRoot = bytes.Replace(wrongRoot, []byte("</Invoice>"), []byte("</NotInvoice>"), 1)
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"depth", reviewExtension(t, deep), ResourceLimit},
		{"elements", reviewExtension(t, wide), ResourceLimit},
		{"tree nodes", reviewExtension(t, []byte("<n4:a>"+strings.Repeat("<!--x-->", maxNodes)+"</n4:a>")), ResourceLimit},
		{"processing instruction nodes", reviewExtension(t, []byte("<n4:a>"+strings.Repeat("<?a?>", maxNodes)+"</n4:a>")), ResourceLimit},
		{"segmented text tokens", reviewExtension(t, []byte("<n4:a>"+strings.Repeat("<![CDATA[x]]>", maxNodes)+"</n4:a>")), ResourceLimit},
		{"attributes", reviewExtension(t, attrs), ResourceLimit},
		{"scalar", reviewExtension(t, append(append([]byte("<n4:a>"), longText...), []byte("</n4:a>")...)), ResourceLimit},
		{"duplicate expanded attribute", reviewExtension(t, []byte(`<n4:a xmlns:z="urn:dup" xmlns:y="urn:dup" z:x="1" y:x="2"/>`)), Reject},
		{"invalid UTF8", bytes.Replace(base, []byte("GIB20090000000001"), []byte{'G', 'I', 'B', 0xff}, 1), Reject},
		{"unbound prefix", reviewExtension(t, []byte(`<unbound:a/>`)), Reject},
		{"second root", append(append([]byte(nil), base...), []byte(`<evil/>`)...), Reject},
		{"trailing text", append(append([]byte(nil), base...), []byte(`outside`)...), Reject},
		{"foreign lax content", reviewExtension(t, []byte(`<n4:a><n4:untyped bogus="1"><n4:child/></n4:untyped></n4:a>`)), Pass},
		{"known invalid lax content", reviewExtension(t, []byte(`<cbc:IssueDate>bad</cbc:IssueDate>`)), Reject},
		{"nonempty unknown root", []byte(`<Invoice xmlns="urn:unknown"/>`), Reject},
		{"wrong root with InvoiceType", wrongRoot, Reject},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := v.Validate(context.Background(), tc.raw)
			if got.XSD != tc.want {
				t.Errorf("got %s, want %s", got.XSD, tc.want)
			}
			if got.Rules != RulesUnavailable || got.Signature != SignatureNotChecked {
				t.Errorf("authority flags changed: %+v", got)
			}
		})
	}
}

func TestReviewNearMaximumInput(t *testing.T) {
	v, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	// 9,000 foreign children exercise the actual allowed element count and a
	// source close to 2 MiB. Lax wildcard content is XSD-valid by design.
	child := "<n4:b>" + strings.Repeat("x", 200) + "</n4:b>"
	raw := reviewExtension(t, []byte("<n4:a>"+strings.Repeat(child, 9000)+"</n4:a>"))
	if len(raw) > maxBytes {
		t.Fatalf("fixture exceeds source cap: %d", len(raw))
	}
	got := v.Validate(context.Background(), raw)
	if got.XSD != Pass {
		t.Fatalf("near-maximum valid lax extension (%d bytes): %s", len(raw), got.XSD)
	}
	bad := bytes.Replace(raw, []byte("<cbc:IssueDate>2009-01-05</cbc:IssueDate>"), []byte("<cbc:IssueDate>bad</cbc:IssueDate>"), 1)
	if got := v.Validate(context.Background(), bad); got.XSD != Reject {
		t.Fatalf("near-maximum invalid date (%d bytes): %s", len(bad), got.XSD)
	}
}
