package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/authorization/domain"
	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/benefit/ledger"
)

// ConsumptionRecord identifies an actual movement, not an attempted over-consumption.
type ConsumptionRecord struct {
	ID       uuid.UUID
	Quantity benefitdomain.Quantity
	Reversed bool
}

// claimConsumeReason is the reason every claim line draw is posted under. It is part of the
// draw's identity: FindConsumption looks a draw up by key and this reason together.
const claimConsumeReason = "CLAIM"

// claimReversal names the ledger movements one undo writes, so a return and a final decision
// leave distinguishable, separately idempotent rows behind.
type claimReversal struct {
	reverseKey, reverseReason string
	releaseKey, releaseReason string
}

// UndoConsumption returns a submitted claim line's draw to its original hold when the
// reviewer returns the statement for correction. The immutable CONSUME remains and a
// linked REVERSE records its undo. Corrected lines consume afresh on resubmission.
// Closed/expired promises stay closed; their restored amount is released immediately.
// The caller must supply the original frozen line, within the same transaction as return.
func (s *Service) UndoConsumption(ctx context.Context, tx pgx.Tx, in ConsumeInput) error {
	if in.Key == "" || in.ReasonCode != claimConsumeReason || !in.Quantity.IsPositive() {
		return ErrConsumeNoReason
	}
	auth, err := s.repo.LockAuthorization(ctx, tx, in.TenantID, in.AuthorizationID, systemScope())
	if err != nil {
		return err
	}
	items, err := s.repo.ListAuthorizationItems(ctx, tx, in.TenantID, in.AuthorizationID, true)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.ServiceDefinitionID != in.ServiceDefinitionID || item.ReservationID == nil {
			continue
		}
		original, found, err := s.repo.FindConsumption(ctx, tx, in.TenantID, in.AuthorizationID, *item.ReservationID, in.Key, in.ReasonCode)
		if err != nil {
			return err
		}
		if !found || original.Reversed {
			return nil
		}
		return s.reverseClaimDraw(ctx, tx, in.TenantID, in.ActorID, auth, items, item, original, in.Quantity,
			claimReversal{
				reverseKey: "claim-return:" + in.Key, reverseReason: "CLAIM_RETURN",
				releaseKey: "claim-return-release:", releaseReason: "CLAIM_RETURN_CLOSED",
			})
	}
	return nil
}

