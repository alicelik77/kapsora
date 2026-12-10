package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/report/authority"
)

type exportRelationRepo struct {
	Repository
	relations []ExportDocumentRelation
}

func (r exportRelationRepo) DocumentExportAuthorities(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) ([]ExportDocumentRelation, error) {
	return r.relations, nil
}

func TestExportDocumentGateUsesStoredRelationEvenForLegacyLinks(t *testing.T) {
	now := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)
	a, b := uuid.New(), uuid.New()
	id := uuid.New()
	base := ExportDocumentRelation{ID: id, Kind: "CLAIMS", Status: "READY",
		ProviderOrganizationID: &a, ExpiresAt: now.Add(2 * time.Minute)}
	legacy := []LinkRecord{{AggregateType: "EXPORT", AggregateID: id, DocumentTypeCode: "EXPORT"}}
	rc := identity.RequestContext{Permissions: map[string]struct{}{
		authority.Export: {}, authority.ExportSensitive: {},
	}, PermissionScopes: map[string][]identity.Scope{
		authority.Export:          {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: a, Valid: true}}},
		authority.ExportSensitive: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: b, Valid: true}}},
	}}
	service := &Service{repo: exportRelationRepo{relations: []ExportDocumentRelation{base}}, now: func() time.Time { return now }}
	if _, _, err := service.exportDownloadTTL(context.Background(), nil, rc, uuid.New(), legacy); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("mismatched sensitive scope got %v, want not found", err)
	}
	rc.PermissionScopes[authority.ExportSensitive] = rc.PermissionScopes[authority.Export]
	if ttl, isExport, err := service.exportDownloadTTL(context.Background(), nil, rc, uuid.New(), legacy); err != nil || !isExport || ttl != 2*time.Minute {
		t.Fatalf("authorized legacy link TTL = %v, %v", ttl, err)
	}
	base.ExpiresAt = now
	service.repo = exportRelationRepo{relations: []ExportDocumentRelation{base}}
	if _, _, err := service.exportDownloadTTL(context.Background(), nil, rc, uuid.New(), legacy); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("expired export got %v, want not found", err)
	}
	service.repo = exportRelationRepo{}
	if _, _, err := service.exportDownloadTTL(context.Background(), nil, rc, uuid.New(), legacy); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("orphan EXPORT link got %v, want not found", err)
	}
}
