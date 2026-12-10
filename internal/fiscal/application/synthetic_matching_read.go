package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/matching"
	"github.com/celikbros/kapsora/internal/identity"
)

func (s *SyntheticMatchService) Get(ctx context.Context, rc identity.RequestContext, cohort uuid.UUID) (SyntheticMatchCohort, error) {
	var out SyntheticMatchCohort
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, uuid.Nil)
		if e != nil {
			return e
		}
		out, e = s.loadMatchCohort(ctx, tx, current.TenantID, cohort, false)
		if e != nil {
			return e
		}
		if e = activeProvider(ctx, tx, current.TenantID, out.ProviderOrganizationID); e != nil {
			return ErrNotFound
		}
		_, e = s.allMatchSources(ctx, tx, current, out)
		return e
	})
	return out, e
}
func (s *SyntheticMatchService) List(ctx context.Context, rc identity.RequestContext, provider uuid.UUID, limit int, after uuid.UUID) ([]SyntheticMatchCohort, *uuid.UUID, error) {
	if limit < 1 || limit > 50 || provider == uuid.Nil {
		return nil, nil, ErrInvalid
	}
	out := []SyntheticMatchCohort{}
	var next *uuid.UUID
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, provider)
		if e != nil {
			return e
		}
		scanAfter := after
		for len(out) <= limit {
			rows, e := tx.Query(ctx, `SELECT id FROM fiscal.synthetic_match_cohort WHERE tenant_id=$1 AND provider_organization_id=$2 AND ($3::uuid='00000000-0000-0000-0000-000000000000'::uuid OR id>$3) ORDER BY id LIMIT 100`, current.TenantID, provider, scanAfter)
			if e != nil {
				return e
			}
			ids := []uuid.UUID{}
			for rows.Next() {
				var id uuid.UUID
				if e = rows.Scan(&id); e != nil {
					break
				}
				ids = append(ids, id)
			}
			rows.Close()
			if e != nil {
				return e
			}
			if e = rows.Err(); e != nil {
				return e
			}
			if len(ids) == 0 {
				break
			}
			for _, id := range ids {
				scanAfter = id
				c, e := s.loadMatchCohort(ctx, tx, current.TenantID, id, false)
				if e != nil {
					return e
				}
				if _, e = s.allMatchSources(ctx, tx, current, c); errors.Is(e, ErrNotFound) {
					continue
				} else if e != nil {
					return e
				}
				out = append(out, c)
				if len(out) > limit {
					break
				}
			}
			if len(ids) < 100 {
				break
			}
		}
		if len(out) > limit {
			out = out[:limit]
			last := out[len(out)-1].ID
			next = &last
		}
		return nil
	})
	return out, next, e
}
func (s *SyntheticMatchService) CheckStoredAccess(ctx context.Context, rc identity.RequestContext, cohort uuid.UUID) error {
	_, e := s.Get(ctx, rc, cohort)
	return e
}
func (s *SyntheticMatchService) CheckStoredCreateAccess(ctx context.Context, rc identity.RequestContext, provider uuid.UUID, scenario string) error {
	_, info, e := matching.GenerateScenario(scenario)
	if e != nil {
		return ErrInvalid
	}
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, provider)
		if e != nil {
			return e
		}
		var id uuid.UUID
		e = tx.QueryRow(ctx, `SELECT id FROM fiscal.synthetic_match_cohort WHERE tenant_id=$1 AND provider_organization_id=$2 AND scenario_key=$3 AND manifest_sha256=decode($4,'hex')`, current.TenantID, provider, scenario, info.ManifestSHA256).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if e != nil {
			return e
		}
		c, e := s.loadMatchCohort(ctx, tx, current.TenantID, id, false)
		if e != nil {
			return e
		}
		_, e = s.allMatchSources(ctx, tx, current, c)
		return e
	})
}
func (s *SyntheticMatchService) CheckStoredEnrollAccess(ctx context.Context, rc identity.RequestContext, cohort uuid.UUID, sequence int, documentID, inboxID uuid.UUID) error {
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, uuid.Nil)
		if e != nil {
			return e
		}
		c, e := s.loadMatchCohort(ctx, tx, current.TenantID, cohort, false)
		if e != nil {
			return e
		}
		items, e := s.allMatchSources(ctx, tx, current, c)
		if e != nil {
			return e
		}
		for _, v := range items {
			if v.sequence == sequence && v.documentID == documentID && v.inboxID == inboxID {
				return nil
			}
		}
		return ErrNotFound
	})
}
func scanMatchRun(row interface{ Scan(...any) error }) (SyntheticMatchRun, error) {
	var v SyntheticMatchRun
	e := row.Scan(&v.ID, &v.CohortID, &v.Status, &v.NextSequence, &v.LeaseUntil, &v.MatchedCount, &v.AmbiguousCount, &v.UnknownProviderCount, &v.UnmatchedCount, &v.InvalidSourceCount, &v.ManifestSHA256, &v.TargetSetSHA256, &v.PolicyVersion, &v.StartedAt, &v.CompletedAt)
	return v, e
}

