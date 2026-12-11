package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// ErrAuthorizationExceeded refuses a final decision that approves more of a line than the
// claim's authorization can still carry. Paying the line with nothing drawn would leave the
// member's entitlement untouched by care the payer settled.
var ErrAuthorizationExceeded = errors.New("claim: the approved quantity exceeds what the authorization still holds")

// ErrAuthorizationCurrency refuses a draw of a line's amount on a money entitlement held in
// another currency. Nothing is converted and nothing moves, as in the reimbursement path.
var ErrAuthorizationCurrency = errors.New("claim: the claim is not in the currency of the money entitlement its authorization holds")

// ErrAuthorizationNotActive refuses a claim whose authorization has expired or was cancelled.
// Such a promise was withdrawn, not spent: nothing can be drawn on it, and the provider needs a
// new authorization or an extension rather than a reviewer's exception.
var ErrAuthorizationNotActive = errors.New("claim: the claim's authorization has expired or was cancelled")

// Decision-time settlement (WP-I5-04 §3: "the authorization's consumed total moved by exactly
// the approved quantity"; WP-I7-04: "rejection consumes nothing"; v1.2 8.1 step 14).
//
// The submit draws each line's claimed quantity, because two claims must not both lean on the
// same hold while they wait for review. The final decision then makes the draw true: an
// approved line keeps exactly its approved quantity, a rejected line, a rejected claim and a
// withdrawn one keep nothing. The movements are the ledger's own — a REVERSE of the submit's
// CONSUME and a fresh CONSUME of the approved quantity — so the history stays append-only and
// balanced, and a line whose draw already equals its approval writes nothing at all.
//
// A hold counted in money is drawn by what the payer pays rather than by quantity × factor
// (the factor of a money mapping is only the estimate the authorization reserved per unit):
// the submit draws the line's payer amount when it is priced, and the estimate when it is not,
// and the final decision settles to the approved payer amount. The member's share is not
// drawn, exactly as a reimbursement draws only what is reimbursed. Holds in any other unit
// settle by quantity as before.
//
// Only an outpatient health claim bound to one authorization settles here. An inpatient stay
// keeps its own per-night allocation (and deliberately keeps nights actually used on
// rejection); a lodging claim's nights were consumed by the booking at check-out.
func settlesOnDecision(record ClaimRecord) bool {
	if record.AuthorizationID == nil || record.DomainCode != domain.DomainHealth || isInpatientStayClaim(record) {
		return false
	}
	return record.SourceType == nil || *record.SourceType == domain.SourceHealthCase
}

// settleApproved settles every line of an approved claim at its latest decision.
func (s *Service) settleApproved(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	record ClaimRecord, lines []LineRecord, decisions []DecisionRecord,
) error {
	if !settlesOnDecision(record) {
		return nil
	}
	byLine := make(map[string]DecisionRecord, len(decisions))
	for _, d := range decisions {
		byLine[d.LineID.String()] = d
	}
	return s.settleLines(ctx, tx, rc, record, lines, "CLAIM_APPROVED",
		func(line LineRecord) (quantity, amount benefitdomain.Quantity, err error) {
			d, ok := byLine[line.ID.String()]
			if !ok {
				return benefitdomain.Quantity{}, benefitdomain.Quantity{}, ErrLineUndecided
			}
			if d.Decision == domain.DecisionRejected {
				return zero(), zero(), nil
			}
			if quantity, err = quantityOf(d.ApprovedQuantity, "approvedQuantity"); err != nil {
				return benefitdomain.Quantity{}, benefitdomain.Quantity{}, err
			}
			if amount, err = quantityOf(d.PayerAmount, "payerAmount"); err != nil {
				return benefitdomain.Quantity{}, benefitdomain.Quantity{}, err
			}
			return quantity, amount, nil
		})
}

// settleNothing gives back every draw of a refused or withdrawn claim.
func (s *Service) settleNothing(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	record ClaimRecord, lines []LineRecord, reasonCode string,
) error {
	if !settlesOnDecision(record) {
		return nil
	}
	return s.settleLines(ctx, tx, rc, record, lines, reasonCode,
		func(LineRecord) (benefitdomain.Quantity, benefitdomain.Quantity, error) { return zero(), zero(), nil })
}

func (s *Service) settleLines(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	record ClaimRecord, lines []LineRecord, reasonCode string,
	target func(LineRecord) (quantity, payerAmount benefitdomain.Quantity, err error),
) error {
	for _, line := range lines {
		drawn, err := quantityOf(line.Quantity, "quantity")
		if err != nil {
			return err
		}
		want, wantAmount, err := target(line)
		if err != nil {
			return err
		}
		answer, err := s.authorizations.SettleConsumption(ctx, tx, SettleRequest{
			TenantID: rc.TenantID, ActorID: rc.Principal.ActorID,
			AuthorizationID:     *record.AuthorizationID,
			ServiceDefinitionID: line.ServiceDefinitionID,
			Key:                 consumeKey(line.ID), Drawn: drawn, Target: want,
			TargetAmount: &wantAmount, CurrencyCode: line.CurrencyCode,
			ReasonCode: reasonCode,
		})
		if err != nil {
			return err
		}
		if answer.OverConsumed {
			if answer.AmountExceeded {
				return fmt.Errorf("%w: line %d approves a payer amount of %s, the authorization still holds %s",
					ErrAuthorizationExceeded, line.LineNo, wantAmount, answer.Remaining)
			}
			return fmt.Errorf("%w: line %d approves %s, the authorization still holds %s",
				ErrAuthorizationExceeded, line.LineNo, want, answer.Remaining)
		}
	}
	return nil
}
