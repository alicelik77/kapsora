package postgres

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

// Activation proves the original legacy pair. Each tenant can then publish its
// own count pair without changing the other tenant's runtime authority.
func TestBatchCountRuntimeDistinctTenantsAfterActivation(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	type tenantCase struct {
		tenant           uuid.UUID
		minimum, maximum int
	}
	cases := []tenantCase{
		{h.CreateTenant("HF_COUNT_DISTINCT_A"), 2, 4},
		{h.CreateTenant("HF_COUNT_DISTINCT_B"), 3, 5},
	}
	for _, tc := range cases {
		maker := policyCaller(h, tc.tenant, "count_distinct_maker_"+uuid.NewString()[:8])
		checker := policyCaller(h, tc.tenant, "count_distinct_checker_"+uuid.NewString()[:8])
		svc := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
		initial, err := svc.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "count-distinct-initial-"+uuid.NewString()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = svc.PublishSchedule(ctx, checker, policyPublish(initial.ScheduleRevisionID, uuid.Nil, "count-distinct-publish-"+uuid.NewString())); err != nil {
			t.Fatal(err)
		}
		preview, err := svc.PreviewBatchCountActivation(ctx, checker, application.BatchCountActivationPreviewInput{ExpectedHeadID: initial.ScheduleRevisionID})
		if err != nil || !preview.Ready {
			t.Fatalf("tenant %s parity %+v %v", tc.tenant, preview, err)
		}
		if _, err = svc.ActivateBatchCounts(ctx, checker, application.ActivateBatchCountsCommand{
			BatchCountActivationPreviewInput: application.BatchCountActivationPreviewInput{ExpectedHeadID: initial.ScheduleRevisionID},
			ReviewFingerprint:                preview.ReviewFingerprint, Key: "count-distinct-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		}); err != nil {
			t.Fatal(err)
		}
		minContent, err := svc.CreateContent(ctx, maker, application.CreateContentCommand{
			Content: application.ContentInput{Key: domain.BatchMinInvoices, Scope: domain.Tenant, Value: strconv.Itoa(tc.minimum)},
			Key:     "count-distinct-min-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatal(err)
		}
		maxContent, err := svc.CreateContent(ctx, maker, application.CreateContentCommand{
			Content: application.ContentInput{Key: domain.BatchMaxInvoices, Scope: domain.Tenant, Value: strconv.Itoa(tc.maximum)},
			Key:     "count-distinct-max-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT",
		})
		if err != nil {
			t.Fatal(err)
		}
		later, err := svc.SubmitSchedule(ctx, maker, policySubmit(initial.ScheduleRevisionID, []application.IntervalInput{
			{ContentVersionID: minContent.ContentVersionID, From: "0001-01-01"},
			{ContentVersionID: maxContent.ContentVersionID, From: "0001-01-01"},
		}, "count-distinct-next-"+uuid.NewString()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = svc.PublishSchedule(ctx, checker, policyPublish(later.ScheduleRevisionID, initial.ScheduleRevisionID, "count-distinct-next-publish-"+uuid.NewString())); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range cases {
		err := h.AppTx(tc.tenant, func(ctx context.Context, tx pgx.Tx) error {
			got, err := (BatchCountPolicyResolver{}).ResolveBatchCounts(ctx, application.BatchCountDecisionRequest{
				Tx: tx, TenantID: tc.tenant, BatchID: uuid.New(), PeriodFrom: time.Date(2026, 3, 17, 0, 0, 0, 0, time.UTC),
			})
			if err != nil {
				return err
			}
			if !got.Active || got.Minimum != tc.minimum || got.Maximum != tc.maximum {
				t.Errorf("tenant %s count decision: %+v", tc.tenant, got)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
