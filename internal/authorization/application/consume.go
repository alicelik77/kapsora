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

// ConsumeInput is one line of somebody else's aggregate drawing on a hold, inside that
// caller's own transaction.
type ConsumeInput struct {
	TenantID uuid.UUID
	ActorID  uuid.UUID
	// AuthorizationID names the promise. It is required: a line that draws on nothing has
	// nothing to over-consume and never reaches this call.
	AuthorizationID uuid.UUID
	// ServiceDefinitionID is what the line delivered. The authorization's own line for that
	// service is the one that is drawn down; there is at most one, because an authorization
	// approves a service once.
	ServiceDefinitionID uuid.UUID
	Quantity            benefitdomain.Quantity
	// Amount is what the payer pays for the line, in CurrencyCode. When it is given and the
	// line's hold is on an entitlement counted in money, the hold is drawn by this amount
	// rather than by Quantity × factor: the factor of a money mapping is only the estimate the
	// authorization reserved per unit. Nil keeps Quantity × factor, which is also what every
	// hold that is not counted in money gets whatever is passed here. The service quantity
	// counters move by Quantity either way.
	Amount       *benefitdomain.Quantity
	CurrencyCode string
	// Key makes the movement idempotent. It is derived from the thing consuming — a claim
	// line — rather than from a clock, so a redelivered command consumes once.
	Key        string
	ReasonCode string
}

// ConsumeResult is what the hold said, whether or not anything moved.
type ConsumeResult struct {
	// Matched is false when the authorization approved no line for this service. That is
	// not an error: a claim may carry a line the preauthorization never covered, and the
	// caller decides what to do about it.
	Matched bool
	// Remaining is what the line still held *before* this call, which is the figure an
	// over-consumption exception has to quote.
	Remaining benefitdomain.Quantity
	// Consumed is what actually moved. Zero on an over-consumption, because nothing moved.
	Consumed benefitdomain.Quantity
	// AmountBased is true when the hold was drawn (or would have been) by Amount.
	AmountBased bool
	// RemainingAmount is what the hold still carried, in entitlement units, before this call.
	// It is set only when AmountBased.
	RemainingAmount benefitdomain.Quantity
	// AmountExceeded is true when the over-consumption was the amount rather than the
	// quantity: RemainingAmount is then the figure the exception quotes.
	AmountExceeded bool
	// OverConsumed is true when the quantity asked for is more than the line still holds.
	// **Nothing is written in that case.** An over-consumption is an exception a person
	// looks at, never a silent consume of what happened to be left: a hold for four
	// sessions drawn on for six is either a mistake or a fraud, and taking four of them
	// quietly would hide both.
	OverConsumed bool
}

// ErrConsumeNoReason refuses a consume with no reason code. The reason is part of the
// movement's idempotency key, so an empty one would make two different consumptions collide.
var ErrConsumeNoReason = errors.New("authorization: a consume needs a reason code")

// ErrAmountCurrency refuses an amount drawn from a money hold in another currency. Nothing
// is converted and nothing is drawn: the reimbursement path likewise never takes money from a
// purse in a currency other than the one it pays in.
var ErrAmountCurrency = errors.New("authorization: the amount is not in the currency of the entitlement it would draw on")

// ErrAmountInvalid refuses a negative amount.
var ErrAmountInvalid = errors.New("authorization: a drawn amount cannot be negative")

