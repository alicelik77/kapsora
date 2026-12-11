package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/matching"
	"github.com/celikbros/kapsora/internal/identity"
)

func matchTenantGrant(rc identity.RequestContext, p string) bool {
	if !rc.Has(p) {
		return false
	}
	for _, scope := range rc.PermissionScopes[p] {
		if scope.Type == "TENANT" && !scope.ID.Valid && scope.ID.UUID == uuid.Nil {
			return true
		}
	}
	return false
}
func (s *SyntheticMatchService) currentMatch(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, provider uuid.UUID) (identity.RequestContext, error) {
	if s == nil || !s.enabled() {
		return identity.RequestContext{}, ErrSyntheticMatchUnavailable
	}
	current, e := s.inbox.current(ctx, tx, rc)
	if e != nil {
		return current, e
	}
	if current.App != identity.AppBackoffice || current.TenantID == uuid.Nil || current.Principal.ActorID == uuid.Nil || !matchTenantGrant(current, PermissionMockManage) || !matchTenantGrant(current, PermissionRead) || !matchTenantGrant(current, PermissionMatch) {
		return current, ErrForbidden
	}
	if provider != uuid.Nil {
		if e = activeProvider(ctx, tx, current.TenantID, provider); e != nil {
			return current, ErrSyntheticMatchUnavailable
		}
	}
	return current, nil
}
func scanMatchCohort(row interface{ Scan(...any) error }) (SyntheticMatchCohort, error) {
	var v SyntheticMatchCohort
	e := row.Scan(&v.ID, &v.ProviderOrganizationID, &v.ScenarioKey, &v.FixtureSet, &v.FixtureVersion, &v.GeneratorVersion, &v.PolicyVersion, &v.ManifestSHA256, &v.TargetSetSHA256, &v.SourceCount, &v.TargetCount, &v.EnrolledCount, &v.LatestRunID, &v.State, &v.RowVersion, &v.CreatedBy, &v.CreatedAt, &v.SealedAt, &v.CompletedAt)
	return v, e
}

const matchCohortColumns = `c.id,c.provider_organization_id,c.scenario_key,c.fixture_set,c.fixture_version,c.generator_version,c.policy_version,encode(c.manifest_sha256,'hex'),encode(c.target_set_sha256,'hex'),c.source_count,c.target_count,(SELECT count(*) FROM fiscal.synthetic_match_source s WHERE s.tenant_id=c.tenant_id AND s.cohort_id=c.id),(SELECT r.id FROM fiscal.synthetic_match_run r WHERE r.tenant_id=c.tenant_id AND r.cohort_id=c.id ORDER BY r.started_at DESC,r.id DESC LIMIT 1),c.state,c.row_version,c.created_by,c.created_at,c.sealed_at,c.completed_at`

