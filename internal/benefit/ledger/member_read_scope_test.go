package ledger_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/benefit/ledger"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestMemberEntitlementReadsFollowAccountLineage(t *testing.T) {
	f := newFixture(t)
	f.ensureAccounts(t, f.principalEnrollment)
	f.ensureAccounts(t, f.dependantEnrollment)
	ctx := context.Background()
	principalOnly := f.account(t, f.principalEnrollment, defStandard)
	principalShared := f.account(t, f.principalEnrollment, defShared)
	dependantOwn := f.account(t, f.dependantEnrollment, defStandard)
	rc := f.rc(f.requester)
	rc.App = identity.AppMember
	rc.PersonID = uuid.NullUUID{UUID: f.dependantPerson, Valid: true}
	rc.EntitlementReadUnrestricted = false

	for _, id := range []uuid.UUID{dependantOwn, principalShared} {
		if _, err := f.svc.GetAccount(ctx, rc, id); err != nil {
			t.Fatalf("accessible account %s: %v", id, err)
		}
		if page, err := f.svc.ListLedger(ctx, rc, id, "", 10); err != nil || len(page.Items) == 0 {
			t.Fatalf("accessible ledger %s: page=%+v err=%v", id, page, err)
		}
	}
	for _, id := range []uuid.UUID{principalOnly, uuid.New()} {
		if _, err := f.svc.GetAccount(ctx, rc, id); !errors.Is(err, ledger.ErrAccountNotFound) {
			t.Fatalf("inaccessible account %s: %v", id, err)
		}
		if _, err := f.svc.ListLedger(ctx, rc, id, "", 10); !errors.Is(err, ledger.ErrAccountNotFound) {
			t.Fatalf("inaccessible ledger %s: %v", id, err)
		}
	}
	forgedCapability := rc
	forgedCapability.EntitlementReadUnrestricted = true
	if _, err := f.svc.GetAccount(ctx, forgedCapability, principalOnly); !errors.Is(err, ledger.ErrAccountNotFound) {
		t.Fatalf("member app with unrestricted flag: %v", err)
	}
	for _, id := range []uuid.UUID{f.principalPerson, uuid.New()} {
		if _, err := f.svc.ListPersonEntitlements(ctx, rc, id, asOf); !errors.Is(err, ledger.ErrNotFound) {
			t.Fatalf("inaccessible person %s: %v", id, err)
		}
	}
	if accounts, err := f.svc.ListPersonEntitlements(ctx, rc, f.dependantPerson, asOf); err != nil || len(accounts) != 4 {
		t.Fatalf("own entitlements: count=%d err=%v", len(accounts), err)
	}

	// Historical detail and ledger reads use enrollment lineage, not today's period.
	f.h.AdminExec(`UPDATE benefit.entitlement_account
		SET benefit_period = daterange('2024-01-01', '2025-01-01', '[)')
		WHERE tenant_id = $1 AND id = $2`, f.tenant, principalShared)
	if _, err := f.svc.GetAccount(ctx, rc, principalShared); err != nil {
		t.Fatalf("historical shared detail: %v", err)
	}
	if _, err := f.svc.ListLedger(ctx, rc, principalShared, "", 10); err != nil {
		t.Fatalf("historical shared ledger: %v", err)
	}

	unbound := rc
	unbound.PersonID = uuid.NullUUID{}
	if _, err := f.svc.GetAccount(ctx, unbound, dependantOwn); !errors.Is(err, ledger.ErrAccountNotFound) {
		t.Fatalf("unbound member account: %v", err)
	}
	if _, err := f.svc.ListPersonEntitlements(ctx, unbound, f.dependantPerson, asOf); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("unbound member person: %v", err)
	}
}

func TestMemberAdjustmentListFiltersBeforePaging(t *testing.T) {
	f := newFixture(t)
	f.ensureAccounts(t, f.principalEnrollment)
	f.ensureAccounts(t, f.dependantEnrollment)
	ctx := context.Background()
	principalOnly := f.account(t, f.principalEnrollment, defStandard)
	principalShared := f.account(t, f.principalEnrollment, defShared)
	dependantOwn := f.account(t, f.dependantEnrollment, defStandard)
	create := func(id uuid.UUID) uuid.UUID {
		t.Helper()
		a, err := f.svc.CreateAdjustment(ctx, f.rc(f.requester), id, ledger.NewAdjustmentInput{Delta: qty(t, "1"), ReasonCode: "TEST"})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	first := create(dependantOwn)
	create(principalOnly)
	second := create(principalShared)
	rc := f.rc(f.requester)
	rc.App = identity.AppMember
	rc.PersonID = uuid.NullUUID{UUID: f.dependantPerson, Valid: true}
	rc.EntitlementReadUnrestricted = false
	page, err := f.svc.ListAdjustments(ctx, rc, ledger.AdjustmentFilter{Limit: 1})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != second || page.NextCursor == "" {
		t.Fatalf("first member page: %+v err=%v", page, err)
	}
	page, err = f.svc.ListAdjustments(ctx, rc, ledger.AdjustmentFilter{Limit: 1, Cursor: page.NextCursor})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != first || page.NextCursor != "" {
		t.Fatalf("second member page: %+v err=%v", page, err)
	}
	operator := f.rc(f.requester)
	page, err = f.svc.ListAdjustments(ctx, operator, ledger.AdjustmentFilter{})
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("operator adjustments: count=%d err=%v", len(page.Items), err)
	}
}
