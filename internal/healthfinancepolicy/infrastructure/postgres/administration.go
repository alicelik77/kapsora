package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// Construct a small SQL int directly after checking the financial policy bound.
// No potentially overflowing platform-int conversion is involved.
func policyBoundedInt32(n, low, high int) (int32, bool) {
	if n < low || n > high {
		return 0, false
	}
	var value int32
	for range n {
		value++
	}
	return value, true
}

func policyPageSize(limit int) (int32, error) {
	size, ok := policyBoundedInt32(limit, 1, 100)
	if !ok {
		return 0, application.ErrInvalid
	}
	return size + 1, nil
}

func (r *PublicationRepository) ReadContent(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (application.ContentView, error) {
	var out application.ContentView
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		c, err := loadContent(ctx, tx, rc.TenantID, id)
		if err == nil {
			out = application.ContentView{Record: c.record, AuthorID: c.author, SourceEvidence: c.sourceEvidence, SourceCoverage: application.SourceCoverage(c.sourceEvidence)}
		}
		return err
	})
	return out, err
}

func (r *PublicationRepository) ListContents(ctx context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (application.Page[application.ContentView], error) {
	out := application.Page[application.ContentView]{Items: []application.ContentView{}}
	pageSize, e := policyPageSize(limit)
	if e != nil {
		return out, e
	}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		ids, err := sqlcgen.New(tx).HealthFinancePolicyListContentIDs(ctx, sqlcgen.HealthFinancePolicyListContentIDsParams{TenantID: rc.TenantID, BeforeID: nullID(before), PageSize: pageSize})
		if err != nil {
			return err
		}
		more := len(ids) > limit
		if more {
			ids = ids[:limit]
		}
		for _, id := range ids {
			c, e := loadContent(ctx, tx, rc.TenantID, id)
			if e != nil {
				return e
			}
			out.Items = append(out.Items, application.ContentView{Record: c.record, AuthorID: c.author, SourceEvidence: c.sourceEvidence, SourceCoverage: application.SourceCoverage(c.sourceEvidence)})
		}
		if more {
			out.NextCursor = ids[len(ids)-1]
		}
		return nil
	})
	return out, err
}

func (r *PublicationRepository) ListSchedules(ctx context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (application.Page[application.ScheduleSummary], error) {
	out := application.Page[application.ScheduleSummary]{Items: []application.ScheduleSummary{}}
	pageSize, e := policyPageSize(limit)
	if e != nil {
		return out, e
	}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := sqlcgen.New(tx).HealthFinancePolicyListSchedules(ctx, sqlcgen.HealthFinancePolicyListSchedulesParams{TenantID: rc.TenantID, BeforeID: nullID(before), PageSize: pageSize})
		if err != nil {
			return err
		}
		for _, row := range rows {
			out.Items = append(out.Items, application.ScheduleSummary{ID: row.ID, ExpectedHeadID: row.ExpectedHeadID.UUID, AuthorID: row.CreatedBy, EntryCount: int(row.EntryCount), CreatedAt: row.CreatedAt, Published: row.Published})
		}
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
			out.NextCursor = out.Items[len(out.Items)-1].ID
		}
		return nil
	})
	return out, err
}

func (r *PublicationRepository) ListPayers(ctx context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (application.Page[application.PayerOption], error) {
	out := application.Page[application.PayerOption]{Items: []application.PayerOption{}}
	pageSize, e := policyPageSize(limit)
	if e != nil {
		return out, e
	}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := sqlcgen.New(tx).HealthFinancePolicyListPayers(ctx, sqlcgen.HealthFinancePolicyListPayersParams{TenantID: rc.TenantID, BeforeID: nullID(before), PageSize: pageSize})
		if err != nil {
			return err
		}
		for _, row := range rows {
			out.Items = append(out.Items, application.PayerOption{ID: row.ID, DisplayName: row.DisplayName})
		}
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
			out.NextCursor = out.Items[len(out.Items)-1].ID
		}
		return nil
	})
	return out, err
}

func (r *PublicationRepository) PreviewSchedule(ctx context.Context, rc identity.RequestContext, id uuid.UUID, c domain.Context) ([]domain.Decision, error) {
	var out []domain.Decision
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		if c.PayerID != uuid.Nil {
			if err := payerCurrent(ctx, tx, rc.TenantID, c.PayerID); err != nil {
				if errors.Is(err, application.ErrInvalid) {
					return application.ErrNotFound
				}
				return err
			}
		}
		view, _, err := loadSchedule(ctx, tx, rc.TenantID, id)
		if err != nil {
			return err
		}
		keys := make([]domain.Key, 0, len(domain.Registry()))
		for _, f := range domain.Registry() {
			keys = append(keys, f.Key)
		}
		out, err = application.Preview(view.Schedule, c, keys...)
		if err != nil {
			return application.ErrInvalid
		}
		return nil
	})
	return out, err
}
