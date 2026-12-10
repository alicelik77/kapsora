package application

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/workflow/domain"
)

const reconciliationAcknowledged = "RECONCILIATION_ACKNOWLEDGED"

func requiredResolutionReason(code, detail string, detailRequired bool) error {
	if strings.TrimSpace(code) == "" {
		return fieldError("reasonCode", "REQUIRED", "gerekçe kodu zorunlu")
	}
	if detailRequired && strings.TrimSpace(detail) == "" {
		return fieldError("reasonText", "REQUIRED", "inceleme açıklaması zorunlu")
	}
	return domain.ValidateReason("reason", code, detail)
}

// RecoverItem assigns escalated work to a supervisor's chosen actor. It preserves the
// original queue, due time, escalation marker, and history; ClaimItem remains OPEN-only.
func (s *Service) RecoverItem(ctx context.Context, rc identity.RequestContext, id,
	assigneeID uuid.UUID, reasonCode, reasonText string, expected int64,
) (ItemRecord, error) {
	if !rc.Has(PermissionReassign) {
		return ItemRecord{}, identity.ErrPermissionDenied
	}
	if assigneeID == uuid.Nil {
		return ItemRecord{}, fieldError("assigneeActorId", "REQUIRED", "atanacak kullanıcı zorunlu")
	}
	if err := requiredResolutionReason(reasonCode, reasonText, false); err != nil {
		return ItemRecord{}, err
	}
	var recovered ItemRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		current, err := s.getItemScoped(ctx, tx, rc, id, scopeOf(rc))
		if err != nil {
			return err
		}
		if err := s.repo.LockItemForResolution(ctx, tx, rc.TenantID, id); err != nil {
			return err
		}
		fresh, err := s.currentResolutionContext(ctx, rc)
		if err != nil {
			return err
		}
		current, err = s.getItemScoped(ctx, tx, rc, id, scopeOf(fresh))
		if err != nil {
			return err
		}
		if err := s.authorizeResolutionQueue(ctx, tx, fresh, current.QueueID, false); err != nil {
			return err
		}
		if current.RowVersion != expected {
			return ErrVersionMismatch
		}
		if current.Status != domain.StatusEscalated {
			return ErrTransitionInvalid
		}
		eligible, err := s.repo.EligibleRecoveryAssignee(ctx, tx, rc.TenantID, current.QueueID, assigneeID)
		if err != nil {
			return err
		}
		if !eligible {
			return ErrAssigneeIneligible
		}
		done, err := s.repo.RecoverItem(ctx, tx, rc.TenantID, id, assigneeID, rc.Principal.ActorID, expected)
		if err != nil {
			return err
		}
		if !done {
			return ErrVersionMismatch
		}
		recovered, err = s.getItemScoped(ctx, tx, rc, id, scopeOf(fresh))
		if err != nil {
			return err
		}
		metadata := map[string]any{"assignee_actor_id": assigneeID.String()}
		if current.AssigneeActorID != nil {
			metadata["previous_assignee_actor_id"] = current.AssigneeActorID.String()
		}
		if err := s.writeEvent(ctx, tx, rc, current, domain.StatusClaimed, domain.CommandRecover,
			optionalPtr(reasonCode), optionalPtr(reasonText), metadata); err != nil {
			return err
		}
		return s.record(ctx, tx, rc, "work_item.recover", "WORK_ITEM", id, map[string]any{
			"queue_id": current.QueueID, "assignee_actor_id": assigneeID,
			"reason_code": reasonCode,
		})
	})
	if err != nil {
		return ItemRecord{}, err
	}
	return recovered, nil
}

func hasTenantGrant(rc identity.RequestContext, permission string) bool {
	if !rc.Has(permission) {
		return false
	}
	for _, scope := range rc.PermissionScopes[permission] {
		if scope.Type == "TENANT" && !scope.ID.Valid && scope.ID.UUID == uuid.Nil {
			return true
		}
	}
	return false
}

func hasQueueGrant(rc identity.RequestContext, permission string, queueID uuid.UUID) bool {
	if !rc.Has(permission) {
		return false
	}
	for _, scope := range rc.PermissionScopes[permission] {
		if scope.Type == "TENANT" && !scope.ID.Valid && scope.ID.UUID == uuid.Nil {
			return true
		}
		if scope.Type == ScopeWorkQueue && scope.ID.Valid && scope.ID.UUID == queueID {
			return true
		}
	}
	return false
}

func (s *Service) authorizeResolutionQueue(ctx context.Context, tx pgx.Tx,
	rc identity.RequestContext, queueID uuid.UUID, reconciliation bool,
) error {
	if reconciliation {
		for _, permission := range []string{PermissionReassign, "report.read", "settlement.read"} {
			if !hasTenantGrant(rc, permission) {
				return identity.ErrPermissionDenied
			}
		}
	} else if !hasQueueGrant(rc, PermissionReassign, queueID) {
		return identity.ErrPermissionDenied
	}
	required, err := s.repo.QueueRequiredPermission(ctx, tx, rc.TenantID, queueID)
	if err != nil {
		return err
	}
	if !hasQueueGrant(rc, required, queueID) {
		return identity.ErrPermissionDenied
	}
	return nil
}

