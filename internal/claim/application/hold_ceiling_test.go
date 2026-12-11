package application_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/benefit/ledger"
	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/platform/db"
)

// A claim bound to an authorization is priced against the member's unreserved balance plus
// what that authorization still holds for the line's service on the same account (WP 2c).
// Every case below runs on a budget that is nearly used up, so the hold is most of what the
// member has: without it the claim would be priced as though the money set aside for it were
// somebody else's.

// frozenLine is one priced line as the submit froze it in the version snapshot.
type frozenLine struct {
	LineNo       int      `json:"lineNo"`
	Outcome      string   `json:"outcome"`
	Contract     string   `json:"contractAmount"`
	Covered      string   `json:"coveredAmount"`
	Payer        string   `json:"payerAmount"`
	Member       string   `json:"memberAmount"`
	Explanations []string `json:"explanations"`
}

// frozenPricing reads the pricing the submit froze for one version of a claim.
func (f *fixture) frozenPricing(t *testing.T, claimID uuid.UUID, versionNo int) map[int]frozenLine {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var raw []byte
	if err := f.h.Admin.QueryRow(ctx, `
		SELECT snapshot::text FROM claim.claim_version
		 WHERE tenant_id = $1 AND claim_id = $2 AND version_no = $3`,
		f.tenant, claimID, versionNo).Scan(&raw); err != nil {
		t.Fatalf("read frozen snapshot: %v", err)
	}
	var doc struct {
		Pricing []frozenLine `json:"pricing"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode frozen snapshot: %v", err)
	}
	out := make(map[int]frozenLine, len(doc.Pricing))
	for _, line := range doc.Pricing {
		out[line.LineNo] = line
	}
	return out
}

// wantPriced fails unless the frozen line carries exactly these figures, and names the
// explanations it must and must not carry.
func wantPriced(t *testing.T, got frozenLine, outcome, contract, payer, member string,
	with []string, without []string,
) {
	t.Helper()
	norm := func(raw string) string { return benefitdomain.MustQuantity(raw).String() }
	if got.Outcome != outcome || norm(got.Contract) != norm(contract) ||
		norm(got.Payer) != norm(payer) || norm(got.Member) != norm(member) {
		t.Fatalf("line %d priced %+v, want outcome %s, contract %s, payer %s, member %s",
			got.LineNo, got, outcome, contract, payer, member)
	}
	for _, code := range with {
		if !slices.Contains(got.Explanations, code) {
			t.Fatalf("line %d explanations %v, want %s", got.LineNo, got.Explanations, code)
		}
	}
	for _, code := range without {
		if slices.Contains(got.Explanations, code) {
			t.Fatalf("line %d explanations %v, want no %s", got.LineNo, got.Explanations, code)
		}
	}
}

// spendBudget takes an amount off an account's grant through the ledger's own correction
// movement, the way a budget is found nearly used up: what is left is all there is, and the
// ledger stays conserved.
func (f *fixture) spendBudget(t *testing.T, account uuid.UUID, amount, key string) {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	entitlements := ledger.NewLedger(func() time.Time { return fixtureNow })
	if err := db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: f.tenant},
		func(ctx context.Context, tx pgx.Tx) error {
			_, err := entitlements.Adjust(ctx, tx, ledger.AdjustInput{
				TenantID: f.tenant, AccountID: account,
				Delta: benefitdomain.MustQuantity(amount).Neg(), Key: "spent:" + key,
				ReasonCode: "BUDGET_SPENT", ActorID: f.actor,
			})
			return err
		}); err != nil {
		t.Fatalf("spend budget: %v", err)
	}
}

const (
	explanationBalanceShort = "BALANCE_INSUFFICIENT"
	explanationNotEligible  = "NOT_ELIGIBLE"
)

// TestClaimOnAMoneyHoldIsPricedAgainstWhatItsAuthorizationHolds: a 1000 lira budget, 750 of it
// held by the authorization for three sessions, 250 unreserved. The three-session claim is
// priced at the full payer amount of 720 rather than as a budget of 250; it draws 720 from the
// hold, and the approval leaves exactly 720 consumed with the 30 left over back in the budget.
// A return and a resubmission price it the same way again.
func TestClaimOnAMoneyHoldIsPricedAgainstWhatItsAuthorizationHolds(t *testing.T) {
	f := newFixture(t)
	f.reviewTherapy(t)
	f.spendBudget(t, f.therapyAcct, "4000", "therapy")
	authorization := f.authorizeTherapy(t, "3")
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"250", "750", "0"}) {
		t.Fatalf("before the claim = %+v, want 750 held and 250 unreserved", got)
	}

	submitted := f.therapyClaim(t, authorization, "3")
	wantPriced(t, f.frozenPricing(t, submitted.Claim.ID, 1)[1], "QUOTED", "900", "720", "180",
		nil, []string{explanationBalanceShort, explanationNotEligible})
	if submitted.Claim.Status != domain.StatusPendingFinancial {
		t.Fatalf("status = %s, want PENDING_FINANCIAL", submitted.Claim.Status)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"250", "30", "720"}) {
		t.Fatalf("after submit = %+v, want the payer's 720 drawn from the hold", got)
	}

	// A statement returned for correction gives the 720 back to the hold, and the resubmitted
	// statement is priced against it again.
	returned, err := f.claims.Return(context.Background(), f.financialRC(), submitted.Claim.ID,
		application.ReasonInput{ReasonCode: "AMOUNT_CORRECTION", ExpectedVersion: submitted.Claim.RowVersion})
	if err != nil {
		t.Fatalf("return: %v", err)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"250", "750", "0"}) {
		t.Fatalf("after return = %+v, want the whole 750 held again", got)
	}
	again := submitClaim(t, f, returned)
	wantPriced(t, f.frozenPricing(t, again.Claim.ID, 2)[1], "QUOTED", "900", "720", "180",
		nil, []string{explanationBalanceShort, explanationNotEligible})
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"250", "30", "720"}) {
		t.Fatalf("after resubmission = %+v, want the payer's 720 drawn from the hold", got)
	}

	decided := f.decide(t, again, false, therapyDecision(1, domain.DecisionApproved, "3", "720", "180"))
	if _, err := f.approve(t, decided); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"280", "0", "720"}) {
		t.Fatalf("after approval = %+v, want 720 consumed and the 30 left in the hold back", got)
	}
	if got := f.consumedTotal(t, authorization); got != "3" {
		t.Fatalf("authorization consumed %s, want 3 sessions", got)
	}
	f.ledgerConserved(t)
}

// TestMoneyHoldIsCountedOnceAcrossTheLinesOfAClaim: a 1250 lira budget, 1000 of it held by
// the authorization for four sessions, 250 unreserved, and a claim with two three-session lines
// on the held service. The first line's 720 fits; the second is capped at what is left of both,
// 280 of the hold and the 250 — 530, with the balance-short explanation — rather than being
// offered the whole hold a second time (which would have paid its 720 in full).
func TestMoneyHoldIsCountedOnceAcrossTheLinesOfAClaim(t *testing.T) {
	f := newFixture(t)
	f.reviewTherapy(t)
	f.spendBudget(t, f.therapyAcct, "3750", "therapy")
	authorization := f.authorizeTherapy(t, "4")
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"250", "1000", "0"}) {
		t.Fatalf("before the claim = %+v, want 1000 held and 250 unreserved", got)
	}

	submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{
		f.therapyLine(1, "3"), f.therapyLine(2, "3"),
	}, func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
	priced := f.frozenPricing(t, submitted.Claim.ID, 1)
	wantPriced(t, priced[1], "QUOTED", "900", "720", "180",
		nil, []string{explanationBalanceShort, explanationNotEligible})
	wantPriced(t, priced[2], "PARTIAL", "900", "530", "370",
		[]string{explanationBalanceShort}, []string{explanationNotEligible})
	if norm := benefitdomain.MustQuantity(priced[2].Covered).String(); norm != "720" {
		t.Fatalf("line 2 covered %s, want 720 before the balance cap", priced[2].Covered)
	}
	// The second line's three sessions are more than the hold has left once the first drew
	// its three: that is the existing over-consumption exception, and nothing moved for it.
	exception, ok := exceptionByCode(submitted, application.ReasonAuthorizationExceeded)
	if !ok || exception.LineNo != 2 || exception.Detail != "1" {
		t.Fatalf("exceptions %+v, want AUTHORIZATION_EXCEEDED on line 2 quoting 1 session left",
			submitted.Exceptions)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"250", "280", "720"}) {
		t.Fatalf("after submit = %+v, want only line 1's 720 drawn", got)
	}
	f.ledgerConserved(t)
}

// TestClaimForSessionsItsAuthorizationReservedIsCovered: a session entitlement with four
// sessions left, all four held by the authorization, so the member has no unreserved session.
// The claim for those four sessions is eligible and priced at the contract's 1000; a claim whose
// two lines ask for five sessions against the same hold of four gets the hold once.
func TestClaimForSessionsItsAuthorizationReservedIsCovered(t *testing.T) {
	t.Run("one line", func(t *testing.T) {
		f := newFixture(t)
		f.spendBudget(t, f.physioAcct, "4996", "physio")
		authorization := f.authorizeSessions(t, "4")
		if got := f.balanceOf(t, f.physioAcct); got != (balance{"0", "4", "0"}) {
			t.Fatalf("before the claim = %+v, want every session held", got)
		}
		submitted := f.physioClaim(t, authorization, "4", "1000")
		wantPriced(t, f.frozenPricing(t, submitted.Claim.ID, 1)[1], "QUOTED", "1000", "1000", "0",
			nil, []string{explanationBalanceShort, explanationNotEligible})
		if submitted.Claim.Status != domain.StatusApproved {
			t.Fatalf("status = %s, want APPROVED", submitted.Claim.Status)
		}
		line := lineByNo(t, submitted, 1)
		if line.Decision == nil || benefitdomain.MustQuantity(line.Decision.PayerAmount).String() != "1000" {
			t.Fatalf("decision = %+v, want the payer paying 1000", line.Decision)
		}
		if got := f.balanceOf(t, f.physioAcct); got != (balance{"0", "0", "4"}) {
			t.Fatalf("after submit = %+v, want the four held sessions consumed", got)
		}
		f.ledgerConserved(t)
	})
	t.Run("two lines", func(t *testing.T) {
		f := newFixture(t)
		f.publishAdjudicationRule(t, "PHYSIO_FINANCIAL", `serviceCode == "PHYSIO_SESSION"`, actionFinancialReview)
		f.spendBudget(t, f.physioAcct, "4996", "physio")
		authorization := f.authorizeSessions(t, "4")
		submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{
			f.physioLine(1, "3", "750"), f.physioLine(2, "2", physioTwoContract),
		}, func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
		priced := f.frozenPricing(t, submitted.Claim.ID, 1)
		wantPriced(t, priced[1], "QUOTED", "750", "750", "0",
			nil, []string{explanationBalanceShort, explanationNotEligible})
		wantPriced(t, priced[2], "NOT_ELIGIBLE", "500", "0", "500",
			[]string{explanationBalanceShort, explanationNotEligible}, nil)
		if got := f.balanceOf(t, f.physioAcct); got != (balance{"0", "1", "3"}) {
			t.Fatalf("after submit = %+v, want line 1's three sessions drawn", got)
		}
		f.ledgerConserved(t)
	})
}

// TestClaimWithoutAuthorizationIsCappedAtTheUnreservedBalance pins the behaviour WP 2c leaves
// alone: on the same tight budget, with the same hold standing for somebody else's promise, a
// claim bound to no authorization is priced against the 250 nobody reserved. Its first session
// is paid 240 and its second is capped at the 10 left.
func TestClaimWithoutAuthorizationIsCappedAtTheUnreservedBalance(t *testing.T) {
	f := newFixture(t)
	f.reviewTherapy(t)
	f.spendBudget(t, f.therapyAcct, "4000", "therapy")
	f.authorizeTherapy(t, "3")

	submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{
		f.therapyLine(1, "1"), f.therapyLine(2, "1"),
	}, nil))
	priced := f.frozenPricing(t, submitted.Claim.ID, 1)
	wantPriced(t, priced[1], "QUOTED", "300", "240", "60",
		nil, []string{explanationBalanceShort, explanationNotEligible})
	wantPriced(t, priced[2], "PARTIAL", "300", "10", "290",
		[]string{explanationBalanceShort}, []string{explanationNotEligible})
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"250", "750", "0"}) {
		t.Fatalf("after submit = %+v, want the hold and the budget untouched", got)
	}

	// A claim for the three held sessions with no authorization is, as before, more than the
	// unreserved 250 can cover at the authorization's estimate of 750: not eligible.
	alone := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{f.therapyLine(1, "3")}, nil))
	wantPriced(t, f.frozenPricing(t, alone.Claim.ID, 1)[1], "NOT_ELIGIBLE", "900", "0", "900",
		[]string{explanationNotEligible}, nil)
	f.ledgerConserved(t)
}
