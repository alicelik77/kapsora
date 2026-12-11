package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
)

// Decision-time settlement of an outpatient claim's draw on its authorization (WP-I5-04 §3:
// "the authorization's consumed total moved by exactly the approved quantity"; WP-I7-04:
// "rejection consumes nothing"). The physiotherapy balance is 5000 units; every figure below
// is read from the account itself, not from the claim.

type balance struct{ available, reserved, consumed string }

func (f *fixture) balanceOf(t *testing.T, account uuid.UUID) balance {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var out balance
	if err := f.h.Admin.QueryRow(ctx, `
		SELECT trim_scale(available_quantity)::text, trim_scale(reserved_quantity)::text,
		       trim_scale(consumed_quantity)::text
		  FROM benefit.entitlement_account WHERE id = $1`, account).
		Scan(&out.available, &out.reserved, &out.consumed); err != nil {
		t.Fatalf("read account: %v", err)
	}
	return out
}

// settlementMovements counts the ledger rows a decision-time settlement wrote.
func (f *fixture) settlementMovements(t *testing.T) int {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var n int
	if err := f.h.Admin.QueryRow(ctx, `
		SELECT count(*) FROM benefit.entitlement_ledger
		 WHERE tenant_id = $1 AND (idempotency_key LIKE 'claim-settle%' OR idempotency_key LIKE '%:settled')`,
		f.tenant).Scan(&n); err != nil {
		t.Fatalf("count settlement movements: %v", err)
	}
	return n
}

