package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestInvoiceActivationCommandParityReplayAndIsolation(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ACTIVATION_A")
	other := h.CreateTenant("HF_ACTIVATION_B")
	maker := policyCaller(h, tenant, "hf_activation_maker")
	publisher := policyCaller(h, tenant, "hf_activation_publisher")
	foreign := policyCaller(h, other, "hf_activation_foreign")
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	proposal, err := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "activation-submit-key-001"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishSchedule(ctx, publisher, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "activation-publish-key-001")); err != nil {
		t.Fatal(err)
	}
	in := application.ActivationPreviewInput{ActivationTuple: application.ActivationTuple{FieldKey: domain.InvoiceRequiresImage, CheckingCurrency: "TRY"}, ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, err := s.PreviewInvoiceActivation(ctx, publisher, in)
	if err != nil || !preview.Ready || preview.LegacyValue != "true" || preview.LegacySource.Status != application.Absent || preview.CoverageDatePartitions != 1 {
		t.Fatalf("default parity preview: %+v %v", preview, err)
	}
	command := application.ActivateInvoiceFieldCommand{ActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, Key: "activation-command-key-001", ReasonCode: "OPERATING_REQUIREMENT"}
	if _, err = s.ActivateInvoiceField(ctx, maker, command); !errors.Is(err, application.ErrMakerCheckerSame) {
		t.Fatalf("maker activation: %v", err)
	}
	if items, err := s.ListInvoiceActivations(ctx, foreign); err != nil || len(items) != 0 {
		t.Fatalf("foreign activations: %+v %v", items, err)
	}
	// Any grouped source change invalidates the review, even when its normalized
	// invoice value is still the default.
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json) VALUES($1,'billing.batch_max_invoices','500'::jsonb)`, tenant)
	if _, err = s.ActivateInvoiceField(ctx, publisher, command); !errors.Is(err, application.ErrReviewStale) {
		t.Fatalf("stale source review: %v", err)
	}
	preview, err = s.PreviewInvoiceActivation(ctx, publisher, in)
	if err != nil || !preview.Ready || preview.ReviewFingerprint == command.ReviewFingerprint {
		t.Fatalf("fresh review: %+v %v", preview, err)
	}
	command.ReviewFingerprint = preview.ReviewFingerprint
	out, err := s.ActivateInvoiceField(ctx, publisher, command)
	if err != nil || out.ActivationID == uuid.Nil || out.Replayed {
		t.Fatalf("activate: %+v %v", out, err)
	}
	if items, err := s.ListInvoiceActivations(ctx, publisher); err != nil || len(items) != 1 || items[0].ActivationID != out.ActivationID {
		t.Fatalf("activation list: %+v %v", items, err)
	}
	if _, err = s.ActivateInvoiceField(ctx, publisher, application.ActivateInvoiceFieldCommand{ActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, Key: "activation-command-key-002", ReasonCode: "OPERATING_REQUIREMENT"}); !errors.Is(err, application.ErrAlreadyActive) {
		t.Fatalf("different command active tuple: %v", err)
	}
	later, err := s.SubmitSchedule(ctx, maker, policySubmit(proposal.ScheduleRevisionID, nil, "activation-submit-key-002"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishSchedule(ctx, publisher, policyPublish(later.ScheduleRevisionID, proposal.ScheduleRevisionID, "activation-publish-key-002")); err != nil {
		t.Fatal(err)
	}
	replay, err := s.ActivateInvoiceField(ctx, publisher, command)
	if err != nil || !replay.Replayed || replay.ActivationID != out.ActivationID || replay.HeadRevisionID != proposal.ScheduleRevisionID {
		t.Fatalf("later-head replay: %+v %v", replay, err)
	}
	changed := command
	changed.ReasonCode = "CORRECT_CONFIGURATION"
	if _, err = s.ActivateInvoiceField(ctx, publisher, changed); !errors.Is(err, application.ErrKeyReused) {
		t.Fatalf("changed key: %v", err)
	}
	var count int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_invoice_activation WHERE tenant_id=$1`, tenant).Scan(&count); err != nil || count != 1 {
		t.Fatalf("activation rows: %d %v", count, err)
	}
}
