package application

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

const inpatientStaySource = "INPATIENT_STAY"

func isInpatientStayClaim(record ClaimRecord) bool {
	return record.SourceType != nil && *record.SourceType == inpatientStaySource
}

func (s *Service) inpatientPlan(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, record ClaimRecord) (InpatientStayPlan, error) {
	if record.SourceID == nil || record.CaseID == nil || record.AuthorizationID == nil {
		return InpatientStayPlan{}, nil
	}
	return s.repo.InpatientStayPlan(ctx, tx, rc.TenantID, *record.SourceID,
		*record.CaseID, record.ProviderOrganizationID, *record.AuthorizationID)
}

func stayPlanComplete(plan InpatientStayPlan, outcomes []lineOutcome) bool {
	if len(plan.BillableRows) > 0 {
		return configuredStayPlanComplete(plan, outcomes)
	}
	if !plan.Found || !plan.Discharged || plan.OverAuthorization || !plan.ActualDays.IsPositive() ||
		len(plan.Holds) == 0 || len(outcomes) != 1 {
		return false
	}
	if plan.ServiceDefinitionID == uuid.Nil || plan.UnitType != "NIGHT" ||
		outcomes[0].line.ServiceDefinitionID != plan.ServiceDefinitionID || outcomes[0].line.UnitType != plan.UnitType {
		return false
	}
	quantity, err := quantityOf(outcomes[0].line.Quantity, "quantity")
	if err != nil || quantity.Cmp(plan.ActualDays) != 0 {
		return false
	}
	total := benefitdomain.ZeroQuantity()
	for _, hold := range plan.Holds {
		if !hold.Days.IsPositive() || hold.AuthorizationID == uuid.Nil {
			return false
		}
		total = total.Add(hold.Days)
	}
	return total.Cmp(plan.ActualDays) >= 0
}

func configuredStayPlanComplete(plan InpatientStayPlan, outcomes []lineOutcome) bool {
	if !plan.Found || !plan.Discharged || plan.OverAuthorization || !plan.ActualDays.IsPositive() ||
		len(plan.Holds) == 0 || len(outcomes) != len(plan.BillableRows) {
		return false
	}
	byService := map[uuid.UUID]StayBillablePlanRow{}
	primaryCount := 0
	for _, row := range plan.BillableRows {
		if row.ID == uuid.Nil || row.ProfileID == uuid.Nil || row.AuthorizationID == uuid.Nil ||
			!row.BillingQuantity.IsPositive() || !row.EntitlementQuantity.IsPositive() ||
			row.UnitType == "" || byService[row.ServiceDefinitionID].ID != uuid.Nil {
			return false
		}
		byService[row.ServiceDefinitionID] = row
		if row.ServiceDefinitionID == plan.ServiceDefinitionID {
			primaryCount++
			if row.UnitType != plan.UnitType || row.EntitlementQuantity.Cmp(plan.ActualDays) != 0 {
				return false
			}
		} else if row.AuthorizationID == plan.Holds[0].AuthorizationID {
			return false
		}
	}
	if primaryCount != 1 {
		return false
	}
	for _, outcome := range outcomes {
		row, ok := byService[outcome.line.ServiceDefinitionID]
		if !ok || outcome.line.UnitType != row.UnitType {
			return false
		}
		q, err := quantityOf(outcome.line.Quantity, "quantity")
		if err != nil || q.Cmp(row.BillingQuantity) != 0 {
			return false
		}
		delete(byService, outcome.line.ServiceDefinitionID)
	}
	total := benefitdomain.ZeroQuantity()
	for _, hold := range plan.Holds {
		if !hold.Days.IsPositive() {
			return false
		}
		total = total.Add(hold.Days)
	}
	return len(byService) == 0 && total.Cmp(plan.ActualDays) >= 0
}

func deferInpatientDecision(outcome *lineOutcome) {
	if outcome.decision == domain.DecisionRejected {
		return
	}
	outcome.decision = ""
	outcome.approvedQuantity = zero()
	outcome.approvedAmount = zero()
	outcome.payerAmount = zero()
	outcome.memberAmount = zero()
	outcome.needsMedical = true
}