// Consume draws one line's quantity out of the hold its service took, inside the caller's
// transaction, and reports exactly what it did.
//
// It exists because a claim (WP-I5-04) settles against an authorization line by line, and it
// has to do so in the claim's own transaction: a claim that was submitted while the
// entitlement was not yet spent is a promise two claims could both draw on. `Consume` on a
// fulfilment cannot serve that — a fulfilment consumes what a provider recorded delivering,
// and a claim consumes what the payer is being billed for, and the two are decided by
// different people at different moments.
//
// The over-consumption rule is the whole reason this returns a result rather than an error.
// A caller that was told "no" would have to guess whether to raise an exception line or to
// refuse the claim; the result says which line, how much was left and that nothing moved, so
// the exception the claim writes can quote a figure.
//
// A USED authorization is answered the same way rather than refused. USED means every unit it
// approved has been drawn (ApplyAuthorizationConsumption moves it there once the consumed total
// reaches the reserved total, and no line may consume more than it approved), so a line asking
// for more of it is an over-consumption with a remainder of nothing — a second line of the same
// claim, or a second claim, that the hold cannot carry. An expired or cancelled authorization
// is still refused: it was withdrawn, not spent.
func (s *Service) Consume(ctx context.Context, tx pgx.Tx, in ConsumeInput) (ConsumeResult, error) {
	if in.ReasonCode == "" {
		return ConsumeResult{}, ErrConsumeNoReason
	}
	if !in.Quantity.IsPositive() {
		return ConsumeResult{}, nil
	}
	authorization, err := s.repo.LockAuthorization(ctx, tx, in.TenantID, in.AuthorizationID, systemScope())
	if err != nil {
		return ConsumeResult{}, err
	}
	used := authorization.Status == domain.StatusUsed
	if !domain.Open(authorization.Status) && !used {
		return ConsumeResult{}, ErrAuthorizationNotActive
	}
	// FOR UPDATE, so the remainder computed here is one nobody else can change before this
	// transaction commits.
	items, err := s.repo.ListAuthorizationItems(ctx, tx, in.TenantID, in.AuthorizationID, true)
	if err != nil {
		return ConsumeResult{}, err
	}
	for _, item := range items {
		if item.ServiceDefinitionID != in.ServiceDefinitionID {
			continue
		}
		remaining, err := remainderOf(item)
		if err != nil {
			return ConsumeResult{}, err
		}
		out := ConsumeResult{Matched: true, Remaining: remaining, Consumed: benefitdomain.ZeroQuantity()}
		if in.Quantity.Cmp(remaining) > 0 {
			// Nothing is written. The claim raises an exception line and a person decides.
			out.OverConsumed = true
			return out, nil
		}
		if used {
			// Unreachable while the counters agree: a USED authorization has no unit left on
			// any line. Should one ever appear, a promise that has ended is still not drawn on.
			return ConsumeResult{}, ErrAuthorizationNotActive
		}
		if item.ReservationID == nil {
			return ConsumeResult{}, ErrAccountNotFound
		}
		var draw benefitdomain.Quantity
		if in.Amount != nil && item.MoneyHold() {
			// The amount the payer pays is what leaves the member's money right. It must fit
			// in what this line's hold still carries, exactly as the quantity must fit in the
			// line: an amount above it is an over-consumption and nothing is written.
			amount, held, err := s.amountDraw(ctx, tx, in, item)
			if err != nil {
				return ConsumeResult{}, err
			}
			out.AmountBased, out.RemainingAmount = true, held
			if amount.Cmp(held) > 0 {
				out.OverConsumed, out.AmountExceeded = true, true
				return out, nil
			}
			if !amount.IsPositive() {
				// The payer pays nothing for this line, so nothing leaves the money right, and
				// a ledger movement of zero is not a movement. The line draws nothing at all.
				return out, nil
			}
			draw = amount
		} else {
			draw, err = entitlementConsumption(item, in.Quantity)
			if err != nil {
				return ConsumeResult{}, err
			}
		}
		if _, err := s.ledger.Consume(ctx, tx, ledger.MovementInput{
			TenantID: in.TenantID, ReservationID: *item.ReservationID, Quantity: draw,
			Key: in.Key, ReasonCode: in.ReasonCode, ActorID: in.ActorID,
		}); err != nil {
			if errors.Is(err, ledger.ErrIdempotentReplay) {
				// The first delivery of this consume already happened. The entitlement is
				// where it belongs and the counters have already moved with it.
				out.Consumed = in.Quantity
				return out, nil
			}
			return ConsumeResult{}, fmt.Errorf("authorization: consume: %w", err)
		}
		if err := s.repo.AddAuthorizationItemConsumption(ctx, tx, in.TenantID, item.ID, in.Quantity); err != nil {
			return ConsumeResult{}, err
		}
		if err := s.repo.ApplyConsumption(ctx, tx, in.TenantID, in.AuthorizationID, in.Quantity,
			actorPtr(in.ActorID)); err != nil {
			return ConsumeResult{}, err
		}
		out.Consumed = in.Quantity
		return out, nil
	}
	return ConsumeResult{Matched: false, Remaining: benefitdomain.ZeroQuantity(),
		Consumed: benefitdomain.ZeroQuantity()}, nil
}

