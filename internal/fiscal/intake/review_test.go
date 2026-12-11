package intake

import (
	"errors"
	"strings"
	"testing"
)

// Duplicate attributes are not well-formed XML. A streaming metadata result
// must not silently pick one of two competing interpretations.
func TestReviewRejectDuplicateCriticalAttributes(t *testing.T) {
	for name, raw := range map[string]string{
		"payable currency": strings.Replace(invoiceXML, `currencyID="TRY"`, `currencyID="TRY" currencyID="USD"`, 1),
		"supplier scheme":  strings.Replace(invoiceXML, `schemeID="VKN"`, `schemeID="VKN" schemeID="TCKN"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(raw), Limits{})
			if !errors.Is(err, ErrInvalidInvoice) {
				t.Fatalf("duplicate attribute: got %v, want invalid invoice", err)
			}
		})
	}
}
