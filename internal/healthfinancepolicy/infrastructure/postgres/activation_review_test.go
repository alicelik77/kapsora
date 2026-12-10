package postgres

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identitydomain "github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func activationBaseline(t *testing.T, h *dbtest.Harness, maker, publisher identity.RequestContext) (*application.Service, application.ActivationPreviewInput, application.ActivationPreview) {
	t.Helper()
	ctx := context.Background()
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	proposal, err := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "review-baseline-submit"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishSchedule(ctx, publisher, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "review-baseline-publish")); err != nil {
		t.Fatal(err)
	}
	in := application.ActivationPreviewInput{ActivationTuple: application.ActivationTuple{FieldKey: domain.InvoiceRequiresImage, CheckingCurrency: "TRY"}, ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, err := s.PreviewInvoiceActivation(ctx, publisher, in)
	if err != nil || !preview.Ready {
		t.Fatalf("baseline preview: %+v %v", preview, err)
	}
	return s, in, preview
}

func activationCommand(in application.ActivationPreviewInput, preview application.ActivationPreview) application.ActivateInvoiceFieldCommand {
	return application.ActivateInvoiceFieldCommand{ActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, Key: "review-activation-command", ReasonCode: "OPERATING_REQUIREMENT"}
}

func TestInvoiceActivationAuditFailureRollsBackRowAndReceipt(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ACT_REVIEW_AUDIT")
	maker := policyCaller(h, tenant, "hf_review_audit_maker")
	publisher := policyCaller(h, tenant, "hf_review_audit_publisher")
	_, in, preview := activationBaseline(t, h, maker, publisher)
	cmd := activationCommand(in, preview)
	bad := application.NewService(NewPublicationRepository(h.App, allowPolicy{}, failAudit{}))
	if _, err := bad.ActivateInvoiceField(context.Background(), publisher, cmd); err == nil {
		t.Fatal("activation unexpectedly committed with a failed audit")
	}
	var rows, receipts int
	if err := h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM platform.health_finance_policy_invoice_activation WHERE tenant_id=$1`, tenant).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if err := h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM platform.health_finance_policy_command_receipt WHERE tenant_id=$1 AND operation_code='invoice.activate'`, tenant).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || receipts != 0 {
		t.Fatalf("failed audit left activation=%d receipt=%d", rows, receipts)
	}
	good := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	if out, err := good.ActivateInvoiceField(context.Background(), publisher, cmd); err != nil || out.ActivationID == uuid.Nil || out.Replayed {
		t.Fatalf("retry after audit rollback: %+v %v", out, err)
	}
}

