package pricing_test

import (
	"testing"

	"github.com/celikbros/kapsora/internal/pricing"
)

func quantityLine(t *testing.T, amount, available, required string) pricing.Item {
	t.Helper()
	i := line(t, fixed(t, amount), available)
	i.AccountKey = "session-account"
	i.QuantityCover = &pricing.QuantityCover{Required: m(t, required)}
	return i
}

func TestQuantityCoverDoesNotCapMoney(t *testing.T) {
	for _, method := range []pricing.Method{pricing.MethodFixed, pricing.MethodUnit, pricing.MethodPercentOfList, pricing.MethodFormula} {
		t.Run(string(method), func(t *testing.T) {
			i := quantityLine(t, "400", "20", "1")
			i.Price.Method = method
			i.Price.Percent = m(t, "50")
			i.Requested = m(t, "800")
			i.Price.FormulaKnownAmount = ptr(m(t, "400"))
			i.Price.ShareMethod = pricing.SharePercent
			i.Price.SharePercent = m(t, "20")
			i.Adjustments = []pricing.Adjustment{{Kind: pricing.AdjustmentLimit, Value: m(t, "300")}}
			got := pricing.Calculate([]pricing.Item{i}, minorUnits).Items[0]
			if got.Payer.String() != "300" || got.Member.String() != "100" || got.Outcome != pricing.OutcomeQuoted {
				t.Fatalf("quantity became a monetary cap or bypassed share/rule: %+v", got)
			}
		})
	}
}

func TestQuantityPoolDrawsUnitsNotPayerAmount(t *testing.T) {
	items := []pricing.Item{
		quantityLine(t, "400", "2", "1"),
		quantityLine(t, "800", "2", "1"),
		quantityLine(t, "100", "2", "1"),
	}
	got := pricing.Calculate(items, minorUnits)
	if got.Items[0].Payer.String() != "400" || got.Items[1].Payer.String() != "800" || got.Items[2].Payer.String() != "0" {
		t.Fatalf("wrong quantity pool: %+v", got.Items)
	}
	if got.Items[2].Outcome != pricing.OutcomeNotEligible || !has(got.Items[2].Explanations, pricing.ExplanationBalanceShort) {
		t.Fatal("quantity shortage must refuse the line and explain why")
	}
	for _, l := range got.Items {
		if l.Payer.Add(l.Member).Cmp(l.Contract) != 0 {
			t.Fatal("payer + member differs from contract")
		}
	}
}

func TestQuantityCoverBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name, available, required string
		overdraft, eligible       bool
		want                      pricing.Outcome
	}{
		{"empty", "0", "1", false, true, pricing.OutcomeNotEligible},
		{"fraction exact", "0.5", "0.5", false, true, pricing.OutcomeQuoted},
		{"fraction short", "0.499999", "0.5", false, true, pricing.OutcomeNotEligible},
		{"overdraft", "0", "1", true, true, pricing.OutcomeQuoted},
		{"inactive member", "20", "1", true, false, pricing.OutcomeNotEligible},
	} {
		t.Run(tt.name, func(t *testing.T) {
			i := quantityLine(t, "400", tt.available, tt.required)
			i.QuantityCover.AllowOverdraft = tt.overdraft
			i.Eligible = tt.eligible
			got := pricing.Calculate([]pricing.Item{i}, minorUnits).Items[0]
			if got.Outcome != tt.want {
				t.Fatalf("outcome=%s, want %s", got.Outcome, tt.want)
			}
		})
	}
}

// held puts a line's own hold on it: Held more of the account's unit, reserved for it alone.
func held(i pricing.Item, amount pricing.Money, key string) pricing.Item {
	i.Held, i.HoldKey = amount, key
	return i
}

