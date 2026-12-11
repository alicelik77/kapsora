package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func financeReviewBaseline(t *testing.T, h *dbtest.Harness, tenant uuid.UUID, tuple application.FinanceActivationTuple) (*application.Service, identity.RequestContext, identity.RequestContext, application.ActivateFinanceFieldCommand) {
	t.Helper()
	maker := policyCaller(h, tenant, "finance_review_maker_"+uuid.NewString()[:8])
	checker := policyCaller(h, tenant, "finance_review_checker_"+uuid.NewString()[:8])
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	proposal, e := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "finance-submit-"+uuid.NewString()))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "finance-publish-"+uuid.NewString())); e != nil {
		t.Fatal(e)
	}
	in := application.FinanceActivationPreviewInput{FinanceActivationTuple: tuple, ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, e := s.PreviewFinanceActivation(ctx, checker, in)
	if e != nil || !preview.Ready {
		t.Fatalf("preview %+v %v", preview, e)
	}
	return s, maker, checker, application.ActivateFinanceFieldCommand{FinanceActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, Key: "finance-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"}
}

func TestFinanceActivationExactReplayTupleIsolationAndLaterHead(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_FINANCE_REVIEW")
	s, maker, checker, cmd := financeReviewBaseline(t, h, tenant, application.FinanceActivationTuple{FieldKey: domain.BatchDecisionThreshold, CurrencySelector: "TRY"})
	first, e := s.ActivateFinanceField(context.Background(), checker, cmd)
	if e != nil || first.ActivationID == uuid.Nil {
		t.Fatalf("activate %+v %v", first, e)
	}
	replay, e := s.ActivateFinanceField(context.Background(), checker, cmd)
	if e != nil || !replay.Replayed || replay.ActivationID != first.ActivationID {
		t.Fatalf("replay %+v %v", replay, e)
	}
	changed := cmd
	changed.ReasonCode = "CORRECT_CONFIGURATION"
	if _, e = s.ActivateFinanceField(context.Background(), checker, changed); !errors.Is(e, application.ErrKeyReused) {
		t.Fatalf("changed payload %v", e)
	}
	changed = cmd
	changed.Key = "finance-second-key-" + uuid.NewString()
	if _, e = s.ActivateFinanceField(context.Background(), checker, changed); !errors.Is(e, application.ErrFinanceAlreadyActive) {
		t.Fatalf("new key repeat %v", e)
	}
	items, e := s.ListFinanceActivations(context.Background(), checker)
	if e != nil || len(items) != 1 || items[0].CurrencySelector != "TRY" {
		t.Fatalf("list %+v %v", items, e)
	}
	usd := application.FinanceActivationPreviewInput{FinanceActivationTuple: application.FinanceActivationTuple{FieldKey: domain.BatchDecisionThreshold, CurrencySelector: "USD"}, ExpectedHeadID: cmd.ExpectedHeadID}
	preview, e := s.PreviewFinanceActivation(context.Background(), checker, usd)
	if e != nil || !preview.Ready || preview.Active {
		t.Fatalf("other currency %+v %v", preview, e)
	}
	other := h.CreateTenant("HF_FINANCE_REVIEW_OTHER")
	otherCaller := policyCaller(h, other, "finance_other_"+uuid.NewString()[:8])
	otherItems, e := s.ListFinanceActivations(context.Background(), otherCaller)
	if e != nil || len(otherItems) != 0 {
		t.Fatalf("tenant isolation %+v %v", otherItems, e)
	}
	later, e := s.SubmitSchedule(context.Background(), maker, policySubmit(cmd.ExpectedHeadID, nil, "finance-later-submit-"+uuid.NewString()))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(context.Background(), checker, policyPublish(later.ScheduleRevisionID, cmd.ExpectedHeadID, "finance-later-publish-"+uuid.NewString())); e != nil {
		t.Fatal(e)
	}
	replay, e = s.ActivateFinanceField(context.Background(), checker, cmd)
	if e != nil || !replay.Replayed || replay.ActivationID != first.ActivationID {
		t.Fatalf("later-head exact replay %+v %v", replay, e)
	}
	stale := usd
	if _, e = s.PreviewFinanceActivation(context.Background(), checker, stale); !errors.Is(e, application.ErrStale) {
		t.Fatalf("stale head %v", e)
	}
}