func TestInvoiceActivationReplayRequiresCurrentIdentityAuthority(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ACT_REVIEW_AUTH")
	maker := policyCaller(h, tenant, "hf_review_auth_maker")
	publisher := policyCaller(h, tenant, "hf_review_auth_publisher")
	_, in, preview := activationBaseline(t, h, maker, publisher)
	var role uuid.UUID
	ctx := context.Background()
	if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'HF_ACT_REVIEW','HF activation review') RETURNING id`, tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES ($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.publish')`, tenant, role)
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type) VALUES($1,$2,$3,'TENANT')`, tenant, publisher.MembershipID, role)
	publisher.SessionID = "hf-activation-review-session"
	publisher.ClientType = identity.ClientBrowser
	publisher.App = identity.AppBackoffice
	hash := identitydomain.TokenHash(publisher.SessionID)
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until) VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`, hash, publisher.Principal.ActorID, tenant)
	s := application.NewService(NewPublicationRepository(h.App, identitypg.NewHealthFinancePolicyAuthority(30*time.Minute)))
	cmd := activationCommand(in, preview)
	first, err := s.ActivateInvoiceField(ctx, publisher, cmd)
	if err != nil || first.ActivationID == uuid.Nil {
		t.Fatalf("authorized activation: %+v %v", first, err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, hash)
	if _, err := s.ActivateInvoiceField(ctx, publisher, cmd); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("stale step-up replay: %v", err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, hash)
	h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='health_finance_policy.read'`, tenant, role)
	if _, err := s.ActivateInvoiceField(ctx, publisher, cmd); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("read-revoked replay: %v", err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'health_finance_policy.read')`, tenant, role)
	h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1`, hash)
	if _, err := s.ActivateInvoiceField(ctx, publisher, cmd); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("revoked session replay: %v", err)
	}
}

func TestInvoiceActivationRacesLaterPublication(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ACT_REVIEW_RACE")
	maker := policyCaller(h, tenant, "hf_review_race_maker")
	publisher := policyCaller(h, tenant, "hf_review_race_publisher")
	s, in, preview := activationBaseline(t, h, maker, publisher)
	later, err := s.SubmitSchedule(context.Background(), maker, policySubmit(in.ExpectedHeadID, nil, "review-later-submit"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := activationCommand(in, preview)
	start := make(chan struct{})
	var wg sync.WaitGroup
	var activationErr, publicationErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, activationErr = s.ActivateInvoiceField(context.Background(), publisher, cmd)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, publicationErr = s.PublishSchedule(context.Background(), publisher, policyPublish(later.ScheduleRevisionID, in.ExpectedHeadID, "review-later-publish"))
	}()
	close(start)
	wg.Wait()
	if publicationErr != nil {
		t.Fatalf("later publication: %v", publicationErr)
	}
	if activationErr != nil && !errors.Is(activationErr, application.ErrStale) {
		t.Fatalf("activation race: %v", activationErr)
	}
	var rows int
	if err := h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM platform.health_finance_policy_invoice_activation WHERE tenant_id=$1 AND checked_schedule_id=$2`, tenant, in.ExpectedHeadID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if activationErr == nil && rows != 1 || activationErr != nil && rows != 0 {
		t.Fatalf("activation result=%v rows=%d", activationErr, rows)
	}
}

type snapshotBarrierTx struct {
	pgx.Tx
	captured chan struct{}
	resume   <-chan struct{}
}

func (tx snapshotBarrierTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	row := tx.Tx.QueryRow(ctx, sql, args...)
	if strings.Contains(sql, "legacy_settings") && strings.Contains(sql, "invoice_activation") {
		return snapshotBarrierRow{Row: row, captured: tx.captured, resume: tx.resume}
	}
	return row
}

type snapshotBarrierRow struct {
	pgx.Row
	captured chan struct{}
	resume   <-chan struct{}
}

func (row snapshotBarrierRow) Scan(dest ...any) error {
	err := row.Row.Scan(dest...)
	if err == nil {
		close(row.captured)
		<-row.resume
	}
	return err
}

