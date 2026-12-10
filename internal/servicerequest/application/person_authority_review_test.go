package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/servicerequest/application"
	"github.com/celikbros/kapsora/internal/servicerequest/domain"
)

// A resolved member context must remain person-bound even if its permission map or
// non-person authority map is accidentally populated with broader grants. These are
// application checks as well as HTTP checks because inpatient callers use CreateInTx.
func TestMemberAppRequestAuthorityRemainsPersonBound(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	foreign := f.create(t)

	member := f.rc()
	member.App = identity.AppMember
	member.PersonID = uuid.NullUUID{UUID: uuid.New(), Valid: true}
	member.Scopes = []identity.Scope{{Type: identity.ScopePerson, ID: member.PersonID}}
	for permission := range member.Permissions {
		member.PermissionScopes[permission] = member.Scopes
	}
	member.NonPersonPermissions = map[string]struct{}{
		application.PermissionRead: {}, application.PermissionCreate: {},
		application.PermissionSubmit: {}, application.PermissionCancel: {},
		application.PermissionReview: {},
	}
	countRequests := func() int {
		t.Helper()
		ctx, cancel := f.h.Ctx()
		defer cancel()
		var count int
		if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM service.service_request WHERE tenant_id=$1`,
			f.tenant).Scan(&count); err != nil {
			t.Fatalf("count service requests: %v", err)
		}
		return count
	}
	beforeCount := countRequests()

	if _, err := f.svc.Get(ctx, member, foreign.Request.ID); err == nil {
		t.Fatal("member app read another person's request despite forged broad authority")
	}
	page, err := f.svc.List(ctx, member, application.ListFilter{})
	if err != nil {
		t.Fatalf("list member requests: %v", err)
	}
	if len(page.Items) != 0 {
		t.Fatalf("member app listed %d foreign requests", len(page.Items))
	}
	if _, err := f.svc.ListVersions(ctx, member, foreign.Request.ID); err == nil {
		t.Fatal("member app listed another person's request versions")
	}
	if _, err := f.svc.GetVersion(ctx, member, foreign.Request.ID, 1); err == nil {
		t.Fatal("member app read another person's request version")
	}
	if _, err := f.svc.GetStatusHistory(ctx, member, foreign.Request.ID); err == nil {
		t.Fatal("member app read another person's request history")
	}
	if _, err := f.svc.Create(ctx, member, f.input()); err == nil {
		t.Fatal("member app created a request for another person")
	}
	if _, err := f.svc.Patch(ctx, member, foreign.Request.ID, application.PatchInput{
		ServiceDate: &foreign.Request.ServiceDate, ExpectedVersion: foreign.Request.RowVersion,
	}); err == nil {
		t.Fatal("member app patched another person's request")
	}
	if _, err := f.svc.ReplaceItems(ctx, member, foreign.Request.ID, []domain.ItemInput{{
		ServiceDefinitionID: f.definition.String(), RequestedQuantity: "1", UnitType: "SESSION",
	}}, foreign.Request.RowVersion); err == nil {
		t.Fatal("member app replaced another person's request items")
	}
	if _, err := f.svc.Submit(ctx, member, foreign.Request.ID, nil, foreign.Request.RowVersion); err == nil {
		t.Fatal("member app submitted another person's request")
	}
	if _, err := f.svc.Cancel(ctx, member, foreign.Request.ID, application.ReasonInput{
		ReasonCode: "MEMBER_CANCEL", ExpectedVersion: foreign.Request.RowVersion,
	}); err == nil {
		t.Fatal("member app cancelled another person's request")
	}
	current, err := f.svc.Get(ctx, f.rc(), foreign.Request.ID)
	if err != nil {
		t.Fatalf("reload foreign request: %v", err)
	}
	if current.Request.RowVersion != foreign.Request.RowVersion || current.Request.Status != foreign.Request.Status {
		t.Fatal("denied member commands changed the foreign request")
	}
	if got := countRequests(); got != beforeCount {
		t.Fatalf("denied member commands changed request count from %d to %d", beforeCount, got)
	}
}

// AppAny combines grants, but an unrelated non-PERSON read grant only widens reads.
// It cannot serve as create or submit authority for the same foreign person.
func TestAppAnyRequestAuthorityIsOperationSpecific(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	foreign := f.create(t)

	mixed := f.rc()
	mixed.App = identity.AppAny
	mixed.PersonID = uuid.NullUUID{UUID: uuid.New(), Valid: true}
	mixed.Scopes = []identity.Scope{{Type: identity.ScopePerson, ID: mixed.PersonID}}
	for permission := range mixed.Permissions {
		mixed.PermissionScopes[permission] = mixed.Scopes
	}
	mixed.PermissionScopes[application.PermissionRead] = []identity.Scope{{Type: "TENANT"}}
	mixed.NonPersonPermissions = map[string]struct{}{application.PermissionRead: {}}

	if _, err := f.svc.Get(ctx, mixed, foreign.Request.ID); err != nil {
		t.Fatalf("non-PERSON read grant should read the request: %v", err)
	}
	if _, err := f.svc.Create(ctx, mixed, f.input()); err == nil {
		t.Fatal("non-PERSON read grant widened create authority")
	}
	if _, err := f.svc.Submit(ctx, mixed, foreign.Request.ID, nil, foreign.Request.RowVersion); err == nil {
		t.Fatal("non-PERSON read grant widened submit authority")
	}
	current, err := f.svc.Get(ctx, f.rc(), foreign.Request.ID)
	if err != nil {
		t.Fatalf("reload request: %v", err)
	}
	if current.Request.RowVersion != foreign.Request.RowVersion || current.Request.Status != foreign.Request.Status {
		t.Fatal("denied commands changed the request")
	}
}
