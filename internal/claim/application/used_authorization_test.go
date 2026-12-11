package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
)

// A claim line that draws on an authorization another line, or another claim, has already used
// up is an over-consumption like any other: the exception quotes what the hold still had and
// nothing is written. It is not a failed submit.

// wantExceeded fails unless the claim carries AUTHORIZATION_EXCEEDED on the line, quoting detail.
func wantExceeded(t *testing.T, view application.ClaimView, lineNo int, detail string) {
	t.Helper()
	for _, exception := range view.Exceptions {
		if exception.Code == application.ReasonAuthorizationExceeded && exception.LineNo == lineNo {
			if exception.Detail != detail {
				t.Fatalf("line %d exception detail = %q, want %q", lineNo, exception.Detail, detail)
			}
			return
		}
	}
	t.Fatalf("exceptions %+v, want AUTHORIZATION_EXCEEDED on line %d", view.Exceptions, lineNo)
}

// TestLineOnAnAuthorizationUsedUpByAnEarlierLineIsAnException: a hold of two sessions and a
// claim whose first line draws both. The second line's one session finds nothing left: the
// submit succeeds, the line goes to a person quoting 0, and nothing is drawn for it.
func TestLineOnAnAuthorizationUsedUpByAnEarlierLineIsAnException(t *testing.T) {
	f := newFixture(t)
	authorization := f.authorizeSessions(t, "2")
	submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{
		f.physioLine(1, "2", physioTwoContract), f.physioLine(2, "1", physioUnitPrice),
	}, func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
	if submitted.Claim.Status != domain.StatusPendingMedical {
		t.Fatalf("status = %s, want PENDING_MEDICAL", submitted.Claim.Status)
	}
	wantExceeded(t, submitted, 2, "0")
	if got := f.consumedTotal(t, authorization); got != "2" {
		t.Fatalf("authorization consumed %s, want only line 1's 2 sessions", got)
	}
	if got := f.authorizationStatus(t, authorization); got != "USED" {
		t.Fatalf("authorization is %s, want USED", got)
	}
	if got := f.balanceOf(t, f.physioAcct); got != (balance{"4998", "0", "2"}) {
		t.Fatalf("budget = %+v, want line 1's 2 sessions consumed and nothing for line 2", got)
	}
	f.ledgerConserved(t)
}

// TestMoneyLineOnAnAuthorizationUsedUpByAnEarlierLineIsAnException: the same on a money hold of
// two sessions (500). Line 1's two sessions draw 480 and use every unit; line 2's session finds
// no unit left, so it goes to a person and draws nothing. The 20 left in the hold stays held
// for the final decision, as for any claim that waits for a person.
func TestMoneyLineOnAnAuthorizationUsedUpByAnEarlierLineIsAnException(t *testing.T) {
	f := newFixture(t)
	authorization := f.authorizeTherapy(t, "2")
	submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{
		f.therapyLine(1, "2"), f.therapyLine(2, "1"),
	}, func(in *application.NewClaimInput) { in.AuthorizationID = &authorization }))
	if submitted.Claim.Status != domain.StatusPendingMedical {
		t.Fatalf("status = %s, want PENDING_MEDICAL", submitted.Claim.Status)
	}
	wantExceeded(t, submitted, 2, "0")
	if got := f.consumedTotal(t, authorization); got != "2" {
		t.Fatalf("authorization consumed %s, want only line 1's 2 sessions", got)
	}
	if got := f.balanceOf(t, f.therapyAcct); got != (balance{"4500", "20", "480"}) {
		t.Fatalf("budget = %+v, want line 1's 480 drawn and nothing for line 2", got)
	}
	f.ledgerConserved(t)
}

// TestSecondClaimOnAUsedUpAuthorizationIsAnException: a first claim draws the whole hold and is
// approved; a second claim bound to the same authorization finds nothing left. Its submit is
// answered with the over-consumption exception, and the first claim's draw is untouched.
func TestSecondClaimOnAUsedUpAuthorizationIsAnException(t *testing.T) {
	f := newFixture(t)
	authorization := f.authorizeSessions(t, "2")
	first := f.physioClaim(t, authorization, "2", physioTwoContract)
	if first.Claim.Status != domain.StatusApproved {
		t.Fatalf("first claim status = %s, want APPROVED", first.Claim.Status)
	}
	if got := f.authorizationStatus(t, authorization); got != "USED" {
		t.Fatalf("authorization is %s, want USED", got)
	}
	second := f.physioClaim(t, authorization, "1", physioUnitPrice)
	if second.Claim.Status != domain.StatusPendingMedical {
		t.Fatalf("second claim status = %s, want PENDING_MEDICAL", second.Claim.Status)
	}
	wantExceeded(t, second, 1, "0")
	if got := f.consumedTotal(t, authorization); got != "2" {
		t.Fatalf("authorization consumed %s, want the first claim's 2 only", got)
	}
	if got := f.balanceOf(t, f.physioAcct); got != (balance{"4998", "0", "2"}) {
		t.Fatalf("budget = %+v, want the first claim's 2 sessions and nothing more", got)
	}
	f.ledgerConserved(t)
}

// TestClaimOnACancelledAuthorizationIsStillRefused pins what WP 2c's follow-up leaves alone: an
// authorization withdrawn before anything was drawn holds nothing, and a submit against it is
// refused with ErrAuthorizationNotActive, writing nothing.
func TestClaimOnACancelledAuthorizationIsStillRefused(t *testing.T) {
	f := newFixture(t)
	authorization := f.authorizeSessions(t, "2")
	draft := f.newClaim(t, []application.NewLineInput{f.physioLine(1, "1", physioUnitPrice)},
		func(in *application.NewClaimInput) { in.AuthorizationID = &authorization })
	f.cancelAuthorization(t, authorization)
	_, err := f.claims.Submit(context.Background(), f.providerRC(), draft.Claim.ID,
		draft.Claim.RowVersion, application.AccessRequest{})
	if !errors.Is(err, authorizationapp.ErrAuthorizationNotActive) {
		t.Fatalf("submit on a cancelled authorization = %v, want ErrAuthorizationNotActive", err)
	}
	// The transport answers the claim's own error with 409 CLAIM_AUTHORIZATION_NOT_ACTIVE.
	if !errors.Is(err, application.ErrAuthorizationNotActive) {
		t.Fatalf("submit on a cancelled authorization = %v, want the claim's ErrAuthorizationNotActive", err)
	}
	if got := f.balanceOf(t, f.physioAcct); got != (balance{"5000", "0", "0"}) {
		t.Fatalf("budget = %+v, want everything back and nothing drawn", got)
	}
	f.ledgerConserved(t)
}

// cancelAuthorization withdraws an authorization through its own command.
func (f *fixture) cancelAuthorization(t *testing.T, authorization uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	view, err := f.authorizations.Get(ctx, f.requestRC(), authorization)
	if err != nil {
		t.Fatalf("read authorization: %v", err)
	}
	if _, err := f.authorizations.Cancel(ctx, f.requestRC(), authorization, authorizationapp.ReasonInput{
		ReasonCode: "NOT_NEEDED", ExpectedVersion: view.Authorization.RowVersion,
	}); err != nil {
		t.Fatalf("cancel authorization: %v", err)
	}
}
