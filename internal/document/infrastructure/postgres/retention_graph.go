package documentpg

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
)

// The advisory lock covers the persisted target graph as well as each object row.
// It is deliberately acquired before row locks by every participating command.
func (Repository) LockRetentionGraph(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	return documentgraph.Lock(ctx, tx, tenantID)
}

func (Repository) LegalHoldTargetAllowed(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID,
	personID *uuid.UUID, aggregateType string, aggregateID *uuid.UUID, scope application.Scope,
) (bool, error) {
	if scope.Denied {
		return false, nil
	}
	if !scope.Restricted() {
		return true, nil
	}
	if personID != nil {
		// Association with one provider does not establish authority over every
		// document belonging to this person, including other providers' files.
		return false, nil
	}
	if aggregateID == nil {
		return true, nil
	}
	var query string
	switch aggregateType {
	case "SERVICE_REQUEST":
		query = `SELECT EXISTS (SELECT 1 FROM service.service_request WHERE tenant_id=$1 AND id=$2 AND provider_tenant_organization_id=ANY($3::uuid[]))`
	case "MEDICAL_REPORT":
		query = `SELECT EXISTS (SELECT 1 FROM health.medical_report WHERE tenant_id=$1 AND id=$2 AND issuing_provider_organization_id=ANY($3::uuid[]))`
	case "BOOKING":
		query = `SELECT EXISTS (SELECT 1 FROM accommodation.booking b JOIN accommodation.property p ON p.tenant_id=b.tenant_id AND p.id=b.property_id WHERE b.tenant_id=$1 AND b.id=$2 AND p.provider_organization_id=ANY($3::uuid[]))`
	case "CLAIM":
		query = `SELECT EXISTS (SELECT 1 FROM claim.claim WHERE tenant_id=$1 AND id=$2 AND provider_organization_id=ANY($3::uuid[]))`
	case "HEALTH_CASE":
		query = `SELECT EXISTS (SELECT 1 FROM health.health_case WHERE tenant_id=$1 AND id=$2 AND provider_organization_id=ANY($3::uuid[]))`
	case "INVOICE":
		query = `SELECT EXISTS (SELECT 1 FROM billing.invoice WHERE tenant_id=$1 AND id=$2 AND provider_organization_id=ANY($3::uuid[]))`
	case "EXPORT":
		query = `SELECT EXISTS (SELECT 1 FROM report.export WHERE tenant_id=$1 AND id=$2 AND provider_organization_id=ANY($3::uuid[]))`
	default:
		return false, nil
	}
	var allowed bool
	if err := tx.QueryRow(ctx, query, tenantID, *aggregateID, scope.OrganizationIDs).Scan(&allowed); err != nil {
		return false, fmt.Errorf("document: check hold target: %w", err)
	}
	return allowed, nil
}

func (Repository) LinkHeldByLegalHold(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID,
	link application.LinkRecord,
) (bool, error) {
	var held bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM document.legal_hold h
		WHERE h.tenant_id=$1 AND h.released_at IS NULL
		AND h.aggregate_type=$2 AND h.aggregate_id=$3)`, tenantID, link.AggregateType, link.AggregateID).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("document: check held link: %w", err)
	}
	return held, nil
}

func (Repository) CanonicalHasLiveAliases(ctx context.Context, tx pgx.Tx, tenantID, canonicalID uuid.UUID) (bool, error) {
	var has bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM document.object
		WHERE tenant_id=$1 AND duplicate_of_object_id=$2 AND purged_at IS NULL)`, tenantID, canonicalID).Scan(&has)
	if err != nil {
		return false, fmt.Errorf("document: check live aliases: %w", err)
	}
	return has, nil
}

func (Repository) PurgePending(ctx context.Context, tx pgx.Tx, tenantID, objectID uuid.UUID) (bool, error) {
	var pending bool
	err := tx.QueryRow(ctx, `SELECT purge_pending_at IS NOT NULL FROM document.object
		WHERE tenant_id=$1 AND id=$2`, tenantID, objectID).Scan(&pending)
	if err != nil {
		return false, fmt.Errorf("document: read purge intent: %w", err)
	}
	return pending, nil
}

func (Repository) MarkPurgePending(ctx context.Context, tx pgx.Tx, tenantID, objectID uuid.UUID, at time.Time) error {
	command, err := tx.Exec(ctx, `UPDATE document.object SET purge_pending_at=$3
		WHERE tenant_id=$1 AND id=$2 AND purge_pending_at IS NULL AND purged_at IS NULL`, tenantID, objectID, at)
	if err != nil {
		return fmt.Errorf("document: mark purge intent: %w", err)
	}
	if command.RowsAffected() != 1 {
		return application.ErrObjectNotFound
	}
	return nil
}

func (Repository) ListPurgePending(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM document.object WHERE tenant_id=$1
		AND purge_pending_at IS NOT NULL AND purged_at IS NULL LIMIT 1001`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("document: list purge intents: %w", err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("document: scan purge intent: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
