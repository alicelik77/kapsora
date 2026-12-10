package application_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/authorization/application"
	authorizationpg "github.com/celikbros/kapsora/internal/authorization/infrastructure/postgres"
)

// Both initial lookups must miss before either caller may insert. Later lookups are
// real, so the losing caller exercises unique-conflict recovery instead of pre-read.
type sameKeyRaceRepository struct {
	application.Repository
	initialLookups atomic.Int32
	ready          chan struct{}
}

func (r *sameKeyRaceRepository) GetAuthorizationByKey(ctx context.Context, tx pgx.Tx,
	tenantID uuid.UUID, key string,
) (application.AuthorizationRecord, error) {
	if n := r.initialLookups.Add(1); n <= 2 {
		if n == 2 {
			close(r.ready)
		}
		select {
		case <-r.ready:
			return application.AuthorizationRecord{}, application.ErrAuthorizationNotFound
		case <-ctx.Done():
			return application.AuthorizationRecord{}, ctx.Err()
		}
	}
	return r.Repository.GetAuthorizationByKey(ctx, tx, tenantID, key)
}

func TestAuthorizationKeyCannotSelectDifferentApprovedRequest(t *testing.T) {
	f := newFixture(t)
	first := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	second := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	view := f.authorize(t, first, "source-bound-key")
	before := f.balances(t, f.physioAccount)

	_, err := f.svc.Create(context.Background(), f.rc(), application.NewAuthorizationInput{
		RequestID: second, ValidTo: testNow.Add(24 * time.Hour),
		IdempotencyKey: "source-bound-key",
	})
	if !errors.Is(err, application.ErrRequestNotFound) {
		t.Fatalf("different source replay = %v, want request not found", err)
	}
	if n := f.count(t, `SELECT count(*) FROM service.authorization WHERE tenant_id=$1`, f.tenant); n != 1 {
		t.Fatalf("different source created %d authorizations", n)
	}
	if after := f.balances(t, f.physioAccount); after.Total.Cmp(before.Total) != 0 ||
		after.Available.Cmp(before.Available) != 0 ||
		after.Reserved.Cmp(before.Reserved) != 0 ||
		after.Consumed.Cmp(before.Consumed) != 0 ||
		after.Expired.Cmp(before.Expired) != 0 {
		t.Fatalf("different source moved entitlement: before=%+v after=%+v", before, after)
	}
	if replay, err := f.svc.Create(context.Background(), f.rc(), application.NewAuthorizationInput{
		RequestID: first, ValidTo: testNow.Add(24 * time.Hour),
		IdempotencyKey: "source-bound-key",
	}); err != nil || replay.Authorization.ID != view.Authorization.ID {
		t.Fatalf("same source replay: id=%s err=%v", replay.Authorization.ID, err)
	}
}

func TestAuthorizationUniqueConflictRecoveryCannotSelectDifferentRequest(t *testing.T) {
	f := newFixture(t)
	first := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	second := f.seedRequest(t, f.providerOr, line{f.physioDefinition, "1"})
	before := f.balances(t, f.physioAccount)
	repo := &sameKeyRaceRepository{Repository: authorizationpg.New(), ready: make(chan struct{})}
	svc, err := application.New(application.Deps{
		Pool: f.pool, Repo: repo, Audit: auditpg.New(), Now: func() time.Time { return testNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		requestID uuid.UUID
		view      application.AuthorizationView
		err       error
	}
	results := make(chan result, 2)
	for _, requestID := range []uuid.UUID{first, second} {
		go func(requestID uuid.UUID) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			view, err := svc.Create(ctx, f.rc(), application.NewAuthorizationInput{
				RequestID: requestID, ValidTo: testNow.Add(24 * time.Hour),
				IdempotencyKey: "forced-conflict-source-bound-key",
			})
			results <- result{requestID: requestID, view: view, err: err}
		}(requestID)
	}
	succeeded, denied := 0, 0
	for range 2 {
		out := <-results
		switch {
		case out.err == nil:
			succeeded++
			if out.view.Authorization.RequestID != out.requestID {
				t.Fatal("unique conflict returned another request's authorization")
			}
		case errors.Is(out.err, application.ErrRequestNotFound):
			denied++
		default:
			t.Fatalf("unique conflict result for %s: %v", out.requestID, out.err)
		}
	}
	if succeeded != 1 || denied != 1 || repo.initialLookups.Load() < 3 {
		t.Fatalf("unique conflict: succeeded=%d denied=%d lookups=%d", succeeded, denied,
			repo.initialLookups.Load())
	}
	if n := f.count(t, `SELECT count(*) FROM service.authorization WHERE tenant_id=$1`, f.tenant); n != 1 {
		t.Fatalf("unique conflict created %d authorizations", n)
	}
	if n := f.count(t, `SELECT count(*) FROM benefit.entitlement_reservation WHERE tenant_id=$1`, f.tenant); n != 1 {
		t.Fatalf("unique conflict created %d reservations", n)
	}
	after := f.balances(t, f.physioAccount)
	if after.Reserved.Sub(before.Reserved).String() != "1" {
		t.Fatalf("unique conflict reserved delta=%s, want 1", after.Reserved.Sub(before.Reserved))
	}
}
