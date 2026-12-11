package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/platform/db"
)

// A claim drawing on a hold counted in money (WP 2b). The manual therapy budget is 5000 lira;
// an authorization reserves 250 a session (the mapping factor, an estimate); the contract
// prices a session at 300 and the payer pays 240 of it. Every figure below is read from the
// account itself.

func (f *fixture) authorizeTherapy(t *testing.T, sessions string) uuid.UUID {
	t.Helper()
	return f.authorizeService(t, f.therapy, "SESSION", sessions)
}

func (f *fixture) therapyClaim(t *testing.T, authorization uuid.UUID, quantity string) application.ClaimView {
	t.Helper()
	return submitClaim(t, f, f.newClaim(t, []application.NewLineInput{f.therapyLine(1, quantity)},
		func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
}

func (f *fixture) reviewTherapy(t *testing.T) {
	t.Helper()
	f.publishAdjudicationRule(t, "THERAPY_FINANCIAL", `serviceCode == "MANUAL_THERAPY"`, actionFinancialReview)
}

func (f *fixture) approve(t *testing.T, view application.ClaimView) (application.ClaimView, error) {
	t.Helper()
	return f.claims.Approve(context.Background(), f.financialRC(), view.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: view.Claim.RowVersion})
}

func therapyDecision(lineNo int, decision, quantity, payer, member string) application.DecisionInput {
	approved := benefitdomain.MustQuantity(payer).Add(benefitdomain.MustQuantity(member)).String()
	return application.DecisionInput{
		LineNo: lineNo, Decision: decision, ApprovedQuantity: quantity, ApprovedAmount: approved,
		PayerAmount: payer, MemberAmount: member, ReasonCode: "SESSIONS_REVIEWED",
	}
}

func (f *fixture) authorizationStatus(t *testing.T, authorization uuid.UUID) string {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var status string
	if err := f.h.Admin.QueryRow(ctx, `SELECT status FROM service.authorization WHERE id = $1`,
		authorization).Scan(&status); err != nil {
		t.Fatalf("read authorization status: %v", err)
	}
	return status
}

// TestMoneyHoldDrawsThePayerAmountAndSettlesToTheApprovedOne: three sessions on a four-session
// hold of 1000 draw the payer's 720, not 3 × 250; a reviewer who cuts the payer amount to 600
// leaves exactly 600 consumed and everything else back in the budget. The same settlement
// delivered again moves nothing.
func TestMoneyHoldDrawsThePayerAmountAndSettlesToTheApprovedOne(t *testing.T) {
	f := newFixture(t)
	f.reviewTherapy(t)
	authorization := f.authorizeTherapy(t, "4")
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4000", "1000", "0"}) {
		t.Fatalf("the hold = %+v, want 4 × 250 reserved", got)
	}
	submitted := f.therapyClaim(t, authorization, "3")
	if submitted.Claim.Status != domain.StatusPendingFinancial {
		t.Fatalf("status = %s, want PENDING_FINANCIAL", submitted.Claim.Status)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4000", "280", "720"}) {
		t.Fatalf("after submit = %+v, want the payer's 720 consumed and 280 still held", got)
	}
	if got := f.consumedTotal(t, authorization); got != "3" {
		t.Fatalf("authorization consumed %s, want 3 sessions", got)
	}

	decided := f.decide(t, submitted, false, therapyDecision(1, domain.DecisionCut, "3", "600", "150"))
	approved, err := f.approve(t, decided)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4400", "0", "600"}) {
		t.Fatalf("after approval = %+v, want the approved 600 consumed and nothing held", got)
	}
	if got := f.consumedTotal(t, authorization); got != "3" {
		t.Fatalf("authorization consumed %s, want 3 sessions", got)
	}
	if got := f.settlementMovements(t); got != 2 {
		t.Fatalf("settlement wrote %d movements, want a REVERSE and a CONSUME", got)
	}

	// The same final decision, delivered again to the hold, finds its own draw.
	line := lineByNo(t, approved, 1)
	ctx, cancel := f.h.Ctx()
	defer cancel()
	payer := benefitdomain.MustQuantity("600")
	if err := db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: f.tenant},
		func(ctx context.Context, tx pgx.Tx) error {
			answer, err := f.authorizations.SettleConsumption(ctx, tx, authorizationapp.SettleConsumptionInput{
				TenantID: f.tenant, ActorID: f.reviewer, AuthorizationID: authorization,
				ServiceDefinitionID: f.therapy, Key: "claim-line:" + line.Line.ID.String(),
				Drawn: benefitdomain.MustQuantity("3"), Target: benefitdomain.MustQuantity("3"),
				TargetAmount: &payer, CurrencyCode: "TRY", ReasonCode: "CLAIM_APPROVED",
			})
			if err != nil {
				return err
			}
			if answer.Changed || answer.OverConsumed {
				t.Errorf("a repeated settlement answered %+v, want nothing changed", answer)
			}
			return nil
		}); err != nil {
		t.Fatalf("settle again: %v", err)
	}
	if _, err := f.approve(t, approved); err == nil {
		t.Fatal("approving an approved claim again succeeded")
	}
	if got := f.settlementMovements(t); got != 2 {
		t.Fatalf("a repeated decision wrote movements: %d, want still 2", got)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4400", "0", "600"}) {
		t.Fatalf("a repeated decision moved the budget: %+v", got)
	}
	f.ledgerConserved(t)
}

