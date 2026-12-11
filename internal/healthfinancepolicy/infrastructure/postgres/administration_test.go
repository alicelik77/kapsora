package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type denyReadPolicy struct{}

func TestPolicySQLIntegerBounds(t *testing.T) {
	for _, tc := range []struct {
		n, low, high int
		want         int32
		ok           bool
	}{
		{0, 0, 5000, 0, true},
		{5000, 0, 5000, 5000, true},
		{-1, 0, 5000, 0, false},
		{5001, 0, 5000, 0, false},
	} {
		got, ok := policyBoundedInt32(tc.n, tc.low, tc.high)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("bounded int %d in %d..%d = (%d, %t), want (%d, %t)", tc.n, tc.low, tc.high, got, ok, tc.want, tc.ok)
		}
	}
	for _, tc := range []struct {
		limit int
		want  int32
		ok    bool
	}{{1, 2, true}, {100, 101, true}, {0, 0, false}, {101, 0, false}} {
		got, err := policyPageSize(tc.limit)
		if got != tc.want || (err == nil) != tc.ok {
			t.Fatalf("page size %d = (%d, %v), want (%d, accepted=%t)", tc.limit, got, err, tc.want, tc.ok)
		}
	}
}

func (denyReadPolicy) CheckTx(context.Context, pgx.Tx, identity.RequestContext, string) error {
	return identity.ErrPermissionDenied
}

func TestAdministrationDiscoveryAndStoredPreview(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ADMIN_A")
	other := h.CreateTenant("HF_ADMIN_B")
	actor := policyCaller(h, tenant, "hf_admin_a")
	stranger := policyCaller(h, other, "hf_admin_b")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	ids := []uuid.UUID{}
	for i, value := range []string{"3", "5", "8"} {
		key := []string{"admin-content-key-001", "admin-content-key-002", "admin-content-key-003"}[i]
		result, err := svc.CreateContent(ctx, actor, policyContent(value, key))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, result.ContentVersionID)
	}
	page, err := svc.ListContents(ctx, actor, uuid.Nil, 2)
	if err != nil || len(page.Items) != 2 || page.NextCursor == uuid.Nil {
		t.Fatalf("first content page %+v %v", page, err)
	}
	second, err := svc.ListContents(ctx, actor, page.NextCursor, 2)
	if err != nil || len(second.Items) != 1 || second.NextCursor != uuid.Nil {
		t.Fatalf("second content page %+v %v", second, err)
	}
	for _, c := range append(page.Items, second.Items...) {
		if c.Record.TenantID != tenant || c.AuthorID != actor.Principal.ActorID {
			t.Fatalf("foreign or missing author: %+v", c)
		}
	}
	if _, err = svc.ReadContent(ctx, stranger, ids[0]); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("foreign content: %v", err)
	}
	proposal, err := svc.SubmitSchedule(ctx, actor, policySubmit(uuid.Nil, []application.IntervalInput{{ContentVersionID: ids[0], From: "2026-01-01", To: "2026-02-01"}, {ContentVersionID: ids[2], From: "2026-02-01"}}, "admin-submit-key-001"))
	if err != nil {
		t.Fatal(err)
	}
	view, err := svc.ReadSchedule(ctx, actor, proposal.ScheduleRevisionID)
	if err != nil || len(view.ContentAuthors) != 2 || view.ContentAuthors[0] != actor.Principal.ActorID {
		t.Fatalf("schedule authors %+v %v", view, err)
	}
	before, err := svc.PreviewSchedule(ctx, actor, proposal.ScheduleRevisionID, domain.Context{TenantID: tenant, BusinessDate: "2026-01-31", Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := svc.PreviewSchedule(ctx, actor, proposal.ScheduleRevisionID, domain.Context{TenantID: tenant, BusinessDate: "2026-02-01", Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(domain.Registry()) || len(after) != len(domain.Registry()) || before[0].Value.String() != "3" || after[0].Value.String() != "8" {
		t.Fatalf("half-open decisions %+v %+v", before, after)
	}
	if _, err = svc.PreviewSchedule(ctx, actor, proposal.ScheduleRevisionID, domain.Context{TenantID: tenant, PayerID: uuid.New(), BusinessDate: "2026-01-01", Currency: "TRY"}); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("missing payer: %v", err)
	}
	if _, err = svc.PreviewSchedule(ctx, stranger, proposal.ScheduleRevisionID, domain.Context{TenantID: other, BusinessDate: "2026-01-01", Currency: "TRY"}); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("foreign schedule: %v", err)
	}
	sp, err := svc.ListSchedules(ctx, actor, uuid.Nil, 1)
	if err != nil || len(sp.Items) != 1 || sp.Items[0].EntryCount != 2 {
		t.Fatalf("schedule page %+v %v", sp, err)
	}
	_, err = svc.SubmitSchedule(ctx, actor, policySubmit(uuid.Nil, nil, "admin-submit-key-002"))
	if err != nil {
		t.Fatal(err)
	}
	sp, err = svc.ListSchedules(ctx, actor, uuid.Nil, 1)
	if err != nil || sp.NextCursor == uuid.Nil {
		t.Fatalf("first schedule page %+v %v", sp, err)
	}
	sp, err = svc.ListSchedules(ctx, actor, sp.NextCursor, 1)
	if err != nil || len(sp.Items) != 1 || sp.NextCursor != uuid.Nil {
		t.Fatalf("second schedule page %+v %v", sp, err)
	}
	p1 := h.CreateTenantOrganization(tenant, "Policy Payer One", "PAYER")
	p2 := h.CreateTenantOrganization(tenant, "Policy Payer Two", "PAYER")
	h.CreateTenantOrganization(other, "Foreign Policy Payer", "PAYER")
	pp, err := svc.ListPayers(ctx, actor, uuid.Nil, 1)
	if err != nil || len(pp.Items) != 1 || pp.NextCursor == uuid.Nil {
		t.Fatalf("payer page %+v %v", pp, err)
	}
	pp2, err := svc.ListPayers(ctx, actor, pp.NextCursor, 1)
	if err != nil || len(pp2.Items) != 1 || pp2.NextCursor != uuid.Nil {
		t.Fatalf("payer continuation %+v %v", pp2, err)
	}
	seen := map[uuid.UUID]bool{pp.Items[0].ID: true, pp2.Items[0].ID: true}
	if !seen[p1] || !seen[p2] {
		t.Fatalf("payer scoping %+v %+v", pp, pp2)
	}
	denied := application.NewService(NewPublicationRepository(h.App, denyReadPolicy{}))
	if _, err = denied.ListContents(ctx, actor, uuid.Nil, 10); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("current read denied: %v", err)
	}
	if _, err = denied.ListSchedules(ctx, actor, uuid.Nil, 10); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("current schedule read denied: %v", err)
	}
	if _, err = denied.ListPayers(ctx, actor, uuid.Nil, 10); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("current payer read denied: %v", err)
	}
}