func (f *fixture) physioClaim(t *testing.T, authorization uuid.UUID, quantity, amount string) application.ClaimView {
	t.Helper()
	return submitClaim(t, f, f.newClaim(t, []application.NewLineInput{f.physioLine(1, quantity, amount)},
		func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
}

func (f *fixture) decide(t *testing.T, view application.ClaimView, medical bool,
	decisions ...application.DecisionInput,
) application.ClaimView {
	t.Helper()
	rc, access := f.financialRC(), application.AccessRequest{}
	if medical {
		rc, access = f.medicalRC(), application.AccessRequest{PurposeCode: "MEDICAL_REVIEW", ReasonText: "inceleme"}
	}
	out, err := f.claims.DecideLines(context.Background(), rc, view.Claim.ID, application.DecideInput{
		Decisions: decisions, ExpectedVersion: view.Claim.RowVersion,
	}, access)
	if err != nil {
		t.Fatalf("decide lines: %v", err)
	}
	return out
}

func physioDecision(lineNo int, decision, quantity, amount string) application.DecisionInput {
	return application.DecisionInput{
		LineNo: lineNo, Decision: decision, ApprovedQuantity: quantity, ApprovedAmount: amount,
		PayerAmount: amount, MemberAmount: "0", ReasonCode: "SESSIONS_REVIEWED",
	}
}

// TestApprovedCutSettlesTheDrawToTheApprovedQuantity: three sessions drawn at submit, two
// approved; the member keeps the third, and the unused fourth of the hold goes back.
func TestApprovedCutSettlesTheDrawToTheApprovedQuantity(t *testing.T) {
	f := newFixture(t)
	f.publishAdjudicationRule(t, "PHYSIO_FINANCIAL", `serviceCode == "PHYSIO_SESSION"`, actionFinancialReview)
	authorization := f.authorizeSessions(t, "4")
	submitted := f.physioClaim(t, authorization, "3", "750")
	if got := f.consumedTotal(t, authorization); got != "3" {
		t.Fatalf("submit drew %s, want 3", got)
	}
	decided := f.decide(t, submitted, false, physioDecision(1, domain.DecisionCut, "2", "500"))
	approved, err := f.claims.Approve(context.Background(), f.financialRC(), decided.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: decided.Claim.RowVersion})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.Claim.Status == domain.StatusRejected {
		t.Fatalf("status = %s", approved.Claim.Status)
	}
	if got := f.consumedTotal(t, authorization); got != "2" {
		t.Fatalf("consumed after a cut to two sessions = %s, want 2", got)
	}
	if got := f.balanceOf(t, f.physioAcct); got != (balance{"4998", "0", "2"}) {
		t.Fatalf("physiotherapy balance = %+v, want available 4998, reserved 0, consumed 2", got)
	}
	if got := f.settlementMovements(t); got != 2 {
		t.Fatalf("settlement wrote %d movements, want a REVERSE and a CONSUME", got)
	}
	f.ledgerConserved(t)
}

// TestApprovalThatChangesNothingWritesNoSettlementMovement: a draw that already equals the
// approved quantity is left exactly as the submit wrote it.
func TestApprovalThatChangesNothingWritesNoSettlementMovement(t *testing.T) {
	f := newFixture(t)
	f.publishAdjudicationRule(t, "PHYSIO_FINANCIAL", `serviceCode == "PHYSIO_SESSION"`, actionFinancialReview)
	authorization := f.authorizeSessions(t, "4")
	submitted := f.physioClaim(t, authorization, "2", physioTwoContract)
	decided := f.decide(t, submitted, false, physioDecision(1, domain.DecisionApproved, "2", physioTwoContract))
	if _, err := f.claims.Approve(context.Background(), f.financialRC(), decided.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: decided.Claim.RowVersion}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got := f.consumedTotal(t, authorization); got != "2" {
		t.Fatalf("consumed = %s, want 2", got)
	}
	if got := f.settlementMovements(t); got != 0 {
		t.Fatalf("an approval that changed nothing wrote %d settlement movements", got)
	}
	if got := f.balanceOf(t, f.physioAcct); got != (balance{"4998", "0", "2"}) {
		t.Fatalf("physiotherapy balance = %+v", got)
	}
	f.ledgerConserved(t)
}

// TestRejectAndCancelGiveBackEverythingTheSubmitDrew: a refused claim and a withdrawn one
// consume nothing, and nothing stays reserved for them.
func TestRejectAndCancelGiveBackEverythingTheSubmitDrew(t *testing.T) {
	for _, terminal := range []string{domain.StatusRejected, domain.StatusCancelled} {
		t.Run(terminal, func(t *testing.T) {
			f := newFixture(t)
			f.publishAdjudicationRule(t, "PHYSIO_FINANCIAL", `serviceCode == "PHYSIO_SESSION"`, actionFinancialReview)
			authorization := f.authorizeSessions(t, "4")
			submitted := f.physioClaim(t, authorization, "2", physioTwoContract)
			if got := f.consumedTotal(t, authorization); got != "2" {
				t.Fatalf("submit drew %s, want 2", got)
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
			if got := f.consumedTotal(t, authorization); got != "0" {
				t.Fatalf("consumed after %s = %s, want 0", terminal, got)
			}
			if got := f.balanceOf(t, f.physioAcct); got != (balance{"5000", "0", "0"}) {
				t.Fatalf("physiotherapy balance after %s = %+v, want the full 5000 back", terminal, got)
			}
			f.ledgerConserved(t)
		})
	}
}

// TestApprovingMoreThanTheHoldStillCarriesIsRefused: an over-consumption is an exception at
// submit and nothing is drawn; a reviewer who then approves the whole line is refused rather
// than paying three sessions with none drawn. Cutting it to what the hold carries settles.
func TestApprovingMoreThanTheHoldStillCarriesIsRefused(t *testing.T) {
	f := newFixture(t)
	authorization := f.authorizeSessions(t, "2")
	submitted := f.physioClaim(t, authorization, "3", "750")
	if _, found := exceptionByCode(submitted, application.ReasonAuthorizationExceeded); !found {
		t.Fatalf("no AUTHORIZATION_EXCEEDED exception: %+v", submitted.Exceptions)
	}
	whole := f.decide(t, submitted, true, physioDecision(1, domain.DecisionApproved, "3", "750"))
	_, err := f.claims.Approve(context.Background(), f.medicalRC(), whole.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: whole.Claim.RowVersion})
	if !errors.Is(err, application.ErrAuthorizationExceeded) {
		t.Fatalf("approving three sessions on a two-session hold = %v, want ErrAuthorizationExceeded", err)
	}
	if got := f.consumedTotal(t, authorization); got != "0" {
		t.Fatalf("a refused approval drew %s", got)
	}
	cut := f.decide(t, whole, true, physioDecision(1, domain.DecisionCut, "2", physioTwoContract))
	if _, err := f.claims.Approve(context.Background(), f.medicalRC(), cut.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: cut.Claim.RowVersion}); err != nil {
		t.Fatalf("approve the cut line: %v", err)
	}
	if got := f.consumedTotal(t, authorization); got != "2" {
		t.Fatalf("consumed = %s, want the two sessions the hold carried", got)
	}
	if got := f.balanceOf(t, f.physioAcct); got != (balance{"4998", "0", "2"}) {
		t.Fatalf("physiotherapy balance = %+v", got)
	}
	f.ledgerConserved(t)
}

