package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestAdmissionRuntimeInactiveAndSnapshotError(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_RUNTIME_INACTIVE")
	h.AdminExec(`UPDATE platform.tenant SET default_time_zone='Local' WHERE id=$1`, tenant)
	input := application.AdmissionDecisionRequest{
		TenantID:    tenant,
		AdmissionAt: time.Date(2026, 3, 17, 12, 0, 0, 0, time.UTC),
		Now:         time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC),
	}
	if _, err := (AdmissionPolicyResolver{}).ResolveAdmission(context.Background(), input); !errors.Is(err, application.ErrAdmissionConfiguration) {
		t.Fatalf("missing transaction: %v", err)
	}
	err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		input.Tx = tx
		decision, err := (AdmissionPolicyResolver{}).ResolveAdmission(ctx, input)
		if err != nil || decision.Active {
			t.Fatalf("inactive invalid zone/head should not block legacy: %+v, %v", decision, err)
		}
		failed := input
		failed.Tx = &failingHeadTx{Tx: tx, failHead: true}
		_, err = (AdmissionPolicyResolver{}).ResolveAdmission(ctx, failed)
		if err == nil || errors.Is(err, application.ErrAdmissionConfiguration) {
			t.Fatalf("database failure must remain distinct: %v", err)
		}
		return err
	})
	if err == nil || errors.Is(err, application.ErrAdmissionConfiguration) {
		t.Fatalf("SQL fault became inactive fallback: %v", err)
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		input.Tx = tx
		_, err := (AdmissionPolicyResolver{}).ResolveAdmission(cancelled, input)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled context: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	input.TenantID = uuid.Nil
	if _, err := (AdmissionPolicyResolver{}).ResolveAdmission(context.Background(), input); !errors.Is(err, application.ErrAdmissionConfiguration) {
		t.Fatalf("nil tenant: %v", err)
	}
}
