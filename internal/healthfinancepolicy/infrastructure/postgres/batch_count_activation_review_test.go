package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identitydomain "github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func countReviewBaseline(t *testing.T, h *dbtest.Harness, tenant uuid.UUID) (*application.Service, identity.RequestContext, identity.RequestContext, application.ActivateBatchCountsCommand) {
	t.Helper()
	maker := policyCaller(h, tenant, "count_review_maker_"+uuid.NewString()[:8])
	checker := policyCaller(h, tenant, "count_review_checker_"+uuid.NewString()[:8])
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	proposal, e := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "count-review-submit-"+uuid.NewString()))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "count-review-publish-"+uuid.NewString())); e != nil {
		t.Fatal(e)
	}
	in := application.BatchCountActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, e := s.PreviewBatchCountActivation(ctx, checker, in)
	if e != nil || !preview.Ready {
		t.Fatalf("preview %+v %v", preview, e)
	}
	return s, maker, checker, application.ActivateBatchCountsCommand{BatchCountActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, Key: "count-review-activate-" + uuid.NewString(), ReasonCode: "OPERATING_REQUIREMENT"}
}

func TestBatchCountActivationCurrentAuthorityOnReplay(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_COUNT_REVIEW_AUTH")
	_, _, checker, cmd := countReviewBaseline(t, h, tenant)
	var role uuid.UUID
	ctx := context.Background()
	if e := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'HF_COUNT_REVIEW','HF count review') RETURNING id`, tenant).Scan(&role); e != nil {
		t.Fatal(e)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES ($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.publish')`, tenant, role)
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type) VALUES($1,$2,$3,'TENANT')`, tenant, checker.MembershipID, role)
	checker.SessionID = "hf-count-session-" + uuid.NewString()
	checker.ClientType = identity.ClientBrowser
	checker.App = identity.AppBackoffice
	hash := identitydomain.TokenHash(checker.SessionID)
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until) VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`, hash, checker.Principal.ActorID, tenant)
	s := application.NewService(NewPublicationRepository(h.App, identitypg.NewHealthFinancePolicyAuthority(30*time.Minute)))
	first, e := s.ActivateBatchCounts(ctx, checker, cmd)
	if e != nil || first.ActivationID == uuid.Nil {
		t.Fatalf("authorized %+v %v", first, e)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, hash)
	if _, e = s.ActivateBatchCounts(ctx, checker, cmd); !errors.Is(e, identity.ErrStepUpRequired) {
		t.Fatalf("stale step-up replay: %v", e)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, hash)
	h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='health_finance_policy.read'`, tenant, role)
	if _, e = s.ActivateBatchCounts(ctx, checker, cmd); !errors.Is(e, identity.ErrPermissionDenied) {
		t.Fatalf("read revoked replay: %v", e)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'health_finance_policy.read')`, tenant, role)
	h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1`, hash)
	if _, e = s.ActivateBatchCounts(ctx, checker, cmd); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatalf("revoked session replay: %v", e)
	}
}

func TestBatchCountActivationLaterPublicationAndStaleHead(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_COUNT_REVIEW_HEAD")
	s, maker, checker, cmd := countReviewBaseline(t, h, tenant)
	ctx := context.Background()
	later, e := s.SubmitSchedule(ctx, maker, policySubmit(cmd.ExpectedHeadID, nil, "count-later-submit-"+uuid.NewString()))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, checker, policyPublish(later.ScheduleRevisionID, cmd.ExpectedHeadID, "count-later-publish-"+uuid.NewString())); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ActivateBatchCounts(ctx, checker, cmd); !errors.Is(e, application.ErrStale) {
		t.Fatalf("stale head %v", e)
	}
	newIn := application.BatchCountActivationPreviewInput{ExpectedHeadID: later.ScheduleRevisionID}
	preview, e := s.PreviewBatchCountActivation(ctx, checker, newIn)
	if e != nil || !preview.Ready {
		t.Fatalf("later preview %+v %v", preview, e)
	}
	cmd.BatchCountActivationPreviewInput, cmd.ReviewFingerprint = newIn, preview.ReviewFingerprint
	first, e := s.ActivateBatchCounts(ctx, checker, cmd)
	if e != nil {
		t.Fatalf("activate later %v", e)
	}
	later2, e := s.SubmitSchedule(ctx, maker, policySubmit(newIn.ExpectedHeadID, nil, "count-later2-submit-"+uuid.NewString()))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, checker, policyPublish(later2.ScheduleRevisionID, newIn.ExpectedHeadID, "count-later2-publish-"+uuid.NewString())); e != nil {
		t.Fatal(e)
	}
	replay, e := s.ActivateBatchCounts(ctx, checker, cmd)
	if e != nil || !replay.Replayed || replay.ActivationID != first.ActivationID {
		t.Fatalf("historical replay %+v %v", replay, e)
	}
}

func TestBatchCountActivationSerializesWithPublication(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_COUNT_REVIEW_RACE")
	s, maker, checker, cmd := countReviewBaseline(t, h, tenant)
	later, e := s.SubmitSchedule(context.Background(), maker, policySubmit(cmd.ExpectedHeadID, nil, "count-race-submit-"+uuid.NewString()))
	if e != nil {
		t.Fatal(e)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var activationErr, publicationErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, activationErr = s.ActivateBatchCounts(context.Background(), checker, cmd)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, publicationErr = s.PublishSchedule(context.Background(), checker, policyPublish(later.ScheduleRevisionID, cmd.ExpectedHeadID, "count-race-publish-"+uuid.NewString()))
	}()
	close(start)
	wg.Wait()
	if publicationErr != nil {
		t.Fatalf("publication %v", publicationErr)
	}
	if activationErr != nil && !errors.Is(activationErr, application.ErrStale) {
		t.Fatalf("activation race %v", activationErr)
	}
	var rows int
	if e := h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM platform.health_finance_policy_batch_count_activation WHERE tenant_id=$1 AND checked_schedule_id=$2`, tenant, cmd.ExpectedHeadID).Scan(&rows); e != nil {
		t.Fatal(e)
	}
	if activationErr == nil && rows != 1 || activationErr != nil && rows != 0 {
		t.Fatalf("activation=%v rows=%d", activationErr, rows)
	}
}