// TestMoneyHoldRejectAndCancelGiveTheWholeAmountBack: a refused claim and a withdrawn one
// consume nothing from the budget and leave nothing reserved for themselves.
func TestMoneyHoldRejectAndCancelGiveTheWholeAmountBack(t *testing.T) {
	for _, terminal := range []string{domain.StatusRejected, domain.StatusCancelled} {
		t.Run(terminal, func(t *testing.T) {
			f := newFixture(t)
			f.reviewTherapy(t)
			authorization := f.authorizeTherapy(t, "4")
			submitted := f.therapyClaim(t, authorization, "3")
			if got := f.balanceOf(t, f.therapyAcct); got.consumed != "720" {
				t.Fatalf("submit consumed %s, want 720", got.consumed)
			}
			var err error
			if terminal == domain.StatusRejected {
				_, err = f.claims.Reject(context.Background(), f.financialRC(), submitted.Claim.ID,
					application.ReasonInput{ReasonCode: "NOT_PAYABLE", ExpectedVersion: submitted.Claim.RowVersion})
			} else {
				_, err = f.claims.Cancel(context.Background(), f.providerRC(), submitted.Claim.ID,
					application.ReasonInput{ReasonCode: "PROVIDER_WITHDREW", ExpectedVersion: submitted.Claim.RowVersion})
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := f.balanceOf(t, f.therapyAcct); got != (balance{"5000", "0", "0"}) {
				t.Fatalf("budget after %s = %+v, want the whole 5000 back", terminal, got)
			}
			if got := f.consumedTotal(t, authorization); got != "0" {
				t.Fatalf("authorization consumed %s after %s, want 0", got, terminal)
			}
			f.ledgerConserved(t)
		})
	}
}

// TestMoneyHoldApprovalAboveTheHoldIsRefused: a reviewer who approves a payer amount of 520 on
// a hold of 500 is refused with nothing written; approving what the hold carries settles.
func TestMoneyHoldApprovalAboveTheHoldIsRefused(t *testing.T) {
	f := newFixture(t)
	f.reviewTherapy(t)
	authorization := f.authorizeTherapy(t, "2")
	submitted := f.therapyClaim(t, authorization, "2")
	before := balance{"4500", "20", "480"}
	if got := f.balanceOf(t, f.therapyAcct); got != before {
		t.Fatalf("after submit = %+v, want %+v", got, before)
	}
	whole := f.decide(t, submitted, false, therapyDecision(1, domain.DecisionApproved, "2", "520", "0"))
	_, err := f.approve(t, whole)
	if !errors.Is(err, application.ErrAuthorizationExceeded) {
		t.Fatalf("approving 520 on a hold of 500 = %v, want ErrAuthorizationExceeded", err)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != before {
		t.Fatalf("a refused approval moved the budget: %+v, want %+v", got, before)
	}
	if got := f.settlementMovements(t); got != 0 {
		t.Fatalf("a refused approval wrote %d settlement movements", got)
	}
	if got := f.consumedTotal(t, authorization); got != "2" {
		t.Fatalf("a refused approval changed the authorization: consumed %s", got)
	}
	cut := f.decide(t, whole, false, therapyDecision(1, domain.DecisionCut, "2", "500", "100"))
	if _, err := f.approve(t, cut); err != nil {
		t.Fatalf("approve what the hold carries: %v", err)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4500", "0", "500"}) {
		t.Fatalf("after approval = %+v, want the whole hold of 500 consumed", got)
	}
	f.ledgerConserved(t)
}

// TestMoneyHoldWithEverySessionDrawnGivesTheRestBack: four sessions on a four-session hold
// draw 960 of the 1000 reserved. Nothing can draw on the 40 left, so it goes back to the
// budget: at once when the pipeline decided the claim, at the final decision when a person did.
func TestMoneyHoldWithEverySessionDrawnGivesTheRestBack(t *testing.T) {
	t.Run("decided at submit", func(t *testing.T) {
		f := newFixture(t)
		authorization := f.authorizeTherapy(t, "4")
		submitted := f.therapyClaim(t, authorization, "4")
		if submitted.Claim.Status != domain.StatusApproved {
			t.Fatalf("status = %s, want APPROVED", submitted.Claim.Status)
		}
		if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4040", "0", "960"}) {
			t.Fatalf("budget = %+v, want 960 consumed and the 40 left over back", got)
		}
		if got := f.consumedTotal(t, authorization); got != "4" {
			t.Fatalf("authorization consumed %s, want 4", got)
		}
		if got := f.authorizationStatus(t, authorization); got != "USED" {
			t.Fatalf("authorization is %s, want USED", got)
		}
		f.ledgerConserved(t)
	})
	t.Run("decided by a reviewer", func(t *testing.T) {
		f := newFixture(t)
		f.reviewTherapy(t)
		authorization := f.authorizeTherapy(t, "4")
		submitted := f.therapyClaim(t, authorization, "4")
		if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4000", "40", "960"}) {
			t.Fatalf("while waiting = %+v, want the 40 still held for the decision", got)
		}
		decided := f.decide(t, submitted, false, therapyDecision(1, domain.DecisionApproved, "4", "960", "240"))
		if _, err := f.approve(t, decided); err != nil {
			t.Fatalf("approve: %v", err)
		}
		if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4040", "0", "960"}) {
			t.Fatalf("after approval = %+v, want 960 consumed and nothing held", got)
		}
		if got := f.settlementMovements(t); got != 0 {
			t.Fatalf("an approval equal to the draw wrote %d settlement movements", got)
		}
		f.ledgerConserved(t)
	})
}