// TestServiceTheAuthorizationDoesNotCoverIsReviewedAndDrawsNothing: a consultation on a claim
// bound to a physiotherapy authorization is not ignored; it goes to financial review and,
// paid or not, draws nothing from the hold or from the consultation balance.
func TestServiceTheAuthorizationDoesNotCoverIsReviewedAndDrawsNothing(t *testing.T) {
	f := newFixture(t)
	authorization := f.authorizeSessions(t, "4")
	submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{
		f.consultLine(1), f.physioLine(2, "1", physioUnitPrice),
	}, func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
	if submitted.Claim.Status != domain.StatusPendingFinancial {
		t.Fatalf("status = %s, want PENDING_FINANCIAL", submitted.Claim.Status)
	}
	exception, found := exceptionByCode(submitted, application.ReasonAuthorizationServiceNotCovered)
	if !found || exception.LineNo != 1 || exception.Stage != domain.StageFinancial {
		t.Fatalf("exception = %+v found=%v, want line 1 at FINANCIAL", exception, found)
	}
	if got := f.consumedTotal(t, authorization); got != "1" {
		t.Fatalf("consumed = %s, want only the physiotherapy session", got)
	}
	decided := f.decide(t, submitted, false, application.DecisionInput{
		LineNo: 1, Decision: domain.DecisionApproved, ApprovedQuantity: "1",
		ApprovedAmount: consultPrice, PayerAmount: consultPayer, MemberAmount: consultMember,
		ReasonCode: "PAYABLE_WITHOUT_AUTHORIZATION",
	})
	if _, err := f.claims.Approve(context.Background(), f.financialRC(), decided.Claim.ID,
		application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: decided.Claim.RowVersion}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got := f.consumedTotal(t, authorization); got != "1" {
		t.Fatalf("consumed after approval = %s, want 1", got)
	}
	if got := f.balanceOf(t, f.consultAcct); got != (balance{"5000", "0", "0"}) {
		t.Fatalf("consultation balance = %+v, want untouched", got)
	}
	f.ledgerConserved(t)
}

// TestRuleCutLineDrawsTheQuantityFinallyApproved: a line a rule cut is still paid, so it draws
// its sessions; a reviewer who later approves fewer settles the draw down to them.
func TestRuleCutLineDrawsTheQuantityFinallyApproved(t *testing.T) {
	cutRule := `[{"type":"PARTIAL_APPROVE","payload":{"amount":"400"}}]`
	t.Run("auto", func(t *testing.T) {
		f := newFixture(t)
		f.publishAdjudicationRule(t, "PHYSIO_CUT", `serviceCode == "PHYSIO_SESSION"`, cutRule)
		authorization := f.authorizeSessions(t, "4")
		submitted := f.physioClaim(t, authorization, "2", physioTwoContract)
		line := lineByNo(t, submitted, 1)
		if line.Decision == nil || line.Decision.Decision != domain.DecisionCut {
			t.Fatalf("line decision = %+v, want the rule's CUT", line.Decision)
		}
		if !domain.Decided(submitted.Claim.Status) {
			t.Fatalf("status = %s, want a claim the rules settled", submitted.Claim.Status)
		}
		if got := f.consumedTotal(t, authorization); got != "2" {
			t.Fatalf("a cut line drew %s, want its 2 sessions", got)
		}
		f.ledgerConserved(t)
	})
	t.Run("reviewed", func(t *testing.T) {
		f := newFixture(t)
		f.publishAdjudicationRule(t, "PHYSIO_CUT", `serviceCode == "PHYSIO_SESSION"`, cutRule)
		authorization := f.authorizeSessions(t, "4")
		// The consultation is not on the authorization, so the claim waits for a person and
		// the rule's cut on line 2 is not the last word.
		submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{
			f.consultLine(1), f.physioLine(2, "2", physioTwoContract),
		}, func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
		if got := f.consumedTotal(t, authorization); got != "2" {
			t.Fatalf("submit drew %s, want 2", got)
		}
		decided := f.decide(t, submitted, false,
			application.DecisionInput{
				LineNo: 1, Decision: domain.DecisionApproved, ApprovedQuantity: "1",
				ApprovedAmount: consultPrice, PayerAmount: consultPayer, MemberAmount: consultMember,
				ReasonCode: "PAYABLE_WITHOUT_AUTHORIZATION",
			},
			physioDecision(2, domain.DecisionCut, "1", physioUnitPrice))
		if _, err := f.claims.Approve(context.Background(), f.financialRC(), decided.Claim.ID,
			application.ReasonInput{ReasonCode: "COMPLETE", ExpectedVersion: decided.Claim.RowVersion}); err != nil {
			t.Fatalf("approve: %v", err)
		}
		if got := f.consumedTotal(t, authorization); got != "1" {
			t.Fatalf("consumed = %s, want the one session finally approved", got)
		}
		if got := f.balanceOf(t, f.physioAcct); got != (balance{"4999", "0", "1"}) {
			t.Fatalf("physiotherapy balance = %+v", got)
		}
		f.ledgerConserved(t)
	})
}

