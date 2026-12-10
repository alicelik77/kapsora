package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/matching"
	"github.com/celikbros/kapsora/internal/identity"
)

const matchChunkSize = 50

func (s *SyntheticMatchService) Run(ctx context.Context, rc identity.RequestContext, cohort uuid.UUID, expected int64) (out SyntheticMatchRun, err error) {
	if s == nil || !s.enabled() {
		return out, ErrSyntheticMatchUnavailable
	}
	if cohort == uuid.Nil || expected < 1 {
		return out, ErrInvalid
	}
	owner := uuid.New()
	var c SyntheticMatchCohort
	var enrolled []matchEnrolled
	var targets []matching.Target
	var mappings []matching.ProviderMapping
	err = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, uuid.Nil)
		if e != nil {
			return e
		}
		c, e = s.loadMatchCohort(ctx, tx, current.TenantID, cohort, true)
		if e != nil {
			return e
		}
		if e = activeProvider(ctx, tx, current.TenantID, c.ProviderOrganizationID); e != nil {
			return ErrSyntheticMatchUnavailable
		}
		enrolled, e = s.allMatchSources(ctx, tx, current, c)
		if e != nil {
			return e
		}
		if len(enrolled) != c.SourceCount || c.State == "OPEN" {
			return ErrSyntheticMatchConflict
		}
		targets, mappings, e = s.frozenMatchTargets(ctx, tx, current, c)
		if e != nil {
			return e
		}
		var id uuid.UUID
		var status string
		var until *time.Time
		e = tx.QueryRow(ctx, `SELECT id,status,lease_until FROM fiscal.synthetic_match_run WHERE tenant_id=$1 AND cohort_id=$2 AND manifest_sha256=decode($3,'hex') AND target_set_sha256=decode($4,'hex') AND policy_version=$5 FOR UPDATE`, current.TenantID, cohort, c.ManifestSHA256, c.TargetSetSHA256, c.PolicyVersion).Scan(&id, &status, &until)
		if e == nil {
			if status == "COMPLETE" {
				out, e = s.loadMatchRun(ctx, tx, current.TenantID, id)
				return e
			}
			if status != "ACTIVE" {
				return ErrSyntheticMatchConflict
			}
			if c.RowVersion != expected {
				return ErrVersion
			}
			if until != nil && time.Now().Before(*until) {
				return ErrSyntheticMatchBusy
			}
		} else if !errors.Is(e, pgx.ErrNoRows) {
			return e
		} else {
			if c.RowVersion != expected {
				return ErrVersion
			}
			if c.State != "SEALED" {
				return ErrSyntheticMatchConflict
			}
			e = tx.QueryRow(ctx, `INSERT INTO fiscal.synthetic_match_run(tenant_id,cohort_id,manifest_sha256,target_set_sha256,policy_version,started_by) VALUES($1,$2,decode($3,'hex'),decode($4,'hex'),$5,$6) RETURNING id`, current.TenantID, cohort, c.ManifestSHA256, c.TargetSetSHA256, c.PolicyVersion, current.Principal.ActorID).Scan(&id)
			if e != nil {
				return e
			}
		}
		_, e = tx.Exec(ctx, `UPDATE fiscal.synthetic_match_run SET lease_owner=$3,lease_until=clock_timestamp()+interval '5 minutes' WHERE tenant_id=$1 AND id=$2`, current.TenantID, id, owner)
		if e != nil {
			return e
		}
		out, e = s.loadMatchRun(ctx, tx, current.TenantID, id)
		return e
	})
	if err != nil || out.Status == "COMPLETE" {
		return out, err
	}
	defer func() {
		if err == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.inbox.transaction(cleanupCtx, rc, func(tx pgx.Tx) error {
			_, releaseErr := tx.Exec(cleanupCtx, `UPDATE fiscal.synthetic_match_run SET lease_owner=NULL,lease_until=NULL WHERE tenant_id=$1 AND id=$2 AND status='ACTIVE' AND lease_owner=$3`, rc.TenantID, out.ID, owner)
			return releaseErr
		})
	}()
	_, info, err := matching.GenerateScenario(c.ScenarioKey)
	if err != nil || info.ManifestSHA256 != c.ManifestSHA256 || info.TargetSetSHA256 != c.TargetSetSHA256 {
		return out, ErrSyntheticMatchConflict
	}
	sources := make([]matching.Source, len(enrolled))
	for i, v := range enrolled {
		if i != v.sequence {
			return out, ErrSyntheticMatchConflict
		}
		raw, e := s.inbox.source.FiscalSourceOpenBytes(ctx, rc, v.documentID, 2<<20)
		if e != nil {
			return out, ErrSource
		}
		h := sha256.Sum256(raw)
		if hex.EncodeToString(h[:]) != v.hash {
			return out, ErrSource
		}
		parsed, e := matching.ParseSource(v.key, raw)
		if e != nil {
			return out, ErrSyntheticMatchConflict
		}
		sources[i] = parsed
	}
	if err = matching.ValidateCohort(sources, targets, mappings); err != nil {
		return out, ErrSyntheticMatchConflict
	}
	decisions := matching.Evaluate(sources, targets, mappings)
	for start := out.NextSequence; start < len(decisions); start += matchChunkSize {
		end := min(start+matchChunkSize, len(decisions))
		err = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
			current, e := s.currentMatch(ctx, tx, rc, c.ProviderOrganizationID)
			if e != nil {
				return e
			}
			fresh, e := s.loadMatchCohort(ctx, tx, current.TenantID, cohort, true)
			if e != nil {
				return e
			}
			if fresh.State != "SEALED" || fresh.ManifestSHA256 != c.ManifestSHA256 || fresh.TargetSetSHA256 != c.TargetSetSHA256 {
				return ErrSyntheticMatchConflict
			}
			if _, e = s.allMatchSources(ctx, tx, current, fresh); e != nil {
				return e
			}
			if _, _, e = s.frozenMatchTargets(ctx, tx, current, fresh); e != nil {
				return e
			}
			var next int
			var status string
			var lease uuid.UUID
			e = tx.QueryRow(ctx, `SELECT next_sequence,status,lease_owner FROM fiscal.synthetic_match_run WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, current.TenantID, out.ID).Scan(&next, &status, &lease)
			if e != nil {
				return e
			}
			if status != "ACTIVE" || lease != owner || next != start {
				return ErrSyntheticMatchBusy
			}
			counts := map[string]int{}
			for i := start; i < end; i++ {
				d := decisions[i]
				v := enrolled[i]
				_, e = tx.Exec(ctx, `INSERT INTO fiscal.synthetic_match_trace(tenant_id,cohort_id,run_id,sequence_no,raw_sha256,outcome,target_key,reason_code) VALUES($1,$2,$3,$4,decode($5,'hex'),$6,$7,$8)`, current.TenantID, cohort, out.ID, i, v.hash, d.Outcome, nullableCode(d.TargetID), d.ReasonCode)
				if e != nil {
					return e
				}
				counts[d.Outcome]++
			}
			_, e = tx.Exec(ctx, `UPDATE fiscal.synthetic_match_run SET next_sequence=$3,matched_count=matched_count+$4,ambiguous_count=ambiguous_count+$5,unknown_provider_count=unknown_provider_count+$6,unmatched_count=unmatched_count+$7,invalid_source_count=invalid_source_count+$8,lease_until=clock_timestamp()+interval '5 minutes' WHERE tenant_id=$1 AND id=$2`, current.TenantID, out.ID, end, counts[matching.Matched], counts[matching.Ambiguous], counts[matching.UnknownProvider], counts[matching.Unmatched], counts[matching.InvalidSource])
			return e
		})
		if err != nil {
			return out, err
		}
	}
	err = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.currentMatch(ctx, tx, rc, c.ProviderOrganizationID)
		if e != nil {
			return e
		}
		fresh, e := s.loadMatchCohort(ctx, tx, current.TenantID, cohort, true)
		if e != nil {
			return e
		}
		if fresh.State != "SEALED" || fresh.ManifestSHA256 != c.ManifestSHA256 || fresh.TargetSetSHA256 != c.TargetSetSHA256 {
			return ErrSyntheticMatchConflict
		}
		if _, e = s.allMatchSources(ctx, tx, current, fresh); e != nil {
			return e
		}
		if _, _, e = s.frozenMatchTargets(ctx, tx, current, fresh); e != nil {
			return e
		}
		var next, traceCount int
		var lease uuid.UUID
		e = tx.QueryRow(ctx, `SELECT next_sequence,lease_owner FROM fiscal.synthetic_match_run WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, current.TenantID, out.ID).Scan(&next, &lease)
		if e != nil {
			return e
		}
		if lease != owner || next != len(decisions) {
			return ErrSyntheticMatchBusy
		}
		e = tx.QueryRow(ctx, `SELECT count(*) FROM fiscal.synthetic_match_trace WHERE tenant_id=$1 AND run_id=$2`, current.TenantID, out.ID).Scan(&traceCount)
		if e != nil {
			return e
		}
		if traceCount != len(decisions) {
			return ErrSyntheticMatchConflict
		}
		_, e = tx.Exec(ctx, `UPDATE fiscal.synthetic_match_run SET status='COMPLETE',completed_at=clock_timestamp(),lease_owner=NULL,lease_until=NULL WHERE tenant_id=$1 AND id=$2`, current.TenantID, out.ID)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE fiscal.synthetic_match_cohort SET state='COMPLETE',completed_at=clock_timestamp(),row_version=row_version+1 WHERE tenant_id=$1 AND id=$2`, current.TenantID, cohort)
		if e != nil {
			return e
		}
		out, e = s.loadMatchRun(ctx, tx, current.TenantID, out.ID)
		return e
	})
	return out, err
}
