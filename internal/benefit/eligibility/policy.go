package eligibility

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// HistoricalPolicy is called only after an active enrollment has been selected.
// The payer is read from that enrollment's program, never supplied by the caller.
type HistoricalPolicy interface {
	ResolveHistorical(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, time.Time, time.Time) (HistoricalDecision, error)
}

// HistoricalDecision is empty when no configured published rule applies.
type HistoricalDecision struct {
	Active             bool      `json:"active"`
	Accepted           bool      `json:"accepted"`
	Days               int       `json:"days"`
	CommandDay         string    `json:"commandDay"`
	ServiceDay         string    `json:"serviceDay"`
	TenantZone         string    `json:"tenantZone"`
	ScheduleRevisionID uuid.UUID `json:"scheduleRevisionId"`
	ContentVersionID   uuid.UUID `json:"contentVersionId"`
	Scope              string    `json:"scope"`
	EffectiveFrom      string    `json:"effectiveFrom"`
	EffectiveTo        string    `json:"effectiveTo,omitempty"`
}

func historicalRejection(in Input, d HistoricalDecision) Result {
	r := Result{Outcome: OutcomeIneligible, Eligible: false, HistoricalPolicy: &d,
		Explanations: []Explanation{explain(CodeHistoricalWindowExceeded)},
		Items:        make([]ItemResult, 0, len(in.Items))}
	for _, item := range in.Items {
		r.Items = append(r.Items, ItemResult{Index: item.Index, EntitlementCode: item.EntitlementCode,
			Outcome: ItemIneligible, RequestedQuantity: item.Quantity,
			Explanations: []Explanation{explain(CodeHistoricalWindowExceeded)}})
	}
	return r
}