func (s *SyntheticMatchService) loadMatchCohort(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, lock bool) (SyntheticMatchCohort, error) {
	q := `SELECT ` + matchCohortColumns + ` FROM fiscal.synthetic_match_cohort c WHERE c.tenant_id=$1 AND c.id=$2`
	if lock {
		q += ` FOR UPDATE OF c`
	}
	v, e := scanMatchCohort(tx.QueryRow(ctx, q, tenant, id))
	if errors.Is(e, pgx.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, e
}

type matchEnrolled struct {
	sequence            int
	documentID, inboxID uuid.UUID
	hash, key, ettn     string
}

func (s *SyntheticMatchService) allMatchSources(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, c SyntheticMatchCohort) ([]matchEnrolled, error) {
	if e := activeProvider(ctx, tx, rc.TenantID, c.ProviderOrganizationID); e != nil {
		return nil, ErrNotFound
	}
	rows, e := tx.Query(ctx, `SELECT sequence_no,document_id,inbox_id,encode(raw_sha256,'hex'),fixture_key,ettn::text FROM fiscal.synthetic_match_source WHERE tenant_id=$1 AND cohort_id=$2 ORDER BY sequence_no`, rc.TenantID, c.ID)
	if e != nil {
		return nil, e
	}
	items := make([]matchEnrolled, 0, c.SourceCount)
	for rows.Next() {
		var v matchEnrolled
		if e = rows.Scan(&v.sequence, &v.documentID, &v.inboxID, &v.hash, &v.key, &v.ettn); e != nil {
			break
		}
		items = append(items, v)
	}
	rows.Close()
	if e != nil {
		return nil, e
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	catalog, info, e := matching.GenerateScenario(c.ScenarioKey)
	if e != nil || info.ManifestSHA256 != c.ManifestSHA256 || info.TargetSetSHA256 != c.TargetSetSHA256 || info.SourceCount != c.SourceCount || info.TargetCount != c.TargetCount {
		return nil, ErrSyntheticMatchConflict
	}
	for _, v := range items {
		if v.sequence < 0 || v.sequence >= len(catalog.Fixtures) {
			return nil, ErrSyntheticMatchConflict
		}
		f := catalog.Fixtures[v.sequence]
		if f.Key != v.key || f.SHA256 != v.hash || f.ETTN != v.ettn {
			return nil, ErrSyntheticMatchConflict
		}
		item, e := s.inbox.get(ctx, tx, rc, v.inboxID, false)
		if e != nil {
			return nil, ErrNotFound
		}
		if item.DocumentID != v.documentID || item.ProviderOrganizationID != c.ProviderOrganizationID || item.RawSHA256 != v.hash || item.XMLUUID.String() != v.ettn {
			return nil, ErrSyntheticMatchConflict
		}
		var objectHash string
		if e = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, v.documentID).Scan(&objectHash); e != nil || objectHash != v.hash {
			return nil, ErrNotFound
		}
	}
	return items, nil
}

func (s *SyntheticMatchService) frozenMatchTargets(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, c SyntheticMatchCohort) ([]matching.Target, []matching.ProviderMapping, error) {
	rows, e := tx.Query(ctx, `SELECT target_key,claim_ref,batch_ref,provider_organization_id,issue_date::text,currency_code,amount_text FROM fiscal.synthetic_match_target WHERE tenant_id=$1 AND cohort_id=$2 ORDER BY target_key`, rc.TenantID, c.ID)
	if e != nil {
		return nil, nil, e
	}
	targets := make([]matching.Target, 0, c.TargetCount)
	for rows.Next() {
		var v matching.Target
		var provider uuid.UUID
		if e = rows.Scan(&v.ID, &v.ClaimRef, &v.BatchRef, &provider, &v.IssueDate, &v.Currency, &v.Amount); e != nil {
			break
		}
		if provider != c.ProviderOrganizationID {
			e = ErrSyntheticMatchConflict
			break
		}
		v.ProviderID = "PROVIDER-A"
		targets = append(targets, v)
	}
	rows.Close()
	if e != nil {
		return nil, nil, e
	}
	if e = rows.Err(); e != nil {
		return nil, nil, e
	}
	rows, e = tx.Query(ctx, `SELECT supplier_key,provider_organization_id FROM fiscal.synthetic_match_provider WHERE tenant_id=$1 AND cohort_id=$2 ORDER BY supplier_key`, rc.TenantID, c.ID)
	if e != nil {
		return nil, nil, e
	}
	mappings := []matching.ProviderMapping{}
	for rows.Next() {
		var v matching.ProviderMapping
		var provider uuid.UUID
		if e = rows.Scan(&v.SupplierKey, &provider); e != nil {
			break
		}
		if provider != c.ProviderOrganizationID {
			e = ErrSyntheticMatchConflict
			break
		}
		v.ProviderID = "PROVIDER-A"
		mappings = append(mappings, v)
	}
	rows.Close()
	if e != nil {
		return nil, nil, e
	}
	if e = rows.Err(); e != nil {
		return nil, nil, e
	}
	if len(targets) != c.TargetCount || matching.TargetSetHash(targets, mappings) != c.TargetSetSHA256 {
		return nil, nil, ErrSyntheticMatchConflict
	}
	return targets, mappings, nil
}