func stayOver(outcome *lineOutcome) {
	deferInpatientDecision(outcome)
	for _, exception := range outcome.exceptions {
		if exception.Code == ReasonStayOverAuthorization {
			return
		}
	}
	outcome.exceptions = append(outcome.exceptions, ClaimException{
		LineNo: outcome.line.LineNo, Code: ReasonStayOverAuthorization, Stage: "MEDICAL",
	})
}

func (s *Service) crossCheckInpatient(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	record ClaimRecord, outcomes []lineOutcome,
) error {
	plan, err := s.inpatientPlan(ctx, tx, rc, record)
	if err != nil {
		return err
	}
	if !stayPlanComplete(plan, outcomes) {
		for i := range outcomes {
			stayOver(&outcomes[i])
		}
		return nil
	}
	for i := range outcomes {
		outcome := &outcomes[i]
		for j := range plan.BillableRows {
			if plan.BillableRows[j].ServiceDefinitionID == outcome.line.ServiceDefinitionID {
				outcome.stayBilling = &plan.BillableRows[j]
				break
			}
		}
		if outcome.decision == domain.DecisionRejected {
			continue
		}
		if err := s.checkReport(ctx, tx, rc, record, outcome); err != nil {
			return err
		}
		if len(plan.BillableRows) > 0 {
			if err := s.consumeConfiguredInpatientLine(ctx, tx, rc, outcome, plan); err != nil {
				return err
			}
		} else if err := s.consumeInpatientLine(ctx, tx, rc, outcome, plan); err != nil {
			return err
		}
		if err := s.checkDuplicate(ctx, tx, rc, record, outcome); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) consumeConfiguredInpatientLine(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	outcome *lineOutcome, plan InpatientStayPlan) error {
	var row *StayBillablePlanRow
	for i := range plan.BillableRows {
		if plan.BillableRows[i].ServiceDefinitionID == outcome.line.ServiceDefinitionID {
			row = &plan.BillableRows[i]
			break
		}
	}
	if row == nil {
		return ErrInpatientAllocationMissing
	}
	if row.ServiceDefinitionID == plan.ServiceDefinitionID {
		return s.consumeInpatientQuantity(ctx, tx, rc, outcome, plan, row.EntitlementQuantity)
	}
	key := fmt.Sprintf("claim-line:%s:authorization:%s", outcome.line.ID, row.AuthorizationID)
	draw := ConsumptionAllocation{AuthorizationID: row.AuthorizationID, Quantity: row.EntitlementQuantity, Key: key}
	answer, err := s.authorizations.ConsumeAllocations(ctx, tx, ConsumeAllocationsRequest{
		TenantID: rc.TenantID, ActorID: rc.Principal.ActorID, ServiceDefinitionID: row.ServiceDefinitionID,
		Quantity: row.EntitlementQuantity, ReasonCode: consumeReason, Allocations: []ConsumptionAllocation{draw}})
	if err != nil {
		return err
	}
	if !answer.OverConsumed && (answer.Consumed.Cmp(row.EntitlementQuantity) != 0 || len(answer.Draws) != 1 ||
		answer.Draws[0].Key != key || answer.Draws[0].AuthorizationID != row.AuthorizationID ||
		answer.Draws[0].Quantity.Cmp(row.EntitlementQuantity) != 0) {
		return fmt.Errorf("claim: ancillary allocation receipt mismatch")
	}
	if answer.OverConsumed && (!answer.Consumed.IsZero() || len(answer.Draws) != 0) {
		return fmt.Errorf("claim: ancillary overconsume applied")
	}
	allocation := LineAllocation{VersionID: outcome.line.VersionID, LineID: outcome.line.ID,
		AuthorizationID: row.AuthorizationID, ServiceDefinitionID: row.ServiceDefinitionID,
		Order: 1, Planned: row.EntitlementQuantity, Key: key}
	if !answer.OverConsumed {
		allocation.Applied = row.EntitlementQuantity
	}
	if err := s.repo.CreateLineAllocation(ctx, tx, rc.TenantID, allocation); err != nil {
		return err
	}
	if answer.OverConsumed {
		deferInpatientDecision(outcome)
		outcome.exceptions = append(outcome.exceptions,
			ClaimException{LineNo: outcome.line.LineNo, Code: ReasonAuthorizationExceeded, Stage: "MEDICAL"})
	}
	return nil
}

func (s *Service) consumeInpatientLine(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	outcome *lineOutcome, plan InpatientStayPlan,
) error {
	quantity, err := quantityOf(outcome.line.Quantity, "quantity")
	if err != nil {
		return err
	}
	return s.consumeInpatientQuantity(ctx, tx, rc, outcome, plan, quantity)
}

func (s *Service) consumeInpatientQuantity(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	outcome *lineOutcome, plan InpatientStayPlan, quantity benefitdomain.Quantity,
) error {
	remaining := quantity
	rows := make([]LineAllocation, 0, len(plan.Holds))
	draws := make([]ConsumptionAllocation, 0, len(plan.Holds))
	for i, hold := range plan.Holds {
		if remaining.IsZero() {
			break
		}
		planned := remaining.Min(hold.Days)
		key := fmt.Sprintf("claim-line:%s:authorization:%s", outcome.line.ID, hold.AuthorizationID)
		rows = append(rows, LineAllocation{
			VersionID: outcome.line.VersionID, LineID: outcome.line.ID,
			AuthorizationID: hold.AuthorizationID, ServiceDefinitionID: outcome.line.ServiceDefinitionID,
			Order: i + 1, Planned: planned, Key: key,
		})
		draws = append(draws, ConsumptionAllocation{AuthorizationID: hold.AuthorizationID, Quantity: planned, Key: key})
		remaining = remaining.Sub(planned)
	}
	if !remaining.IsZero() {
		stayOver(outcome)
		return nil
	}
	answer, err := s.authorizations.ConsumeAllocations(ctx, tx, ConsumeAllocationsRequest{
		TenantID: rc.TenantID, ActorID: rc.Principal.ActorID,
		ServiceDefinitionID: outcome.line.ServiceDefinitionID, Quantity: quantity,
		ReasonCode: consumeReason, Allocations: draws,
	})
	if err != nil {
		return err
	}
	if !answer.OverConsumed {
		if answer.Consumed.Cmp(quantity) != 0 || len(answer.Draws) != len(draws) {
			return fmt.Errorf("claim: inpatient allocation receipt does not match planned quantity")
		}
		received := make(map[string]ConsumptionAllocation, len(answer.Draws))
		for _, draw := range answer.Draws {
			if _, exists := received[draw.Key]; exists {
				return fmt.Errorf("claim: duplicate authorization draw receipt")
			}
			received[draw.Key] = draw
		}
		for _, planned := range draws {
			draw, ok := received[planned.Key]
			if !ok || draw.AuthorizationID != planned.AuthorizationID ||
				draw.Quantity.Cmp(planned.Quantity) != 0 {
				return fmt.Errorf("claim: inpatient allocation receipt differs from plan")
			}
		}
	} else if !answer.Consumed.IsZero() || len(answer.Draws) != 0 {
		return fmt.Errorf("claim: over-consumption returned applied draws")
	}
	for _, row := range rows {
		if !answer.OverConsumed {
			row.Applied = row.Planned
		}
		if err := s.repo.CreateLineAllocation(ctx, tx, rc.TenantID, row); err != nil {
			return err
		}
	}
	if answer.OverConsumed {
		deferInpatientDecision(outcome)
		outcome.exceptions = append(outcome.exceptions, ClaimException{
			LineNo: outcome.line.LineNo, Code: ReasonAuthorizationExceeded,
			Stage: "MEDICAL", Detail: answer.Remaining.String(),
		})
	}
	return nil
}

// inpatientAllocationComplete verifies a submitted version has the full immutable receipt
// before a positive decision can expose it to billing.
func (s *Service) inpatientAllocationComplete(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	record ClaimRecord, versionID uuid.UUID, lines []LineRecord,
) (bool, error) {
	plan, err := s.inpatientPlan(ctx, tx, rc, record)
	if err != nil {
		return false, err
	}
	if len(plan.BillableRows) > 0 {
		return s.configuredInpatientAllocationComplete(ctx, tx, rc, versionID, plan, lines)
	}
	if len(lines) != 1 {
		return false, nil
	}
	quantity, err := quantityOf(lines[0].Quantity, "quantity")
	if err != nil {
		return false, err
	}
	if !plan.Found || !plan.Discharged || plan.OverAuthorization || plan.ServiceDefinitionID == uuid.Nil ||
		plan.UnitType != "NIGHT" || lines[0].ServiceDefinitionID != plan.ServiceDefinitionID ||
		lines[0].UnitType != plan.UnitType || quantity.Cmp(plan.ActualDays) != 0 {
		return false, nil
	}
	allocations, err := s.repo.ListVersionAllocations(ctx, tx, rc.TenantID, versionID)
	if err != nil {
		return false, err
	}
	remaining := quantity
	expected := 0
	for _, hold := range plan.Holds {
		if remaining.IsZero() {
			break
		}
		planned := remaining.Min(hold.Days)
		if !planned.IsPositive() || expected >= len(allocations) {
			return false, nil
		}
		allocation := allocations[expected]
		key := fmt.Sprintf("claim-line:%s:authorization:%s", lines[0].ID, hold.AuthorizationID)
		if allocation.LineID != lines[0].ID ||
			allocation.ServiceDefinitionID != lines[0].ServiceDefinitionID ||
			allocation.AuthorizationID != hold.AuthorizationID || allocation.Order != expected+1 ||
			allocation.Key != key || allocation.Planned.Cmp(planned) != 0 ||
			allocation.Applied.Cmp(planned) != 0 {
			return false, nil
		}
		expected++
		remaining = remaining.Sub(planned)
	}
	return remaining.IsZero() && len(allocations) == expected, nil
}

func (s *Service) configuredInpatientAllocationComplete(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	versionID uuid.UUID, plan InpatientStayPlan, lines []LineRecord) (bool, error) {
	outcomes := make([]lineOutcome, 0, len(lines))
	for _, line := range lines {
		outcomes = append(outcomes, lineOutcome{line: line})
	}
	if !configuredStayPlanComplete(plan, outcomes) {
		return false, nil
	}
	allocations, err := s.repo.ListVersionAllocations(ctx, tx, rc.TenantID, versionID)
	if err != nil {
		return false, err
	}
	byLine := map[uuid.UUID][]LineAllocation{}
	for _, a := range allocations {
		byLine[a.LineID] = append(byLine[a.LineID], a)
	}
	expectedTotal := 0
	for _, line := range lines {
		var row *StayBillablePlanRow
		for i := range plan.BillableRows {
			if plan.BillableRows[i].ServiceDefinitionID == line.ServiceDefinitionID {
				row = &plan.BillableRows[i]
				break
			}
		}
		if row == nil {
			return false, nil
		}
		got := byLine[line.ID]
		if line.ServiceDefinitionID == plan.ServiceDefinitionID {
			remaining := plan.ActualDays
			order := 0
			for _, hold := range plan.Holds {
				if remaining.IsZero() {
					break
				}
				order++
				expected := remaining.Min(hold.Days)
				if order > len(got) {
					return false, nil
				}
				a := got[order-1]
				key := fmt.Sprintf("claim-line:%s:authorization:%s", line.ID, hold.AuthorizationID)
				if a.AuthorizationID != hold.AuthorizationID || a.ServiceDefinitionID != line.ServiceDefinitionID ||
					a.Order != order || a.Key != key || a.Planned.Cmp(expected) != 0 || a.Applied.Cmp(expected) != 0 {
					return false, nil
				}
				remaining = remaining.Sub(expected)
			}
			if !remaining.IsZero() || len(got) != order {
				return false, nil
			}
		} else {
			if len(got) != 1 {
				return false, nil
			}
			a := got[0]
			key := fmt.Sprintf("claim-line:%s:authorization:%s", line.ID, row.AuthorizationID)
			if a.AuthorizationID != row.AuthorizationID || a.ServiceDefinitionID != row.ServiceDefinitionID ||
				a.Order != 1 || a.Key != key || a.Planned.Cmp(row.EntitlementQuantity) != 0 ||
				a.Applied.Cmp(row.EntitlementQuantity) != 0 {
				return false, nil
			}
		}
		expectedTotal += len(got)
	}
	return expectedTotal == len(allocations), nil
}