const matchRunColumns = `id,cohort_id,status,next_sequence,lease_until,matched_count,ambiguous_count,unknown_provider_count,unmatched_count,invalid_source_count,encode(manifest_sha256,'hex'),encode(target_set_sha256,'hex'),policy_version,started_at,completed_at`

func (s *SyntheticMatchService) loadMatchRun(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (SyntheticMatchRun, error) {
	v, e := scanMatchRun(tx.QueryRow(ctx, `SELECT `+matchRunColumns+` FROM fiscal.synthetic_match_run WHERE tenant_id=$1 AND id=$2`, tenant, id))
	if errors.Is(e, pgx.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, e
}
func (s *SyntheticMatchService) GetRun(ctx context.Context, rc identity.RequestContext, run uuid.UUID) (SyntheticMatchRun, error) {
	var out SyntheticMatchRun
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, uuid.Nil)
		if e != nil {
			return e
		}
		out, e = s.loadMatchRun(ctx, tx, current.TenantID, run)
		if e != nil {
			return e
		}
		c, e := s.loadMatchCohort(ctx, tx, current.TenantID, out.CohortID, false)
		if e != nil {
			return e
		}
		_, e = s.allMatchSources(ctx, tx, current, c)
		return e
	})
	return out, e
}
func (s *SyntheticMatchService) Traces(ctx context.Context, rc identity.RequestContext, run uuid.UUID, after int, limit int, outcome string) (SyntheticMatchTracePage, error) {
	out := SyntheticMatchTracePage{Items: []SyntheticMatchTrace{}}
	if limit < 1 || limit > 100 || after < -1 || after > 999 {
		return out, ErrInvalid
	}
	switch outcome {
	case "", matching.Matched, matching.Ambiguous, matching.Unmatched, matching.UnknownProvider, matching.InvalidSource:
	default:
		return out, ErrInvalid
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, uuid.Nil)
		if e != nil {
			return e
		}
		r, e := s.loadMatchRun(ctx, tx, current.TenantID, run)
		if e != nil {
			return e
		}
		c, e := s.loadMatchCohort(ctx, tx, current.TenantID, r.CohortID, false)
		if e != nil {
			return e
		}
		if _, e = s.allMatchSources(ctx, tx, current, c); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT t.sequence_no,s.inbox_id,encode(t.raw_sha256,'hex'),t.outcome,coalesce(t.target_key,''),t.reason_code,t.observed_at FROM fiscal.synthetic_match_trace t JOIN fiscal.synthetic_match_source s ON s.tenant_id=t.tenant_id AND s.cohort_id=t.cohort_id AND s.sequence_no=t.sequence_no WHERE t.tenant_id=$1 AND t.run_id=$2 AND t.sequence_no>$3 AND ($4='' OR t.outcome=$4) ORDER BY t.sequence_no LIMIT $5`, current.TenantID, run, after, outcome, limit+1)
		if e != nil {
			return e
		}
		for rows.Next() {
			var v SyntheticMatchTrace
			if e = rows.Scan(&v.Sequence, &v.InboxID, &v.RawSHA256, &v.Outcome, &v.TargetKey, &v.ReasonCode, &v.ObservedAt); e != nil {
				break
			}
			out.Items = append(out.Items, v)
		}
		rows.Close()
		if e != nil {
			return e
		}
		if e = rows.Err(); e != nil {
			return e
		}
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
			last := out.Items[len(out.Items)-1].Sequence
			out.NextSequence = &last
		}
		return nil
	})
	return out, e
}
