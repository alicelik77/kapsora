package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/celikbros/kapsora/internal/servicerequest/application"
)

func TestCreatedDayAndCreatorSearchRespectRequestProviderScope(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	first := f.create(t)
	second := f.create(t)
	secondActor := f.h.CreateActor("second-request-clerk", "Second Clerk")
	f.h.AdminExec(`UPDATE service.service_request SET created_at='2026-06-14T22:30:00Z' WHERE id=$1`, first.Request.ID)
	f.h.AdminExec(`UPDATE service.service_request SET created_at='2026-06-15T21:30:00Z',created_by=$2 WHERE id=$1`, second.Request.ID, secondActor)
	day, _ := time.Parse(time.DateOnly, "2026-06-15")
	page, err := f.svc.List(ctx, f.providerRC(f.providerOr), application.ListFilter{CreatedDateFrom: &day, CreatedDateTo: &day})
	if err != nil || len(page.Items) != 1 || page.Items[0].Request.ID != first.Request.ID {
		t.Fatalf("tenant-local created day: %+v %v", page, err)
	}
	page, err = f.svc.List(ctx, f.providerRC(f.providerOr), application.ListFilter{CreatorID: &secondActor})
	if err != nil || len(page.Items) != 1 || page.Items[0].Request.ID != second.Request.ID {
		t.Fatalf("creator filter: %+v %v", page, err)
	}
	options, err := f.svc.ListCreators(ctx, f.providerRC(f.providerOr), "Clerk", "", 1)
	if err != nil || len(options.Items) != 1 || options.NextCursor == "" {
		t.Fatalf("first creator page: %+v %v", options, err)
	}
	next, err := f.svc.ListCreators(ctx, f.providerRC(f.providerOr), "Clerk", options.NextCursor, 1)
	if err != nil || len(next.Items) != 1 || next.Items[0].ActorID == options.Items[0].ActorID {
		t.Fatalf("second creator page: %+v %v", next, err)
	}
	selected, err := f.svc.ListCreators(ctx, f.providerRC(f.providerOr), secondActor.String(), "", 50)
	if err != nil || len(selected.Items) != 1 || selected.Items[0].ActorID != secondActor {
		t.Fatalf("selected creator by ID: %+v %v", selected, err)
	}
	foreign, err := f.svc.ListCreators(ctx, f.providerRC(f.otherOr), "", "", 50)
	if err != nil || len(foreign.Items) != 0 {
		t.Fatalf("foreign creator leaked: %+v %v", foreign, err)
	}
	foreign, err = f.svc.ListCreators(ctx, f.providerRC(f.otherOr), secondActor.String(), "", 50)
	if err != nil || len(foreign.Items) != 0 {
		t.Fatalf("foreign creator lookup by ID leaked: %+v %v", foreign, err)
	}
}