func TestBatchCountActivationRejectsContentAuthor(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_COUNT_CONTENT_AUTHOR")
	author := policyCaller(h, tenant, "count_content_author")
	submitter := policyCaller(h, tenant, "count_content_submitter")
	publisher := policyCaller(h, tenant, "count_content_publisher")
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	content, e := s.CreateContent(ctx, author, application.CreateContentCommand{Content: application.ContentInput{Key: domain.BatchMinInvoices, Scope: domain.Tenant, Value: "1"}, Key: "count-content-author-create", ReasonCode: "OPERATING_REQUIREMENT"})
	if e != nil {
		t.Fatal(e)
	}
	proposal, e := s.SubmitSchedule(ctx, submitter, policySubmit(uuid.Nil, []application.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "0001-01-01"}}, "count-content-author-submit"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, publisher, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "count-content-author-publish")); e != nil {
		t.Fatal(e)
	}
	in := application.BatchCountActivationPreviewInput{ExpectedHeadID: proposal.ScheduleRevisionID}
	preview, e := s.PreviewBatchCountActivation(ctx, author, in)
	if e != nil || !preview.Ready {
		t.Fatalf("preview %+v %v", preview, e)
	}
	command := application.ActivateBatchCountsCommand{BatchCountActivationPreviewInput: in, ReviewFingerprint: preview.ReviewFingerprint, Key: "count-content-author-activate", ReasonCode: "OPERATING_REQUIREMENT"}
	if _, e = s.ActivateBatchCounts(ctx, author, command); !errors.Is(e, application.ErrMakerCheckerSame) {
		t.Fatalf("content author activation %v", e)
	}
}
