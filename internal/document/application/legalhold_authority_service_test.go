package application_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/document/application"
)

func TestLegalHoldUsesItsOwnObjectScopeOnPlaceReleaseAndReceipt(t *testing.T) {
	f := newFixture(t)
	owner, foreign := f.scopedRC(f.organization), f.scopedRC(f.other)
	doc := f.upload(t, owner, []byte("provider legal hold"), application.NewUploadInput{})
	if _, err := f.svc.PutLegalHold(t.Context(), foreign, application.NewLegalHoldInput{
		ObjectID: &doc.Object.ID, Reason: "scope test",
	}); !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("foreign place = %v, want hidden object", err)
	}
	hold, err := f.svc.PutLegalHold(t.Context(), owner, application.NewLegalHoldInput{
		ObjectID: &doc.Object.ID, Reason: "scope test",
	})
	if err != nil {
		t.Fatalf("owner place: %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), foreign, hold.ID, 99); !errors.Is(err, application.ErrHoldNotFound) {
		t.Fatalf("foreign release disclosed status/version: %v", err)
	}
	if _, err := f.svc.StoredReceiptLegalHold(t.Context(), foreign, hold.ID); !errors.Is(err, application.ErrHoldNotFound) {
		t.Fatalf("foreign receipt found hold: %v", err)
	}
	if _, err := f.svc.StoredReceiptLegalHold(t.Context(), owner, hold.ID); err != nil {
		t.Fatalf("owner receipt: %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), owner, hold.ID, hold.RowVersion); err != nil {
		t.Fatalf("owner release: %v", err)
	}
	if _, err := f.svc.StoredReceiptLegalHold(t.Context(), owner, hold.ID); err != nil {
		t.Fatalf("released placement receipt lost stored target: %v", err)
	}

	tenantDoc := f.upload(t, f.rc(), []byte("tenant legal hold"), application.NewUploadInput{})
	tenantHold, err := f.svc.PutLegalHold(t.Context(), foreign, application.NewLegalHoldInput{
		ObjectID: &tenantDoc.Object.ID, Reason: "tenant owned",
	})
	if err != nil {
		t.Fatalf("organization grant on tenant-owned object: %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), foreign, tenantHold.ID, tenantHold.RowVersion); err != nil {
		t.Fatalf("organization release on tenant-owned object: %v", err)
	}
}

func TestLegalHoldPreservesTenantPersonAggregateAndMultiTarget(t *testing.T) {
	f := newFixture(t)
	person := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person (tenant_id, id, first_name, last_name, normalized_name)
		VALUES ($1, $2, 'Legal', 'Hold', 'legal hold')`, f.tenant, person)
	rc := f.rc()
	personHold, err := f.svc.PutLegalHold(t.Context(), rc, application.NewLegalHoldInput{
		PersonID: &person, Reason: "person hold",
	})
	if err != nil {
		t.Fatalf("tenant person hold: %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), rc, personHold.ID, personHold.RowVersion); err != nil {
		t.Fatalf("tenant person release: %v", err)
	}
	aggregate := uuid.New()
	aggregateHold, err := f.svc.PutLegalHold(t.Context(), rc, application.NewLegalHoldInput{
		AggregateType: "SERVICE_REQUEST", AggregateID: &aggregate, Reason: "aggregate hold",
	})
	if err != nil {
		t.Fatalf("tenant aggregate hold: %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), rc, aggregateHold.ID, aggregateHold.RowVersion); err != nil {
		t.Fatalf("tenant aggregate release: %v", err)
	}
	// An organization grant cannot infer person ownership from the tenant row alone.
	org := f.scopedRC(f.organization)
	_, err = f.svc.PutLegalHold(t.Context(), org, application.NewLegalHoldInput{
		PersonID: &person, Reason: "scoped person",
	})
	if !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("unowned scoped person place = %v", err)
	}
	_, err = f.svc.PutLegalHold(t.Context(), org, application.NewLegalHoldInput{
		AggregateType: "SERVICE_REQUEST", AggregateID: &aggregate, Reason: "scoped aggregate",
	})
	if !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("unowned scoped aggregate place = %v", err)
	}
	doc := f.upload(t, f.scopedRC(f.organization), []byte("multiple hold targets"), application.NewUploadInput{})
	_, err = f.svc.PutLegalHold(t.Context(), f.scopedRC(f.organization), application.NewLegalHoldInput{
		ObjectID: &doc.Object.ID, PersonID: &person,
		AggregateType: "SERVICE_REQUEST", AggregateID: &aggregate, Reason: "multiple targets",
	})
	if !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("unowned multi-target place = %v", err)
	}
}
