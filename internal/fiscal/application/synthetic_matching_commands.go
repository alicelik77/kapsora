package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/matching"
	"github.com/celikbros/kapsora/internal/identity"
)

func (s *SyntheticMatchService) Catalog(ctx context.Context, rc identity.RequestContext) ([]matching.ScenarioInfo, error) {
	var out []matching.ScenarioInfo
	if s == nil || !s.enabled() {
		return nil, ErrSyntheticMatchUnavailable
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error { _, e := s.currentMatch(ctx, tx, rc, uuid.Nil); return e })
	if e != nil {
		return nil, e
	}
	for _, key := range []string{matching.ScenarioSmall, matching.ScenarioFull} {
		_, v, e := matching.GenerateScenario(key)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *SyntheticMatchService) Fixture(ctx context.Context, rc identity.RequestContext, scenario string, sequence int) (matching.Fixture, error) {
	var empty matching.Fixture
	if s == nil || !s.enabled() {
		return empty, ErrSyntheticMatchUnavailable
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error { _, e := s.currentMatch(ctx, tx, rc, uuid.Nil); return e })
	if e != nil {
		return empty, e
	}
	f, e := matching.CatalogFixture(scenario, sequence)
	if e != nil {
		return empty, ErrNotFound
	}
	return f, nil
}
func (s *SyntheticMatchService) Create(ctx context.Context, rc identity.RequestContext, provider uuid.UUID, scenario string) (SyntheticMatchCohort, error) {
	var out SyntheticMatchCohort
	if provider == uuid.Nil || s == nil || !s.enabled() {
		return out, ErrSyntheticMatchUnavailable
	}
	c, info, e := matching.GenerateScenario(scenario)
	if e != nil {
		return out, ErrInvalid
	}
	e = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, provider)
		if e != nil {
			return e
		}
		var id uuid.UUID
		e = tx.QueryRow(ctx, `INSERT INTO fiscal.synthetic_match_cohort(tenant_id,provider_organization_id,scenario_key,fixture_set,fixture_version,generator_version,policy_version,manifest_sha256,target_set_sha256,source_count,target_count,created_by) VALUES($1,$2,$3,'synthetic-match',1,$4,$5,decode($6,'hex'),decode($7,'hex'),$8,$9,$10) RETURNING id`, current.TenantID, provider, scenario, info.GeneratorVersion, info.PolicyVersion, info.ManifestSHA256, info.TargetSetSHA256, info.SourceCount, info.TargetCount, current.Principal.ActorID).Scan(&id)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO fiscal.synthetic_match_provider(tenant_id,cohort_id,supplier_key,provider_organization_id) VALUES($1,$2,'SUP-A',$3)`, current.TenantID, id, provider)
		if e != nil {
			return e
		}
		for _, t := range c.Targets {
			_, e = tx.Exec(ctx, `INSERT INTO fiscal.synthetic_match_target(tenant_id,cohort_id,target_key,claim_ref,batch_ref,provider_organization_id,issue_date,currency_code,amount_text) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, current.TenantID, id, t.ID, t.ClaimRef, t.BatchRef, provider, t.IssueDate, t.Currency, t.Amount)
			if e != nil {
				return e
			}
		}
		out, e = s.loadMatchCohort(ctx, tx, current.TenantID, id, false)
		return e
	})
	return out, e
}
func (s *SyntheticMatchService) Enroll(ctx context.Context, rc identity.RequestContext, cohort uuid.UUID, expected int64, sequence int, documentID, inboxID uuid.UUID) (SyntheticMatchCohort, error) {
	var out SyntheticMatchCohort
	if s == nil || !s.enabled() {
		return out, ErrSyntheticMatchUnavailable
	}
	if cohort == uuid.Nil || documentID == uuid.Nil || inboxID == uuid.Nil || expected < 1 {
		return out, ErrInvalid
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, uuid.Nil)
		if e != nil {
			return e
		}
		out, e = s.loadMatchCohort(ctx, tx, current.TenantID, cohort, true)
		if e != nil {
			return e
		}
		if e = activeProvider(ctx, tx, current.TenantID, out.ProviderOrganizationID); e != nil {
			return ErrSyntheticMatchUnavailable
		}
		if out.RowVersion != expected {
			return ErrVersion
		}
		if out.State != "OPEN" {
			return ErrSyntheticMatchConflict
		}
		fixture, e := matching.CatalogFixture(out.ScenarioKey, sequence)
		if e != nil {
			return ErrInvalid
		}
		item, e := s.inbox.get(ctx, tx, current, inboxID, false)
		if e != nil {
			return e
		}
		if item.DocumentID != documentID || item.ProviderOrganizationID != out.ProviderOrganizationID || item.RawSHA256 != fixture.SHA256 || item.XMLUUID.String() != fixture.ETTN {
			return ErrSyntheticMatchConflict
		}
		var hash string
		if e = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, current.TenantID, documentID).Scan(&hash); e != nil || hash != fixture.SHA256 {
			return ErrSource
		}
		_, e = tx.Exec(ctx, `INSERT INTO fiscal.synthetic_match_source(tenant_id,cohort_id,sequence_no,document_id,inbox_id,raw_sha256,fixture_key,ettn) VALUES($1,$2,$3,$4,$5,decode($6,'hex'),$7,$8)`, current.TenantID, cohort, sequence, documentID, inboxID, fixture.SHA256, fixture.Key, item.XMLUUID)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE fiscal.synthetic_match_cohort SET row_version=row_version+1 WHERE tenant_id=$1 AND id=$2`, current.TenantID, cohort)
		if e != nil {
			return e
		}
		out, e = s.loadMatchCohort(ctx, tx, current.TenantID, cohort, false)
		return e
	})
	return out, e
}
func (s *SyntheticMatchService) Seal(ctx context.Context, rc identity.RequestContext, cohort uuid.UUID, expected int64) (SyntheticMatchCohort, error) {
	var out SyntheticMatchCohort
	if s == nil || !s.enabled() {
		return out, ErrSyntheticMatchUnavailable
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, uuid.Nil)
		if e != nil {
			return e
		}
		out, e = s.loadMatchCohort(ctx, tx, current.TenantID, cohort, true)
		if e != nil {
			return e
		}
		if e = activeProvider(ctx, tx, current.TenantID, out.ProviderOrganizationID); e != nil {
			return ErrSyntheticMatchUnavailable
		}
		if out.RowVersion != expected {
			return ErrVersion
		}
		if out.State != "OPEN" {
			return ErrSyntheticMatchConflict
		}
		items, e := s.allMatchSources(ctx, tx, current, out)
		if e != nil {
			return e
		}
		if len(items) != out.SourceCount {
			return ErrSyntheticMatchConflict
		}
		catalog, _, e := matching.GenerateScenario(out.ScenarioKey)
		if e != nil {
			return e
		}
		sources := make([]matching.Source, len(items))
		for i, v := range items {
			if v.sequence != i {
				return ErrSyntheticMatchConflict
			}
			sources[i], e = matching.ParseSource(v.key, catalog.Fixtures[i].XML)
			if e != nil {
				return ErrSyntheticMatchConflict
			}
		}
		targets, mappings, e := s.frozenMatchTargets(ctx, tx, current, out)
		if e != nil {
			return e
		}
		if e = matching.ValidateCohort(sources, targets, mappings); e != nil {
			return ErrSyntheticMatchConflict
		}
		_, e = tx.Exec(ctx, `UPDATE fiscal.synthetic_match_cohort SET state='SEALED',sealed_at=clock_timestamp(),row_version=row_version+1 WHERE tenant_id=$1 AND id=$2`, current.TenantID, cohort)
		if e != nil {
			return e
		}
		out, e = s.loadMatchCohort(ctx, tx, current.TenantID, cohort, false)
		return e
	})
	return out, e
}
