package healthpg

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func (Repository) ResolveBatchGroupingSources(ctx context.Context, tx pgx.Tx, tenantID, providerID uuid.UUID, refs []application.BatchGroupingSourceRef, lock bool) ([]application.BatchGroupingSource, error) {
	out := make([]application.BatchGroupingSource, len(refs))
	q := sqlcgen.New(tx)
	type key struct {
		kind string
		id   uuid.UUID
	}
	sources := map[key]application.BatchGroupingSource{}
	keys := make([]key, 0)
	caseIDs := map[uuid.UUID]bool{}
	for _, ref := range refs {
		if ref.CaseID != uuid.Nil {
			caseIDs[ref.CaseID] = true
		}
		if ref.SourceType == "INPATIENT_STAY" && ref.SourceID != uuid.Nil {
			k := key{"INPATIENT_STAY", ref.SourceID}
			if _, ok := sources[k]; !ok {
				sources[k] = application.BatchGroupingSource{}
				keys = append(keys, k)
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].id.String() < keys[j].id.String() })
	stayIDs := make([]uuid.UUID, 0, len(keys))
	for _, k := range keys {
		stayIDs = append(stayIDs, k.id)
	}
	if len(stayIDs) > 0 {
		if lock {
			rows, err := q.LockBatchGroupingStaysSet(ctx, sqlcgen.LockBatchGroupingStaysSetParams{TenantID: tenantID, StayIds: stayIDs})
			if err != nil {
				return nil, fmt.Errorf("health: lock grouping stays: %w", err)
			}
			for _, r := range rows {
				if r.ProviderOrganizationID == providerID {
					sources[key{"INPATIENT_STAY", r.ID}] = application.BatchGroupingSource{CaseID: r.CaseID, SourceID: r.ID, SourceType: "INPATIENT_STAY", SourceRowVersion: r.RowVersion, Status: "KNOWN"}
				}
			}
		} else {
			rows, err := q.ListBatchGroupingStaysSet(ctx, sqlcgen.ListBatchGroupingStaysSetParams{TenantID: tenantID, StayIds: stayIDs})
			if err != nil {
				return nil, fmt.Errorf("health: grouping stays: %w", err)
			}
			for _, r := range rows {
				if r.ProviderOrganizationID == providerID {
					sources[key{"INPATIENT_STAY", r.ID}] = application.BatchGroupingSource{CaseID: r.CaseID, SourceID: r.ID, SourceType: "INPATIENT_STAY", SourceRowVersion: r.RowVersion, Status: "KNOWN"}
				}
			}
		}
	}
	cases := make([]uuid.UUID, 0, len(caseIDs))
	for id := range caseIDs {
		cases = append(cases, id)
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].String() < cases[j].String() })
	caseRows := map[uuid.UUID]application.BatchGroupingSource{}
	if len(cases) > 0 {
		if lock {
			rows, err := q.LockBatchGroupingCasesSet(ctx, sqlcgen.LockBatchGroupingCasesSetParams{TenantID: tenantID, CaseIds: cases})
			if err != nil {
				return nil, fmt.Errorf("health: lock grouping cases: %w", err)
			}
			for _, r := range rows {
				if r.ProviderOrganizationID.Valid && r.ProviderOrganizationID.UUID == providerID {
					caseRows[r.ID] = application.BatchGroupingSource{CaseID: r.ID, CaseType: r.CaseType, CaseRowVersion: r.RowVersion, Status: "KNOWN"}
				}
			}
		} else {
			rows, err := q.ListBatchGroupingCasesSet(ctx, sqlcgen.ListBatchGroupingCasesSetParams{TenantID: tenantID, CaseIds: cases})
			if err != nil {
				return nil, fmt.Errorf("health: grouping cases: %w", err)
			}
			for _, r := range rows {
				if r.ProviderOrganizationID.Valid && r.ProviderOrganizationID.UUID == providerID {
					caseRows[r.ID] = application.BatchGroupingSource{CaseID: r.ID, CaseType: r.CaseType, CaseRowVersion: r.RowVersion, Status: "KNOWN"}
				}
			}
		}
	}
	for i, ref := range refs {
		out[i] = application.BatchGroupingSource{CaseID: ref.CaseID, SourceID: ref.SourceID, SourceType: ref.SourceType, Status: "UNSUPPORTED"}
		caseRow, ok := caseRows[ref.CaseID]
		if !ok {
			continue
		}
		switch ref.SourceType {
		case "HEALTH_CASE":
			if ref.SourceID != ref.CaseID {
				continue
			}
			out[i].CaseType = caseRow.CaseType
			out[i].CaseRowVersion = caseRow.CaseRowVersion
			out[i].SourceRowVersion = caseRow.CaseRowVersion
			out[i].Status = "KNOWN"
		case "INPATIENT_STAY":
			stay, ok := sources[key{"INPATIENT_STAY", ref.SourceID}]
			if !ok || stay.Status != "KNOWN" || stay.CaseID != ref.CaseID || caseRow.CaseType != "INPATIENT" {
				continue
			}
			out[i].CaseType = caseRow.CaseType
			out[i].CaseRowVersion = caseRow.CaseRowVersion
			out[i].SourceRowVersion = stay.SourceRowVersion
			out[i].Status = "KNOWN"
		}
	}
	return out, nil
}
