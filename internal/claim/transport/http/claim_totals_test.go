package claimhttp

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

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

var totalKeys = []string{"approvedTotal", "payerTotal", "memberTotal", "currencyCode"}

func TestAFullyDecidedClaimCarriesItsTotals(t *testing.T) {
	name := "Fizyoterapi seansı"
	view := application.ClaimView{Claim: application.ClaimRecord{ID: uuid.New()}, Lines: []application.LineView{
		decidedLine(&name, "TRY", "1000.50", "800.40", "200.10"),
		decidedLine(nil, "TRY", "999.505", "999.505", "0"),
	}}
	body := wireKeys(t, view)
	want := map[string]string{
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
