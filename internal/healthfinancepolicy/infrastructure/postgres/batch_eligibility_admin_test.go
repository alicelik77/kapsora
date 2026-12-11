package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestBatchEligibilitySavedPreviewValidatesPayerAndDomain(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_BATCH_PREVIEW")
	actor := policyCaller(h, tenant, "hf_batch_preview")
	svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	created, e := svc.CreateBatchEligibilitySchedule(ctx, actor, application.CreateBatchEligibilitySchedule{ReasonCode: "OPERATING_REQUIREMENT", Key: "batch-preview-key-001", Rules: []application.BatchEligibilityRule{}})
	if e != nil {
		t.Fatalf("create schedule: %v", e)
	}
	if _, e = svc.PreviewBatchEligibilitySchedule(ctx, actor, created.ScheduleID, uuid.New(), "2026-01-01", "HEALTH"); !errors.Is(e, application.ErrNotFound) {
		t.Fatalf("unknown payer preview: %v", e)
	}
	if _, e = svc.PreviewBatchEligibilitySchedule(ctx, actor, created.ScheduleID, uuid.Nil, "2026-01-01", "UNKNOWN"); !errors.Is(e, application.ErrInvalid) {
		t.Fatalf("unknown domain preview: %v", e)
	}
	v, e := svc.PreviewBatchEligibilitySchedule(ctx, actor, created.ScheduleID, uuid.Nil, "0001-01-01", "HEALTH")
	if e != nil || v.Origin != "STRICT_DEFAULT" || v.Grouping != application.BatchGroupingNone {
		t.Fatalf("strict saved preview: %+v %v", v, e)
	}
}