func TestInvoiceDecisionKeepsCapturedAuthorityAndLegacyValue(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ACT_REVIEW_SNAPSHOT")
	maker := policyCaller(h, tenant, "hf_review_snapshot_maker")
	publisher := policyCaller(h, tenant, "hf_review_snapshot_publisher")
	s, in, preview := activationBaseline(t, h, maker, publisher)
	captured := make(chan struct{})
	resume := make(chan struct{})
	result := make(chan struct {
		decision application.InvoiceDecision
		err      error
	}, 1)
	go func() {
		var decision application.InvoiceDecision
		err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			var e error
			decision, e = (InvoicePolicyResolver{}).ResolveInvoice(ctx, application.InvoiceDecisionRequest{
				Tx: snapshotBarrierTx{Tx: tx, captured: captured, resume: resume}, TenantID: tenant,
				InvoiceID: uuid.New(), BusinessDate: "2026-10-12", Currency: "TRY",
			})
			return e
		})
		result <- struct {
			decision application.InvoiceDecision
			err      error
		}{decision, err}
	}()
	select {
	case <-captured:
	case <-time.After(10 * time.Second):
		close(resume)
		t.Fatal("invoice snapshot was not captured")
	}
	if _, err := s.ActivateInvoiceField(context.Background(), publisher, activationCommand(in, preview)); err != nil {
		close(resume)
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO platform.tenant_setting(tenant_id,setting_key,value_json) VALUES($1,'billing.invoice_requires_image','false'::jsonb)`, tenant)
	close(resume)
	select {
	case got := <-result:
		if got.err != nil || !got.decision.RequiresImage || got.decision.ImageFrom.Authority != "legacy" || got.decision.ImageFrom.Origin != "application_default" || got.decision.ImageFrom.ActivationID != uuid.Nil {
			t.Fatalf("captured legacy decision: %+v %v", got.decision, got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("invoice decision did not finish")
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		decision, err := (InvoicePolicyResolver{}).ResolveInvoice(ctx, application.InvoiceDecisionRequest{
			Tx: tx, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-10-12", Currency: "TRY",
		})
		if err != nil {
			return err
		}
		if decision.ImageFrom.Authority != "policy" || decision.ImageFrom.ActivationID == uuid.Nil || !decision.RequiresImage {
			t.Fatalf("subsequent policy decision: %+v", decision)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestInvoiceDecisionHydratesCapturedPublishedHead(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_ACT_REVIEW_HEAD")
	maker := policyCaller(h, tenant, "hf_review_head_maker")
	publisher := policyCaller(h, tenant, "hf_review_head_publisher")
	s, in, preview := activationBaseline(t, h, maker, publisher)
	activated, err := s.ActivateInvoiceField(context.Background(), publisher, activationCommand(in, preview))
	if err != nil {
		t.Fatal(err)
	}
	changed, err := s.CreateContent(context.Background(), maker, application.CreateContentCommand{
		Content: application.ContentInput{Key: domain.InvoiceRequiresImage, Scope: domain.Tenant, Value: "false"},
		Key:     "review-head-content", ReasonCode: "OPERATING_REQUIREMENT",
	})
	if err != nil {
		t.Fatal(err)
	}
	later, err := s.SubmitSchedule(context.Background(), maker, policySubmit(in.ExpectedHeadID,
		[]application.IntervalInput{{ContentVersionID: changed.ContentVersionID, From: "0001-01-01"}}, "review-head-submit"))
	if err != nil {
		t.Fatal(err)
	}
	captured := make(chan struct{})
	resume := make(chan struct{})
	result := make(chan struct {
		decision application.InvoiceDecision
		err      error
	}, 1)
	go func() {
		var decision application.InvoiceDecision
		err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
			var e error
			decision, e = (InvoicePolicyResolver{}).ResolveInvoice(ctx, application.InvoiceDecisionRequest{
				Tx: snapshotBarrierTx{Tx: tx, captured: captured, resume: resume}, TenantID: tenant,
				InvoiceID: uuid.New(), BusinessDate: "2026-10-12", Currency: "TRY",
			})
			return e
		})
		result <- struct {
			decision application.InvoiceDecision
			err      error
		}{decision, err}
	}()
	select {
	case <-captured:
	case <-time.After(10 * time.Second):
		close(resume)
		t.Fatal("invoice snapshot was not captured")
	}
	if _, err := s.PublishSchedule(context.Background(), publisher,
		policyPublish(later.ScheduleRevisionID, in.ExpectedHeadID, "review-head-publish")); err != nil {
		close(resume)
		t.Fatal(err)
	}
	close(resume)
	select {
	case got := <-result:
		if got.err != nil || !got.decision.RequiresImage || got.decision.ImageFrom.Authority != "policy" || got.decision.ImageFrom.ActivationID != activated.ActivationID || got.decision.ImageFrom.ScheduleID != in.ExpectedHeadID || got.decision.ImageFrom.Origin != "application_default" {
			t.Fatalf("captured published head: %+v %v", got.decision, got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("invoice decision did not finish")
	}
	if err := h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		decision, err := (InvoicePolicyResolver{}).ResolveInvoice(ctx, application.InvoiceDecisionRequest{
			Tx: tx, TenantID: tenant, InvoiceID: uuid.New(), BusinessDate: "2026-10-12", Currency: "TRY",
		})
		if err != nil {
			return err
		}
		if decision.RequiresImage || decision.ImageFrom.ScheduleID != later.ScheduleRevisionID || decision.ImageFrom.ContentID != changed.ContentVersionID {
			t.Fatalf("new published head: %+v", decision)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
