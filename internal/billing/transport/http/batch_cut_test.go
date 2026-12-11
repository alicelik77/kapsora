package billinghttp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/celikbros/kapsora/internal/billing/application"
)

// The per-invoice cut is the server's arithmetic, and it is there only once the payer answered.
func TestBatchInvoiceCarriesItsCutOnlyOnceDecided(t *testing.T) {
	cases := []struct {
		name, decision, approved, want string
	}{
		{"cut", "CUT", "2000", "400"},
		{"approved whole", "APPROVE", "2400", "0"},
		{"returned", "RETURN", "0", "2400"},
		{"fractional", "CUT", "1999.995", "400.005"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := batchInvoiceBody(application.BatchInvoiceRecord{
				SubmittedAmount: "2400", Decision: c.decision, ApprovedAmount: c.approved,
				CurrencyCode: "TRY",
			})
			if body.CutAmount == nil || *body.CutAmount != c.want {
				t.Fatalf("cutAmount = %v, want %s", body.CutAmount, c.want)
			}
		})
	}

	undecided := batchInvoiceBody(application.BatchInvoiceRecord{
		SubmittedAmount: "2400", CurrencyCode: "TRY",
	})
	if undecided.CutAmount != nil {
		t.Fatalf("an unanswered invoice carries a cut: %s", *undecided.CutAmount)
	}
	raw, err := json.Marshal(undecided)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "cutAmount") {
		t.Fatalf("cutAmount on the wire of an unanswered invoice: %s", raw)
	}
}