// TestClaimNamingNoAuthorizationDrawsNothing pins today's behaviour for a claim raised through
// the API with no authorization: it is adjudicated on its rules alone, raises no
// authorization exception and draws nothing from the member's balance. Whether such a claim
// should be refused or reviewed is an owner decision this change does not take.
func TestClaimNamingNoAuthorizationDrawsNothing(t *testing.T) {
	f := newFixture(t)
	submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{
		f.physioLine(1, "2", physioTwoContract),
	}, nil))
	if submitted.Claim.AuthorizationID != nil {
		t.Fatal("the claim names an authorization")
	}
	if submitted.Claim.Status != domain.StatusApproved {
		t.Fatalf("status = %s, want APPROVED on the rules alone", submitted.Claim.Status)
	}
	for _, exception := range submitted.Exceptions {
		if strings.HasPrefix(exception.Code, "AUTHORIZATION_") {
			t.Fatalf("unexpected authorization exception %+v", exception)
		}
	}
	if got := f.balanceOf(t, f.physioAcct); got != (balance{"5000", "0", "0"}) {
		t.Fatalf("physiotherapy balance = %+v, want untouched", got)
	}
	f.ledgerConserved(t)
}

// TestInpatientClaimsAreNotSettledOnDecision: an inpatient stay keeps its own allocation and
// its nights actually used on rejection and withdrawal, and no settlement movement is written.
func TestInpatientClaimsAreNotSettledOnDecision(t *testing.T) {
	for _, terminal := range []string{domain.StatusCancelled, domain.StatusRejected} {
		t.Run(terminal, func(t *testing.T) {
			f := newFixture(t)
			f.publishAdjudicationRule(t, "INPATIENT_TERMINAL", `serviceCode == "INPATIENT_DAY"`, actionFinancialReview)
			caseID, _, original, extension := f.inpatientStayFixture(t, 6)
			submitted := submitClaim(t, f, inpatientDraft(t, f, caseID, "6"))
			var err error
			if terminal == domain.StatusCancelled {
				_, err = f.claims.Cancel(context.Background(), f.providerRC(), submitted.Claim.ID,
					application.ReasonInput{ReasonCode: "WITHDRAWN", ExpectedVersion: submitted.Claim.RowVersion})
			} else {
				_, err = f.claims.Reject(context.Background(), f.financialRC(), submitted.Claim.ID,
					application.ReasonInput{ReasonCode: "NOT_PAYABLE", ExpectedVersion: submitted.Claim.RowVersion})
			}
			if err != nil {
				t.Fatal(err)
			}
			if f.consumedTotal(t, original) != "5" || f.consumedTotal(t, extension) != "1" {
				t.Fatal("a terminal decision changed the nights an inpatient stay used")
			}
			if got := f.settlementMovements(t); got != 0 {
				t.Fatalf("an inpatient decision wrote %d settlement movements", got)
			}
			f.ledgerConserved(t)
		})
	}
}
