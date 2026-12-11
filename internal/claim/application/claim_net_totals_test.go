package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/claim/application"
)

// A claim's totals on every read that returns it are the figures its invoice readiness states:
// lines, the signed adjustment sum, and lines minus adjustments on the approved figure and on
// both shares. The defect this guards against was a claim page saying "approved 2 400" beside
// an invoice page saying 2 000 for the same claim after an icmal cut.

// assertViewStatesReadiness compares one claim view's totals with the readiness figures, to
// the last decimal.
func assertViewStatesReadiness(t *testing.T, label string, view application.ClaimView,
	want application.InvoiceReadiness,
) {
	t.Helper()
	got, ok := view.Totals()
	if !ok {
		t.Fatalf("%s: a fully decided claim states no totals", label)
	}
	pairs := []struct{ name, got, want string }{
		{"lineTotal", got.LineTotal, want.LineTotal},
		{"adjustmentTotal", got.AdjustmentTotal, want.AdjustmentTotal},
		{"approvedTotal", got.ApprovedTotal, want.ApprovedTotal},
		{"payerTotal", got.PayerTotal, want.PayerTotal},
		{"memberTotal", got.MemberTotal, want.MemberTotal},
		{"currencyCode", got.CurrencyCode, want.CurrencyCode},
	}
	for _, p := range pairs {
		if p.got != p.want {
			t.Errorf("%s: %s = %s, readiness says %s", label, p.name, p.got, p.want)
		}
	}
}

// pageItem finds one claim on a page.
func pageItem(t *testing.T, page application.ClaimPage, id uuid.UUID) application.ClaimView {
	t.Helper()
	for _, item := range page.Items {
		if item.Claim.ID == id {
			return item
		}
	}
	t.Fatalf("claim %s is not on the page", id)
	return application.ClaimView{}
}

func TestClaimReadsStateTheReadinessFiguresAfterAnInvoiceCut(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	cut := approvedClaim(t, f)
	untouched := f.approveConsultOnly(t)

	// Before anything is cut, both claims state a zero adjustment and an approved total that
	// is the line total.
	for _, id := range []uuid.UUID{cut.Claim.ID, untouched.Claim.ID} {
		view, err := f.claims.GetClaim(ctx, f.financialRC(), id, application.AccessRequest{})
		if err != nil {
			t.Fatalf("read claim: %v", err)
		}
		totals, ok := view.Totals()
		if !ok {
			t.Fatalf("claim %s states no totals", id)
		}
		if totals.AdjustmentTotal != "0" || totals.ApprovedTotal != totals.LineTotal {
			t.Fatalf("an unadjusted claim states adjustment %s, approved %s over lines %s",
				totals.AdjustmentTotal, totals.ApprovedTotal, totals.LineTotal)
		}
		assertViewStatesReadiness(t, "before the cut", view, readinessOf(t, f, id))
	}

	// The payer's icmal decision cuts 400 off the first claim, through the same command the
	// billing module calls inside its own transaction.
	reviewer := f.reviewer
	if err := f.h.AppTx(f.tenant, func(ctx context.Context, tx pgx.Tx) error {
		_, err := f.claims.CutAcrossClaims(ctx, tx, f.tenant, &reviewer, []application.InvoiceCut{{
			ClaimID: cut.Claim.ID, Amount: "400", ReasonCode: "TARIFF_EXCEEDED",
		}})
		return err
	}); err != nil {
		t.Fatalf("invoice cut: %v", err)
	}

	readiness := readinessOf(t, f, cut.Claim.ID)
	// 949.99 approved by the lines, 400 off the payer's 893.74: 549.99 = 493.74 + 56.25.
	if readiness.LineTotal != "949.99" || readiness.AdjustmentTotal != "400" ||
		readiness.ApprovedTotal != "549.99" || readiness.PayerTotal != "493.74" ||
		readiness.MemberTotal != "56.25" {
		t.Fatalf("readiness after the cut = %+v, want 949.99 - 400 = 549.99 (493.74 / 56.25)", readiness)
	}

	single, err := f.claims.GetClaim(ctx, f.financialRC(), cut.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatalf("read claim: %v", err)
	}
	assertViewStatesReadiness(t, "claim read", single, readiness)

	page, err := f.claims.ListClaims(ctx, f.financialRC(), application.ClaimFilter{Limit: 50},
		application.AccessRequest{})
	if err != nil {
		t.Fatalf("list claims: %v", err)
	}
	assertViewStatesReadiness(t, "claim list", pageItem(t, page, cut.Claim.ID), readiness)

	byPerson, err := f.claims.ListClaims(ctx, f.financialRC(),
		application.ClaimFilter{Limit: 50, PersonID: &f.person}, application.AccessRequest{})
	if err != nil {
		t.Fatalf("list claims by person: %v", err)
	}
	assertViewStatesReadiness(t, "claim list by person", pageItem(t, byPerson, cut.Claim.ID), readiness)

	// The other claim on the same page is netted against its own ledger, which is empty: the
	// batched read must not lend it the first claim's cut.
	other := pageItem(t, page, untouched.Claim.ID)
	totals, ok := other.Totals()
	if !ok {
		t.Fatal("the uncut claim states no totals on the list")
	}
	if totals.AdjustmentTotal != "0" || totals.ApprovedTotal != totals.LineTotal {
		t.Errorf("the uncut claim states adjustment %s, approved %s over lines %s",
			totals.AdjustmentTotal, totals.ApprovedTotal, totals.LineTotal)
	}
	assertViewStatesReadiness(t, "uncut claim on the list", other, readinessOf(t, f, untouched.Claim.ID))
}