// TestUnpricedLineOnAMoneyHoldDrawsTheEstimate: a line the ladder cannot price has no payer
// amount at submit, so it draws the authorization's own estimate, 1 × 150; the financial
// reviewer's payer amount of 120 is what stays consumed.
func TestUnpricedLineOnAMoneyHoldDrawsTheEstimate(t *testing.T) {
	f := newFixture(t)
	authorization := f.authorizeService(t, f.lab, "COUNT", "1")
	submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{f.labLine(1)},
		func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
	if submitted.Claim.Status != domain.StatusPendingFinancial {
		t.Fatalf("status = %s, want PENDING_FINANCIAL for the unpriced line", submitted.Claim.Status)
	}
	if got := f.balanceOf(t, f.labAcct); got != (balance{"4850", "0", "150"}) {
		t.Fatalf("after submit = %+v, want the estimate of 150 drawn", got)
	}
	decided := f.decide(t, submitted, false, application.DecisionInput{
		LineNo: 1, Decision: domain.DecisionApproved, ApprovedQuantity: "1", ApprovedAmount: "120",
		PayerAmount: "120", MemberAmount: "0", ReasonCode: "PRICED_BY_REVIEWER",
	})
	if _, err := f.approve(t, decided); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got := f.balanceOf(t, f.labAcct); got != (balance{"4880", "0", "120"}) {
		t.Fatalf("after approval = %+v, want the approved 120 consumed", got)
	}
	f.ledgerConserved(t)
}

// TestMoneyDrawInAnotherCurrencyIsRefused: nothing is converted and nothing is drawn when the
// amount is not in the budget's currency, as in the reimbursement path.
func TestMoneyDrawInAnotherCurrencyIsRefused(t *testing.T) {
	f := newFixture(t)
	authorization := f.authorizeTherapy(t, "2")
	ctx, cancel := f.h.Ctx()
	defer cancel()
	amount := benefitdomain.MustQuantity("240")
	err := db.WithTenantTx(ctx, f.h.App, db.TenantContext{TenantID: f.tenant},
		func(ctx context.Context, tx pgx.Tx) error {
			_, err := f.authorizations.Consume(ctx, tx, authorizationapp.ConsumeInput{
				TenantID: f.tenant, ActorID: f.actor, AuthorizationID: authorization,
				ServiceDefinitionID: f.therapy, Quantity: benefitdomain.MustQuantity("1"),
				Amount: &amount, CurrencyCode: "EUR", Key: "currency-test", ReasonCode: "CLAIM",
			})
			return err
		})
	if !errors.Is(err, authorizationapp.ErrAmountCurrency) {
		t.Fatalf("a EUR draw on a TRY budget = %v, want ErrAmountCurrency", err)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4500", "500", "0"}) {
		t.Fatalf("a refused draw moved the budget: %+v", got)
	}
}

// TestMoneyHoldReturnPutsTheDrawnAmountBackOnTheHold: a statement returned for correction gives
// its payer amount back to the hold it was drawn from, not to the open budget and not as
// quantity × factor, so the corrected statement finds the whole reservation again.
func TestMoneyHoldReturnPutsTheDrawnAmountBackOnTheHold(t *testing.T) {
	f := newFixture(t)
	f.reviewTherapy(t)
	authorization := f.authorizeTherapy(t, "4")
	submitted := f.therapyClaim(t, authorization, "3")
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4000", "280", "720"}) {
		t.Fatalf("after submit = %+v, want the payer's 720 consumed and 280 still held", got)
	}
	if _, err := f.claims.Return(context.Background(), f.financialRC(), submitted.Claim.ID,
		application.ReasonInput{ReasonCode: "AMOUNT_CORRECTION", ExpectedVersion: submitted.Claim.RowVersion}); err != nil {
		t.Fatalf("return: %v", err)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4000", "1000", "0"}) {
		t.Fatalf("after return = %+v, want the whole 1000 held again and nothing consumed", got)
	}
	if got := f.consumedTotal(t, authorization); got != "0" {
		t.Fatalf("authorization consumed %s after return, want 0", got)
	}
	f.ledgerConserved(t)
}