// TestOwnHoldRaisesTheMoneyCeilingOnce: 250 unreserved and a hold of 750 for this service. The
// first line's payer 720 fits in the 1000; the second, on the same hold, is offered what is left
// of both, 280, not the whole hold again; a third on another service's hold of 100 on the same
// account sees that hold and the unreserved part the first two left, and nothing of theirs.
func TestOwnHoldRaisesTheMoneyCeilingOnce(t *testing.T) {
	first := held(line(t, fixed(t, "720"), "250"), m(t, "750"), "therapy-hold")
	first.AccountKey = "budget"
	second := held(line(t, fixed(t, "480"), "250"), m(t, "750"), "therapy-hold")
	second.LineNo, second.AccountKey = 2, "budget"
	third := held(line(t, fixed(t, "200"), "250"), m(t, "100"), "lab-hold")
	third.LineNo, third.AccountKey = 3, "budget"

	got := pricing.Calculate([]pricing.Item{first, second, third}, minorUnits)
	if got.Items[0].Payer.String() != "720" || has(got.Items[0].Explanations, pricing.ExplanationBalanceShort) {
		t.Fatalf("first line = %+v, want the whole 720 within balance and hold", got.Items[0])
	}
	if got.Items[1].Payer.String() != "280" || !has(got.Items[1].Explanations, pricing.ExplanationBalanceShort) ||
		got.Items[1].Outcome != pricing.OutcomePartial {
		t.Fatalf("second line = %+v, want 280 (30 of the hold, 250 unreserved), balance short", got.Items[1])
	}
	if got.Items[2].Payer.String() != "100" || !has(got.Items[2].Explanations, pricing.ExplanationBalanceShort) {
		t.Fatalf("third line = %+v, want only its own hold of 100: the budget is spent", got.Items[2])
	}
}

// TestOwnHoldIsDrawnBeforeTheUnreservedBalance: a line smaller than its hold leaves the
// unreserved balance whole for a line on the same account that has no hold.
func TestOwnHoldIsDrawnBeforeTheUnreservedBalance(t *testing.T) {
	first := held(line(t, fixed(t, "500"), "300"), m(t, "750"), "hold")
	first.AccountKey = "budget"
	second := line(t, fixed(t, "300"), "300")
	second.LineNo, second.AccountKey = 2, "budget"
	got := pricing.Calculate([]pricing.Item{first, second}, minorUnits)
	if got.Items[0].Payer.String() != "500" || got.Items[1].Payer.String() != "300" {
		t.Fatalf("payers %s and %s, want 500 from the hold and the unreserved 300 untouched",
			got.Items[0].Payer, got.Items[1].Payer)
	}
}

// TestOwnHoldCoversReservedSessionsOnce: no unreserved session and a hold of four. Three
// sessions fit; two more on the same hold do not, because one is left, and the line is refused
// with the balance-short explanation.
func TestOwnHoldCoversReservedSessionsOnce(t *testing.T) {
	first := held(quantityLine(t, "750", "0", "3"), m(t, "4"), "physio-hold")
	second := held(quantityLine(t, "500", "0", "2"), m(t, "4"), "physio-hold")
	second.LineNo = 2
	got := pricing.Calculate([]pricing.Item{first, second}, minorUnits)
	if got.Items[0].Outcome != pricing.OutcomeQuoted || got.Items[0].Payer.String() != "750" {
		t.Fatalf("first line = %+v, want three held sessions covered", got.Items[0])
	}
	if got.Items[1].Outcome != pricing.OutcomeNotEligible || !has(got.Items[1].Explanations, pricing.ExplanationBalanceShort) {
		t.Fatalf("second line = %+v, want the one session left refused for two", got.Items[1])
	}
	one := held(quantityLine(t, "250", "0", "1"), m(t, "4"), "physio-hold")
	if got := pricing.Calculate([]pricing.Item{first, one}, minorUnits); got.Items[1].Outcome != pricing.OutcomeQuoted {
		t.Fatalf("the last held session = %+v, want it covered", got.Items[1])
	}
}

// TestHoldWithoutAnAccountOrKeyIsIgnored: a hold counts only on a line pooled on an account and
// naming the hold; anything else prices exactly as before.
func TestHoldWithoutAnAccountOrKeyIsIgnored(t *testing.T) {
	noAccount := held(line(t, fixed(t, "500"), "300"), m(t, "750"), "hold")
	noKey := held(line(t, fixed(t, "500"), "300"), m(t, "750"), "")
	noKey.AccountKey = "budget"
	for _, i := range []pricing.Item{noAccount, noKey} {
		if got := pricing.Calculate([]pricing.Item{i}, minorUnits).Items[0]; got.Payer.String() != "300" {
			t.Fatalf("payer = %s, want the unreserved 300", got.Payer)
		}
	}
}

func TestUndecidedQuantityLineDoesNotSpendPool(t *testing.T) {
	for _, review := range []bool{true, false} {
		first := quantityLine(t, "500", "1", "1")
		if review {
			first.Adjustments = []pricing.Adjustment{{Kind: pricing.AdjustmentReview}}
		} else {
			first.Eligible = false
		}
		second := quantityLine(t, "400", "1", "1")
		got := pricing.Calculate([]pricing.Item{first, second}, minorUnits)
		if got.Items[1].Payer.String() != "400" {
			t.Fatal("unapproved line spent another line's quantity")
		}
	}
}