// reverseClaimDraw undoes one claim line's draw: a REVERSE linked to the original CONSUME,
// the item and authorization counters restored, and — when the promise has already closed —
// everything the hold still carries released, so a terminal authorization holds nothing.
func (s *Service) reverseClaimDraw(ctx context.Context, tx pgx.Tx, tenantID, actorID uuid.UUID,
	auth AuthorizationRecord, items []AuthorizationItemRecord, item AuthorizationItemRecord,
	original ConsumptionRecord, quantity benefitdomain.Quantity, names claimReversal,
) error {
	consumed, err := benefitdomain.ParseQuantity(item.ConsumedQuantity)
	if err != nil {
		return err
	}
	if quantity.Cmp(consumed) > 0 {
		return fmt.Errorf("authorization: correction exceeds original consumption")
	}
	if _, err = s.ledger.Reverse(ctx, tx, ledger.ReverseInput{TenantID: tenantID, LedgerEntry: original.ID, Key: names.reverseKey, ReasonCode: names.reverseReason, ActorID: actorID}); err != nil {
		return err
	}
	if err = s.repo.AddAuthorizationItemConsumption(ctx, tx, tenantID, item.ID, quantity.Neg()); err != nil {
		return err
	}
	if err = s.repo.RestoreConsumption(ctx, tx, tenantID, auth.ID, quantity, s.now(), actorPtr(actorID)); err != nil {
		return err
	}

	if (!domain.Open(auth.Status) && auth.Status != domain.StatusUsed) || !auth.ValidTo.After(s.now()) {
		// Expiry may have elapsed before the scheduler ran. Release every remaining hold,
		// including the restored draw, before leaving the authorization terminal.
		for _, heldItem := range items {
			if heldItem.ReservationID == nil {
				continue
			}
			held, err := s.repo.ReservationRemaining(ctx, tx, tenantID, *heldItem.ReservationID)
			if err != nil {
				return err
			}
			if !held.IsPositive() {
				continue
			}
			_, err = s.ledger.Release(ctx, tx, ledger.MovementInput{TenantID: tenantID, ReservationID: *heldItem.ReservationID, Quantity: held, Key: names.releaseKey + original.ID.String() + ":" + heldItem.ID.String(), ReasonCode: names.releaseReason, ActorID: actorID})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// SettleConsumptionInput asks that one claim line's draw on its hold end up at the quantity
// the claim's final decision approved.
type SettleConsumptionInput struct {
	TenantID            uuid.UUID
	ActorID             uuid.UUID
	AuthorizationID     uuid.UUID
	ServiceDefinitionID uuid.UUID
	// Key is the key the line's draw was posted under at submit.
	Key string
	// Drawn is the service quantity the submit asked to draw under Key. It counts only if
	// the draw is on the ledger and has not been reversed.
	Drawn benefitdomain.Quantity
	// Target is the service quantity the final decision approved: zero for a rejected line, a
	// rejected claim and a cancelled one.
	Target benefitdomain.Quantity
	// ReasonCode is the decision's reason, written on the reversal (CLAIM_APPROVED,
	// CLAIM_REJECTED, CLAIM_CANCELLED).
	ReasonCode string
}

// SettleConsumptionResult reports what the settlement did.
type SettleConsumptionResult struct {
	// Matched is false when the authorization approved no line for this service: nothing was
	// drawn at submit and nothing is drawn now.
	Matched bool
	// Changed is true when the ledger moved.
	Changed bool
	// OverConsumed is true when the approved quantity is more than the hold can carry.
	// Nothing was written; the caller refuses the decision.
	OverConsumed bool
	// Remaining is what the hold could still carry when OverConsumed is true.
	Remaining benefitdomain.Quantity
	// Kept is true when the authorization has already closed and the approved quantity is
	// smaller than the submit's draw. A closed promise cannot take a new draw, so the
	// original draw stays rather than being given back and lost.
	Kept bool
}

// SettleConsumption makes a claim line's consumption equal what the claim's final decision
// approved, using only the movements the ledger already has: the submit's CONSUME is reversed
// and the approved quantity is consumed afresh under a key of its own. A line whose draw
// already equals the approved quantity writes nothing, so an approval that changed nothing
// leaves the ledger exactly as the submit left it.
//
// It runs in the claim's transaction. An over-consumption answers OverConsumed and the
// caller's refusal rolls back whatever this call had reversed.
func (s *Service) SettleConsumption(ctx context.Context, tx pgx.Tx, in SettleConsumptionInput) (SettleConsumptionResult, error) {
	if in.Key == "" || in.ReasonCode == "" || in.Drawn.IsNegative() || in.Target.IsNegative() {
		return SettleConsumptionResult{}, ErrConsumeNoReason
	}
	auth, err := s.repo.LockAuthorization(ctx, tx, in.TenantID, in.AuthorizationID, systemScope())
	if err != nil {
		return SettleConsumptionResult{}, err
	}
	items, err := s.repo.ListAuthorizationItems(ctx, tx, in.TenantID, in.AuthorizationID, true)
	if err != nil {
		return SettleConsumptionResult{}, err
	}
	var item *AuthorizationItemRecord
	for i := range items {
		if items[i].ServiceDefinitionID == in.ServiceDefinitionID && items[i].ReservationID != nil {
			item = &items[i]
			break
		}
	}
	if item == nil {
		return SettleConsumptionResult{Remaining: benefitdomain.ZeroQuantity()}, nil
	}
	out := SettleConsumptionResult{Matched: true, Remaining: benefitdomain.ZeroQuantity()}
	original, found, err := s.repo.FindConsumption(ctx, tx, in.TenantID, in.AuthorizationID, *item.ReservationID, in.Key, claimConsumeReason)
	if err != nil {
		return SettleConsumptionResult{}, err
	}
	drawn := benefitdomain.ZeroQuantity()
	if found && !original.Reversed {
		drawn = in.Drawn
	}
	if drawn.Cmp(in.Target) == 0 {
		return out, nil
	}

	live := (domain.Open(auth.Status) || auth.Status == domain.StatusUsed) && auth.ValidTo.After(s.now())
	if !live && in.Target.IsPositive() {
		if in.Target.Cmp(drawn) < 0 {
			// The promise has closed: giving the draw back would release it with the hold, and
			// the approved part could not be drawn again. Keep what the submit drew.
			out.Kept = true
			return out, nil
		}
		// More than was drawn, on a promise that holds nothing any more.
		out.OverConsumed = true
		return out, nil
	}

	if drawn.IsPositive() {
		if err := s.reverseClaimDraw(ctx, tx, in.TenantID, in.ActorID, auth, items, *item, original, drawn,
			claimReversal{
				reverseKey: "claim-settle:" + in.Key, reverseReason: in.ReasonCode,
				releaseKey: "claim-settle-release:", releaseReason: in.ReasonCode,
			}); err != nil {
			return SettleConsumptionResult{}, err
		}
		out.Changed = true
	}
	if !in.Target.IsPositive() {
		return out, nil
	}
	answer, err := s.Consume(ctx, tx, ConsumeInput{
		TenantID: in.TenantID, ActorID: in.ActorID, AuthorizationID: in.AuthorizationID,
		ServiceDefinitionID: in.ServiceDefinitionID, Quantity: in.Target,
		Key: in.Key + ":settled", ReasonCode: claimConsumeReason,
	})
	switch {
	case errors.Is(err, ErrAuthorizationNotActive):
		// Every unit was already drawn by something else; the hold carries nothing.
		out.OverConsumed = true
		return out, nil
	case err != nil:
		return SettleConsumptionResult{}, err
	}
	if answer.OverConsumed || !answer.Matched {
		out.OverConsumed = true
		out.Remaining = answer.Remaining
		return out, nil
	}
	out.Changed = true
	return out, nil
}