// AcknowledgeReconciliation records that a tenant finance supervisor investigated the
// historical difference. It does not alter the immutable run or claim payment repair.
func (s *Service) AcknowledgeReconciliation(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID, reasonCode, reasonText string, expected int64,
) (ItemRecord, error) {
	for _, permission := range []string{PermissionReassign, "report.read", "settlement.read"} {
		if !hasTenantGrant(rc, permission) {
			return ItemRecord{}, identity.ErrPermissionDenied
		}
	}
	if err := requiredResolutionReason(reasonCode, reasonText, true); err != nil {
		return ItemRecord{}, err
	}
	var completed ItemRecord
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		current, err := s.getItemScoped(ctx, tx, rc, id, scopeOf(rc))
		if err != nil {
			return err
		}
		if err := s.repo.LockItemForResolution(ctx, tx, rc.TenantID, id); err != nil {
			return err
		}
		fresh, err := s.currentResolutionContext(ctx, rc)
		if err != nil {
			return err
		}
		current, err = s.getItemScoped(ctx, tx, rc, id, scopeOf(fresh))
		if err != nil {
			return err
		}
		if err := s.authorizeResolutionQueue(ctx, tx, fresh, current.QueueID, true); err != nil {
			return err
		}
		if current.RowVersion != expected {
			return ErrVersionMismatch
		}
		if current.AggregateType != "RECONCILIATION_RUN" ||
			(current.Status != domain.StatusOpen && current.Status != domain.StatusClaimed && current.Status != domain.StatusEscalated) {
			return ErrTransitionInvalid
		}
		exists, err := s.repo.ReconciliationRunExists(ctx, tx, rc.TenantID, current.AggregateID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrWorkItemNotFound
		}
		done, err := s.repo.AcknowledgeReconciliation(ctx, tx, rc.TenantID, id,
			rc.Principal.ActorID, reconciliationAcknowledged, expected)
		if err != nil {
			return err
		}
		if !done {
			return ErrVersionMismatch
		}
		completed, err = s.getItemScoped(ctx, tx, rc, id, scopeOf(fresh))
		if err != nil {
			return err
		}
		if err := s.writeEvent(ctx, tx, rc, current, domain.StatusCompleted,
			domain.CommandAcknowledgeReconciliation, optionalPtr(reasonCode), optionalPtr(reasonText),
			map[string]any{"outcome_code": reconciliationAcknowledged, "reconciliation_run_id": current.AggregateID.String()}); err != nil {
			return err
		}
		return s.record(ctx, tx, rc, "work_item.reconciliation.acknowledge", "WORK_ITEM", id,
			map[string]any{"reconciliation_run_id": current.AggregateID, "outcome_code": reconciliationAcknowledged,
				"reason_code": reasonCode})
	})
	if err != nil {
		return ItemRecord{}, err
	}
	return completed, nil
}

func (s *Service) currentResolutionContext(ctx context.Context, original identity.RequestContext) (identity.RequestContext, error) {
	if s.refreshContext == nil {
		return original, nil
	}
	current, err := s.refreshContext(ctx, original)
	if err != nil {
		return identity.RequestContext{}, err
	}
	if current.TenantID != original.TenantID || current.Principal.ActorID != original.Principal.ActorID || current.SessionID != original.SessionID {
		return identity.RequestContext{}, identity.ErrUnauthenticated
	}
	return current, nil
}

// AuthorizeRecoveryReplay checks current queue authority without requiring ESCALATED:
// successful recovery changes the item to CLAIMED before its receipt is replayed.
func (s *Service) AuthorizeRecoveryReplay(ctx context.Context, rc identity.RequestContext, id uuid.UUID) error {
	fresh, err := s.currentResolutionContext(ctx, rc)
	if err != nil {
		return err
	}
	return s.withTx(ctx, fresh, func(ctx context.Context, tx pgx.Tx) error {
		item, err := s.getItemScoped(ctx, tx, fresh, id, scopeOf(fresh))
		if err != nil {
			return err
		}
		return s.authorizeResolutionQueue(ctx, tx, fresh, item.QueueID, false)
	})
}

// AuthorizeReconciliationReplay checks all three tenant grants and the current item
// and run boundaries while accepting the completed item from the original receipt.
func (s *Service) AuthorizeReconciliationReplay(ctx context.Context, rc identity.RequestContext, id uuid.UUID) error {
	fresh, err := s.currentResolutionContext(ctx, rc)
	if err != nil {
		return err
	}
	return s.withTx(ctx, fresh, func(ctx context.Context, tx pgx.Tx) error {
		item, err := s.getItemScoped(ctx, tx, fresh, id, scopeOf(fresh))
		if err != nil {
			return err
		}
		if err := s.authorizeResolutionQueue(ctx, tx, fresh, item.QueueID, true); err != nil {
			return err
		}
		if item.AggregateType != "RECONCILIATION_RUN" {
			return ErrWorkItemNotFound
		}
		exists, err := s.repo.ReconciliationRunExists(ctx, tx, fresh.TenantID, item.AggregateID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrWorkItemNotFound
		}
		return nil
	})
}
