package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
)

func TestPersonBoundaryOnAuthorizationEvidence(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ownedRequest := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	foreignRequest := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	owned := f.authorize(t, ownedRequest, "person-owned")
	foreign := f.authorize(t, foreignRequest, "person-foreign")
	otherPerson := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person (tenant_id, id, first_name, last_name, normalized_name)
		VALUES ($1, $2, 'Other', 'Member', 'other member')`, f.tenant, otherPerson)
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, foreignRequest, otherPerson)

	member := f.rc()
	member.App = identity.AppMember
	member.PersonID = uuid.NullUUID{UUID: f.person, Valid: true}
	member.Scopes = []identity.Scope{{Type: identity.ScopePerson, ID: member.PersonID}}
	for permission := range member.Permissions {
		member.PermissionScopes[permission] = member.Scopes
	}
	if _, err := f.svc.Get(ctx, member, owned.Authorization.ID); err != nil {
		t.Fatalf("member own authorization: %v", err)
	}
	if _, err := f.svc.Get(ctx, member, foreign.Authorization.ID); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("member foreign authorization: %v", err)
	}
	page, err := f.svc.List(ctx, member, application.AuthorizationFilter{Limit: 1})
	if err != nil || len(page.Items) != 1 || page.Items[0].Authorization.ID != owned.Authorization.ID || page.NextCursor != "" {
		t.Fatalf("member page leaked foreign row or cursor: %+v, %v", page, err)
	}
	page, err = f.svc.List(ctx, member, application.AuthorizationFilter{RequestID: &foreignRequest})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("member foreign request filter: %+v, %v", page, err)
	}
	member.PersonID = uuid.NullUUID{}
	if _, err := f.svc.Get(ctx, member, owned.Authorization.ID); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("unbound member authorization: %v", err)
	}
	page, err = f.svc.List(ctx, member, application.AuthorizationFilter{})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("unbound member page: %+v, %v", page, err)
	}

	// A PERSON grant plus an unrelated non-PERSON permission cannot widen this read.
	any := member
	any.App = identity.AppAny
	any.PersonID = uuid.NullUUID{UUID: f.person, Valid: true}
	any.NonPersonPermissions = map[string]struct{}{application.PermissionRedeem: {}}
	if _, err := f.svc.Get(ctx, any, foreign.Authorization.ID); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("mixed grants, wrong read permission: %v", err)
	}
	any.NonPersonPermissions[application.PermissionRequestRead] = struct{}{}
	any.PermissionScopes[application.PermissionRequestRead] = []identity.Scope{{Type: "TENANT"}}
	if _, err := f.svc.Get(ctx, any, foreign.Authorization.ID); err != nil {
		t.Fatalf("mixed grants, independent read permission: %v", err)
	}
}

func TestPersonBoundaryOnAuthorizationWritesAndFulfilmentEvidence(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	request := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "2"})
	auth := f.authorize(t, request, "person-write-foreign")
	fulfilment := f.record(t, auth.Authorization.ID, auth.Items[0].ID, "1")
	issued, err := f.svc.IssueVoucher(ctx, f.rc(), application.IssueVoucherInput{AuthorizationID: auth.Authorization.ID})
	if err != nil {
		t.Fatal(err)
	}
	otherPerson := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person (tenant_id, id, first_name, last_name, normalized_name)
		VALUES ($1, $2, 'Other', 'Member', 'other member')`, f.tenant, otherPerson)
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, request, otherPerson)
	member := f.rc()
	member.App = identity.AppMember
	member.PersonID = uuid.NullUUID{UUID: f.person, Valid: true}
	member.Scopes = []identity.Scope{{Type: identity.ScopePerson, ID: member.PersonID}}
	for permission := range member.Permissions {
		member.PermissionScopes[permission] = member.Scopes
	}
	if _, err := f.svc.GetFulfilment(ctx, member, fulfilment.Fulfilment.ID); !errors.Is(err, application.ErrFulfilmentNotFound) {
		t.Fatalf("foreign fulfilment detail: %v", err)
	}
	page, err := f.svc.ListFulfilments(ctx, member, application.FulfilmentFilter{AuthorizationID: &auth.Authorization.ID})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("foreign fulfilment list: %+v, %v", page, err)
	}
	if _, err := f.svc.IssueVoucher(ctx, member, application.IssueVoucherInput{AuthorizationID: auth.Authorization.ID}); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("foreign voucher issue: %v", err)
	}
	if _, err := f.svc.RedeemVoucher(ctx, member, application.RedeemVoucherInput{
		Token: issued.Token, PerformedAt: testNow, Items: items(auth.Items[0].ID, "1"),
	}); !errors.Is(err, application.ErrVoucherNotFound) {
		t.Fatalf("foreign voucher redemption: %v", err)
	}
	if _, err := f.svc.RecordFulfilment(ctx, member, application.NewFulfilmentInput{
		AuthorizationID: auth.Authorization.ID, PerformedAt: testNow, Items: items(auth.Items[0].ID, "1"),
	}); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("foreign fulfilment record: %v", err)
	}
	if _, err := f.svc.Extend(ctx, member, auth.Authorization.ID, application.ExtendInput{
		ValidTo: testNow.Add(48 * time.Hour), ReasonCode: "TEST", ExpectedVersion: auth.Authorization.RowVersion,
	}); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("foreign authorization extend: %v", err)
	}
	if _, err := f.svc.Create(ctx, member, application.NewAuthorizationInput{
		RequestID: request, ValidTo: testNow.Add(24 * time.Hour), IdempotencyKey: "person-foreign-create",
	}); !errors.Is(err, application.ErrRequestNotFound) {
		t.Fatalf("foreign authorization create: %v", err)
	}
	any := member
	any.App = identity.AppAny
	any.NonPersonPermissions = map[string]struct{}{application.PermissionRequestRead: {}}
	if _, err := f.svc.Extend(ctx, any, auth.Authorization.ID, application.ExtendInput{
		ValidTo: testNow.Add(48 * time.Hour), ReasonCode: "TEST", ExpectedVersion: auth.Authorization.RowVersion,
	}); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("mixed grants, wrong write permission: %v", err)
	}
	any.NonPersonPermissions[application.PermissionManage] = struct{}{}
	any.PermissionScopes[application.PermissionManage] = []identity.Scope{{Type: "TENANT"}}
	if _, err := f.svc.Extend(ctx, any, auth.Authorization.ID, application.ExtendInput{
		ValidTo: testNow.Add(48 * time.Hour), ReasonCode: "TEST", ExpectedVersion: auth.Authorization.RowVersion,
	}); err != nil {
		t.Fatalf("mixed grants, independent manage permission: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM service.authorization WHERE tenant_id=$1`, f.tenant); n != 1 {
		t.Fatalf("foreign create changed authorization count: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM service.fulfilment WHERE tenant_id=$1`, f.tenant); n != 1 {
		t.Fatalf("foreign writes changed fulfilment count: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM service.voucher WHERE tenant_id=$1 AND status='ISSUED'`, f.tenant); n != 1 {
		t.Fatalf("foreign redemption changed voucher state: %d", n)
	}
}

func TestInternalAuthorizationWrappersHonorOwningPermission(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	request := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	auth := f.authorize(t, request, "wrapper-owner")
	issued, err := f.svc.IssueVoucher(ctx, f.rc(), application.IssueVoucherInput{AuthorizationID: auth.Authorization.ID})
	if err != nil {
		t.Fatal(err)
	}
	otherPerson := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person (tenant_id, id, first_name, last_name, normalized_name)
		VALUES ($1, $2, 'Other', 'Member', 'other member')`, f.tenant, otherPerson)
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, request, otherPerson)
	staff := f.rc()
	staff.App = identity.AppAny
	staff.PersonID = uuid.NullUUID{UUID: f.person, Valid: true}
	staff.Scopes = []identity.Scope{{Type: identity.ScopePerson, ID: staff.PersonID}}
	for permission := range staff.Permissions {
		staff.PermissionScopes[permission] = staff.Scopes
	}
	staff.Permissions["health.case.manage"] = struct{}{}
	staff.Permissions["accommodation.booking.manage"] = struct{}{}
	staff.PermissionScopes["health.case.manage"] = []identity.Scope{{Type: "TENANT"}}
	staff.PermissionScopes["accommodation.booking.manage"] = []identity.Scope{{Type: "TENANT"}}
	staff.NonPersonPermissions = map[string]struct{}{"health.case.manage": {}, "accommodation.booking.manage": {}}
	replay := application.NewAuthorizationInput{
		RequestID: request, ValidTo: testNow.Add(24 * time.Hour), IdempotencyKey: "wrapper-owner",
	}
	if _, err := f.svc.Create(ctx, staff, replay); !errors.Is(err, application.ErrAuthorizationNotFound) {
		t.Fatalf("public create widened by outer health permission: %v", err)
	}
	if view, err := f.svc.CreateDelegated(ctx, staff, replay, "health.case.manage"); err != nil || view.Authorization.ID != auth.Authorization.ID {
		t.Fatalf("health delegated create replay: id=%s, err=%v", view.Authorization.ID, err)
	}
	run := func(fn func(context.Context, pgx.Tx) error) error {
		return db.WithTenantTx(ctx, f.pool, db.TenantContext{TenantID: f.tenant}, fn)
	}
	if err := run(func(ctx context.Context, tx pgx.Tx) error {
		return f.svc.ExtendValidityInTx(ctx, tx, staff, auth.Authorization.ID,
			testNow.Add(48*time.Hour), "STAY_EXTENSION", "health.case.manage")
	}); err != nil {
		t.Fatalf("health staff extend with independent grant: %v", err)
	}
	if err := run(func(ctx context.Context, tx pgx.Tx) error {
		_, err := f.svc.RedeemToken(ctx, tx, staff, application.RedeemTokenInput{
			Token: issued.Token, AuthorizationID: auth.Authorization.ID, RedeemedAt: testNow,
		}, "accommodation.booking.manage")
		return err
	}); err != nil {
		t.Fatalf("desk redeem with independent grant: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM service.voucher WHERE tenant_id=$1 AND status='REDEEMED'`, f.tenant); n != 1 {
		t.Fatalf("desk redemption did not persist: %d", n)
	}
	if err := run(func(ctx context.Context, tx pgx.Tx) error {
		_, err := f.svc.IssueVoucherInTx(ctx, tx, staff,
			application.IssueVoucherInput{AuthorizationID: auth.Authorization.ID},
			"accommodation.booking.create", "accommodation.booking.manage")
		return err
	}); err != nil {
		t.Fatalf("booking voucher issue with independent grant: %v", err)
	}
	if err := run(func(ctx context.Context, tx pgx.Tx) error {
		_, _, err := f.svc.RecordAndCompleteInTx(ctx, tx, staff,
			application.NewFulfilmentInput{
				AuthorizationID: auth.Authorization.ID, PerformedAt: testNow,
				Items: items(auth.Items[0].ID, "1"),
			}, "accommodation.booking.manage")
		return err
	}); err != nil {
		t.Fatalf("desk fulfilment with independent grant: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM service.fulfilment WHERE tenant_id=$1 AND status='COMPLETED'`, f.tenant); n != 1 {
		t.Fatalf("desk fulfilment did not persist: %d", n)
	}
}