// HeldEntitlement is what one authorization line's ledger reservation still holds.
type HeldEntitlement struct {
	ServiceDefinitionID uuid.UUID
	ReservationID       uuid.UUID
	// AccountID is the entitlement account the reservation is on.
	AccountID uuid.UUID
	// Remaining is what the reservation still holds, neither consumed nor released, in the
	// entitlement's unit: money for a money budget, units × factor for anything else.
	Remaining benefitdomain.Quantity
}

// HeldEntitlement reads what an authorization still holds, one entry per service it approved,
// so a claim bound to it can be priced against the balance plus its own hold (WP 2c).
//
// It takes no lock and writes nothing. It is a reading for pricing, not a promise: the claim's
// Consume, later in the same transaction, locks the authorization and its lines and checks the
// draw against the hold again, so a hold that changed in between answers an over-consumption
// instead of being drawn twice. An authorization that no longer holds entitlement answers
// nothing, as Consume refuses to draw on it. A service approved on two lines answers for its
// first, which is the one Consume draws on.
func (s *Service) HeldEntitlement(ctx context.Context, tx pgx.Tx, tenantID, authorizationID uuid.UUID,
) ([]HeldEntitlement, error) {
	authorization, err := s.repo.GetAuthorization(ctx, tx, tenantID, authorizationID, systemScope())
	if err != nil {
		return nil, err
	}
	if !domain.Open(authorization.Status) {
		return nil, nil
	}
	items, err := s.repo.ListAuthorizationItems(ctx, tx, tenantID, authorizationID, false)
	if err != nil {
		return nil, err
	}
	out := make([]HeldEntitlement, 0, len(items))
	seen := make(map[uuid.UUID]bool, len(items))
	for _, item := range items {
		if seen[item.ServiceDefinitionID] {
			continue
		}
		seen[item.ServiceDefinitionID] = true
		if item.ReservationID == nil {
			continue
		}
		reservation, err := s.ledger.ReadReservation(ctx, tx, tenantID, *item.ReservationID)
		if err != nil {
			return nil, fmt.Errorf("authorization: read hold: %w", err)
		}
		remaining := reservation.Remaining()
		if !reservation.Open() || !remaining.IsPositive() {
			continue
		}
		out = append(out, HeldEntitlement{
			ServiceDefinitionID: item.ServiceDefinitionID, ReservationID: reservation.ID,
			AccountID: reservation.AccountID, Remaining: remaining,
		})
	}
	return out, nil
}

// amountDraw checks an amount-based draw's amount and currency and reads what the line's hold
// still carries in the ledger, which is the ceiling the amount may not pass.
func (s *Service) amountDraw(ctx context.Context, tx pgx.Tx, in ConsumeInput, item AuthorizationItemRecord,
) (amount, held benefitdomain.Quantity, err error) {
	amount = *in.Amount
	if amount.IsNegative() {
		return benefitdomain.Quantity{}, benefitdomain.Quantity{}, ErrAmountInvalid
	}
	if in.CurrencyCode != "" && item.EntitlementCurrency != "" && in.CurrencyCode != item.EntitlementCurrency {
		return benefitdomain.Quantity{}, benefitdomain.Quantity{}, fmt.Errorf("%w: %s amount, %s entitlement",
			ErrAmountCurrency, in.CurrencyCode, item.EntitlementCurrency)
	}
	held, err = s.repo.ReservationRemaining(ctx, tx, in.TenantID, *item.ReservationID)
	if err != nil {
		return benefitdomain.Quantity{}, benefitdomain.Quantity{}, err
	}
	return amount, held, nil
}
