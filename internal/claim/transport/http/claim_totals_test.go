package claimhttp

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/claim/application"
)

func decidedLine(name *string, currency, approved, payer, member string) application.LineView {
	return application.LineView{
		Line: application.LineRecord{ID: uuid.New(), ServiceName: name, CurrencyCode: currency, LineAmount: approved},
		Decision: &application.DecisionRecord{
			Decision: "APPROVE", ApprovedAmount: approved, PayerAmount: payer, MemberAmount: member,
		},
	}
}

// wireKeys renders a claim the way the handler does and returns its top-level JSON object, so
// the assertions below are about what a client receives and not about Go pointers.
func wireKeys(t *testing.T, view application.ClaimView) map[string]any {
	t.Helper()
	raw, err := json.Marshal(claimView(view))
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	return body
}

var totalKeys = []string{
	"lineTotal", "adjustmentTotal", "approvedTotal", "payerTotal", "memberTotal", "currencyCode",
}

func TestAFullyDecidedClaimCarriesItsTotals(t *testing.T) {
	name := "Fizyoterapi seansı"
	view := application.ClaimView{Claim: application.ClaimRecord{ID: uuid.New()}, Lines: []application.LineView{
		decidedLine(&name, "TRY", "1000.50", "800.40", "200.10"),
		decidedLine(nil, "TRY", "999.505", "999.505", "0"),
	}}
	body := wireKeys(t, view)
	// Nobody adjusted it: the adjustment total is a stated zero and the approved total is the
	// line total.
	want := map[string]string{
		"lineTotal": "2000.005", "adjustmentTotal": "0",
		"approvedTotal": "2000.005", "payerTotal": "1799.905", "memberTotal": "200.1", "currencyCode": "TRY",
	}
	for key, value := range want {
		if got, _ := body[key].(string); got != value {
			t.Fatalf("%s = %v, want %s (body %v)", key, body[key], value, body)
		}
	}
	lines, _ := body["lines"].([]any)
	if len(lines) != 2 {
		t.Fatalf("lines = %v", body["lines"])
	}
	first, _ := lines[0].(map[string]any)
	if first["serviceName"] != name {
		t.Fatalf("first line serviceName = %v, want %q", first["serviceName"], name)
	}
	second, _ := lines[1].(map[string]any)
	if _, present := second["serviceName"]; present {
		t.Fatalf("a line without a catalogue name carries serviceName %v", second["serviceName"])
	}
}

// TestAnAdjustedClaimCarriesItsNetTotals is the demo's physiotherapy claim: lines approved for
// 2 400, an icmal cut of 400 taken wholly off the payer. The claim has to say 2 000 — the
// figure its invoice states — and keep the 2 400 visible as the line total.
func TestAnAdjustedClaimCarriesItsNetTotals(t *testing.T) {
	view := application.ClaimView{Claim: application.ClaimRecord{ID: uuid.New()}, Lines: []application.LineView{
		decidedLine(nil, "TRY", "1200", "960", "240"),
		decidedLine(nil, "TRY", "1200", "960", "240"),
	}, Adjusted: application.AdjustmentSum{
		Approved: benefitdomain.MustQuantity("400"), Payer: benefitdomain.MustQuantity("400"),
		Member: benefitdomain.ZeroQuantity(),
	}}
	body := wireKeys(t, view)
	want := map[string]string{
		"lineTotal": "2400", "adjustmentTotal": "400", "approvedTotal": "2000",
		"payerTotal": "1520", "memberTotal": "480", "currencyCode": "TRY",
	}
	for key, value := range want {
		if got, _ := body[key].(string); got != value {
			t.Fatalf("%s = %v, want %s (body %v)", key, body[key], value, body)
		}
	}
}

// TestAnAdjustedClaimWithUndecidedLinesCarriesNoTotals: an adjustment does not make a partial
// claim whole. The presence rule is the lines', whatever the ledger holds.
func TestAnAdjustedClaimWithUndecidedLinesCarriesNoTotals(t *testing.T) {
	undecided := decidedLine(nil, "TRY", "100", "100", "0")
	undecided.Decision = nil
	view := application.ClaimView{Claim: application.ClaimRecord{ID: uuid.New()}, Lines: []application.LineView{
		decidedLine(nil, "TRY", "100", "80", "20"), undecided,
	}, Adjusted: application.AdjustmentSum{
		Approved: benefitdomain.MustQuantity("10"), Payer: benefitdomain.MustQuantity("10"),
	}}
	body := wireKeys(t, view)
	for _, key := range totalKeys {
		if _, present := body[key]; present {
			t.Fatalf("%s present (%v), want absent", key, body[key])
		}
	}
}

func TestAPartlyDecidedClaimCarriesNoTotals(t *testing.T) {
	undecided := decidedLine(nil, "TRY", "100", "100", "0")
	undecided.Decision = nil
	cases := map[string]application.ClaimView{
		"one line undecided": {Lines: []application.LineView{
			decidedLine(nil, "TRY", "100", "80", "20"), undecided,
		}},
		"no lines": {},
		"two currencies": {Lines: []application.LineView{
			decidedLine(nil, "TRY", "100", "80", "20"), decidedLine(nil, "EUR", "10", "10", "0"),
		}},
		"unreadable figure": {Lines: []application.LineView{decidedLine(nil, "TRY", "x", "80", "20")}},
	}
	for label, view := range cases {
		view.Claim.ID = uuid.New()
		body := wireKeys(t, view)
		for _, key := range totalKeys {
			if _, present := body[key]; present {
				t.Fatalf("%s: %s present (%v), want absent", label, key, body[key])
			}
		}
	}
}
