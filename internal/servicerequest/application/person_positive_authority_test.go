package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/servicerequest/application"
	"github.com/celikbros/kapsora/internal/servicerequest/domain"
)

func TestMemberOwnPersonCanCreateSubmitAndCancelRequest(t *testing.T) {
	f := newFixture(t)
	rc := f.rc()
	rc.App = identity.AppMember
	rc.PersonID = uuid.NullUUID{UUID: f.person, Valid: true}
	personGrant := []identity.Scope{{Type: identity.ScopePerson, ID: rc.PersonID}}
	rc.Permissions = map[string]struct{}{
		application.PermissionCreate: {}, application.PermissionSubmit: {},
		application.PermissionCancel: {},
	}
	rc.PermissionScopes = map[string][]identity.Scope{
		application.PermissionCreate: personGrant,
		application.PermissionSubmit: personGrant,
		application.PermissionCancel: personGrant,
	}
	ctx := context.Background()
	draft, err := f.svc.Create(ctx, rc, f.input())
	if err != nil || draft.Request.PersonID != f.person {
		t.Fatalf("member own-person create: person=%s err=%v", draft.Request.PersonID, err)
	}
	submitted, err := f.svc.Submit(ctx, rc, draft.Request.ID, nil, draft.Request.RowVersion)
	if err != nil || submitted.Request.Status != domain.StatusPendingReview {
		t.Fatalf("member own-person submit: status=%s err=%v", submitted.Request.Status, err)
	}
	cancelled, err := f.svc.Cancel(ctx, rc, submitted.Request.ID, application.ReasonInput{
		ReasonCode: "MEMBER_CANCEL", ExpectedVersion: submitted.Request.RowVersion,
	})
	if err != nil || cancelled.Request.Status != domain.StatusCancelled {
		t.Fatalf("member own-person cancel: status=%s err=%v", cancelled.Request.Status, err)
	}
}
