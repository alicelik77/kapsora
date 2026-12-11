package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identitydomain "github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type allowPolicy struct{}

func (allowPolicy) CheckTx(context.Context, pgx.Tx, identity.RequestContext, string) error {
	return nil
}

type failAudit struct{ audit.NopRecorder }

func (failAudit) Record(context.Context, pgx.Tx, audit.Event) error {
	return errors.New("synthetic audit failure")
}
func policyCaller(h *dbtest.Harness, tenant uuid.UUID, name string) identity.RequestContext {
	actor := h.CreateActor(name, name)
	member := h.CreateMembership(tenant, actor)
	return identity.RequestContext{TenantID: tenant, Principal: identity.Principal{ActorID: actor, ActorType: identity.ActorHuman}, MembershipID: member}
}
func policyContent(value, key string) application.CreateContentCommand {
	return application.CreateContentCommand{Content: application.ContentInput{Key: domain.BackdateDays, Scope: domain.Tenant, Value: value}, Key: key, ReasonCode: "OPERATING_REQUIREMENT"}
}
func policySubmit(expected uuid.UUID, entries []application.IntervalInput, key string) application.SubmitScheduleCommand {
	return application.SubmitScheduleCommand{ExpectedHeadID: expected, Entries: entries, Key: key, ReasonCode: "OPERATING_REQUIREMENT"}
}
func policyPublish(schedule, expected uuid.UUID, key string) application.PublishScheduleCommand {
	return application.PublishScheduleCommand{ScheduleID: schedule, ExpectedHeadID: expected, Key: key, ReasonCode: "CORRECT_CONFIGURATION"}
}

func TestPublicationLifecycleReplayIsolationAndHistory(t *testing.T) {
	h := dbtest.New(t)
	tenantA := h.CreateTenant("HF_PUB_A")
	tenantB := h.CreateTenant("HF_PUB_B")
	maker := policyCaller(h, tenantA, "hf_maker")
	checker := policyCaller(h, tenantA, "hf_checker")
	other := policyCaller(h, tenantB, "hf_other")
	service := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	if _, e := service.ReadHead(ctx, maker); !errors.Is(e, application.ErrNotFound) {
		t.Fatalf("absent head: %v", e)
	}
	content, e := service.CreateContent(ctx, maker, policyContent("8", "content-create-key-001"))
	if e != nil {
		t.Fatal(e)
	}
	again, e := service.CreateContent(ctx, maker, policyContent("08", "content-create-key-001"))
	if e != nil || !again.Replayed || again.ContentVersionID != content.ContentVersionID {
		t.Fatalf("canonical replay: %+v %v", again, e)
	}
	if _, e = service.CreateContent(ctx, maker, policyContent("9", "content-create-key-001")); !errors.Is(e, application.ErrKeyReused) {
		t.Fatalf("changed key: %v", e)
	}
	interval := application.IntervalInput{ContentVersionID: content.ContentVersionID, From: "2026-01-01"}
	proposal, e := service.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, []application.IntervalInput{interval}, "schedule-submit-key-001"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = service.PublishSchedule(ctx, maker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "schedule-publish-key-001")); !errors.Is(e, application.ErrMakerCheckerSame) {
		t.Fatalf("same maker/checker: %v", e)
	}
	if _, e = service.ReadSchedule(ctx, other, proposal.ScheduleRevisionID); !errors.Is(e, application.ErrNotFound) {
		t.Fatalf("foreign schedule: %v", e)
	}
	if _, e = service.SubmitSchedule(ctx, other, policySubmit(uuid.Nil, []application.IntervalInput{interval}, "schedule-submit-key-002")); !errors.Is(e, application.ErrNotFound) {
		t.Fatalf("foreign content: %v", e)
	}
	published, e := service.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "schedule-publish-key-001"))
	if e != nil || published.HeadRevisionID != proposal.ScheduleRevisionID {
		t.Fatalf("publish: %+v %v", published, e)
	}
	view, e := service.ReadHead(ctx, checker)
	if e != nil || len(view.Schedule.Records) != 1 || view.Schedule.Records[0].Value != "8" || !view.Published {
		t.Fatalf("head: %+v %v", view, e)
	}
	if _, e = service.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, nil, "schedule-submit-key-003")); !errors.Is(e, application.ErrStale) {
		t.Fatalf("stale submit: %v", e)
	}
	empty, e := service.SubmitSchedule(ctx, maker, policySubmit(proposal.ScheduleRevisionID, nil, "schedule-submit-key-004"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = service.PublishSchedule(ctx, checker, policyPublish(empty.ScheduleRevisionID, uuid.Nil, "schedule-publish-key-002")); !errors.Is(e, application.ErrStale) {
		t.Fatalf("stale publish: %v", e)
	}
	if _, e = service.PublishSchedule(ctx, checker, policyPublish(empty.ScheduleRevisionID, proposal.ScheduleRevisionID, "schedule-publish-key-003")); e != nil {
		t.Fatal(e)
	}
	view, e = service.ReadHead(ctx, checker)
	if e != nil || len(view.Schedule.Records) != 0 {
		t.Fatalf("empty head: %+v %v", view, e)
	}
	previous, e := service.ReadSchedule(ctx, checker, proposal.ScheduleRevisionID)
	if e != nil || len(previous.Schedule.Records) != 1 || previous.HeadRevisionID != empty.ScheduleRevisionID {
		t.Fatalf("old immutable schedule: %+v %v", previous, e)
	}
	againPublish, e := service.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, uuid.Nil, "schedule-publish-key-001"))
	if e != nil || !againPublish.Replayed || againPublish.HeadRevisionID != proposal.ScheduleRevisionID {
		t.Fatalf("replay after later head: %+v %v", againPublish, e)
	}
	if _, e = service.PublishSchedule(ctx, checker, policyPublish(proposal.ScheduleRevisionID, empty.ScheduleRevisionID, "schedule-publish-key-001")); !errors.Is(e, application.ErrKeyReused) {
		t.Fatalf("changed publish key: %v", e)
	}
	var n int
	if e = h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_publication WHERE tenant_id=$1`, tenantA).Scan(&n); e != nil || n != 2 {
		t.Fatalf("publication rows: %d %v", n, e)
	}
}

func TestPublicationPayerAndAuditRollback(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_PAYER_A")
	otherTenant := h.CreateTenant("HF_PAYER_B")
	maker := policyCaller(h, tenant, "hf_payer_maker")
	service := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	payer := h.CreateTenantOrganization(tenant, "synthetic payer", "PAYER")
	foreign := h.CreateTenantOrganization(otherTenant, "foreign payer", "PAYER")
	c := application.CreateContentCommand{Content: application.ContentInput{Key: domain.AllocationTolerance, Scope: domain.Payer, PayerID: foreign, Currency: "TRY", Value: "0.02"}, Key: "payer-content-key-001", ReasonCode: "OPERATING_REQUIREMENT"}
	if _, e := service.CreateContent(context.Background(), maker, c); !errors.Is(e, application.ErrInvalid) {
		t.Fatalf("foreign payer: %v", e)
	}
	c.Content.PayerID = payer
	c.Key = "payer-content-key-002"
	got, e := service.CreateContent(context.Background(), maker, c)
	if e != nil {
		t.Fatal(e)
	}
	var money string
	var currency string
	if e = h.Admin.QueryRow(context.Background(), `SELECT value_money::text,currency_code FROM platform.health_finance_policy_content WHERE id=$1`, got.ContentVersionID).Scan(&money, &currency); e != nil || money != "0.020000" || currency != "TRY" {
		t.Fatalf("typed money: %q %q %v", money, currency, e)
	}
	h.AdminExec(`UPDATE directory.tenant_organization SET status='SUSPENDED' WHERE tenant_id=$1 AND id=$2`, tenant, payer)
	_, e = service.SubmitSchedule(context.Background(), maker, policySubmit(uuid.Nil, []application.IntervalInput{{ContentVersionID: got.ContentVersionID, From: "2026-01-01"}}, "payer-schedule-key-001"))
	if !errors.Is(e, application.ErrInvalid) {
		t.Fatalf("suspended payer: %v", e)
	}
	failing := application.NewService(NewPublicationRepository(h.App, allowPolicy{}, failAudit{}))
	_, e = failing.CreateContent(context.Background(), maker, policyContent("12", "audit-failure-key-001"))
	if e == nil {
		t.Fatal("audit failure accepted")
	}
	var count int
	if e = h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM platform.health_finance_policy_command_receipt WHERE tenant_id=$1 AND key_hash=sha256(convert_to('audit-failure-key-001','UTF8'))`, tenant).Scan(&count); e != nil || count != 0 {
		t.Fatalf("failed receipt: %d %v", count, e)
	}
	if _, e = service.CreateContent(context.Background(), maker, policyContent("12", "audit-failure-key-001")); e != nil {
		t.Fatalf("retry after rollback: %v", e)
	}
}

func TestPublicationFirstHeadRaceAndContentAuthorSeparation(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_RACE_A")
	author := policyCaller(h, tenant, "hf_race_author")
	submitter := policyCaller(h, tenant, "hf_race_submitter")
	checkerA := policyCaller(h, tenant, "hf_race_checker_a")
	checkerB := policyCaller(h, tenant, "hf_race_checker_b")
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	content, e := s.CreateContent(ctx, author, policyContent("5", "race-content-key-001"))
	if e != nil {
		t.Fatal(e)
	}
	entries := []application.IntervalInput{{ContentVersionID: content.ContentVersionID, From: "2026-01-01"}}
	first, e := s.SubmitSchedule(ctx, submitter, policySubmit(uuid.Nil, entries, "race-proposal-key-001"))
	if e != nil {
		t.Fatal(e)
	}
	second, e := s.SubmitSchedule(ctx, submitter, policySubmit(uuid.Nil, entries, "race-proposal-key-002"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, author, policyPublish(first.ScheduleRevisionID, uuid.Nil, "race-author-publish-001")); !errors.Is(e, application.ErrMakerCheckerSame) {
		t.Fatalf("content author laundering: %v", e)
	}
	commands := []application.PublishScheduleCommand{
		policyPublish(first.ScheduleRevisionID, uuid.Nil, "race-checker-a-publish"),
		policyPublish(second.ScheduleRevisionID, uuid.Nil, "race-checker-b-publish"),
	}
	callers := []identity.RequestContext{checkerA, checkerB}
	var wg sync.WaitGroup
	start := make(chan struct{})
	errorsOut := make([]error, 2)
	for i := range commands {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errorsOut[i] = s.PublishSchedule(ctx, callers[i], commands[i])
		}(i)
	}
	close(start)
	wg.Wait()
	success, stale := 0, 0
	for _, e := range errorsOut {
		if e == nil {
			success++
		} else if errors.Is(e, application.ErrStale) {
			stale++
		} else {
			t.Fatalf("race error: %v", e)
		}
	}
	if success != 1 || stale != 1 {
		t.Fatalf("first-head race: successes=%d stale=%d", success, stale)
	}
	var n int
	if e = h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_publication WHERE tenant_id=$1`, tenant).Scan(&n); e != nil || n != 1 {
		t.Fatalf("publication count=%d: %v", n, e)
	}
}

func TestPublicationExistingHeadRaceAndDependentValues(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_RACE_EXISTING")
	maker := policyCaller(h, tenant, "hf_existing_maker")
	checkerA := policyCaller(h, tenant, "hf_existing_checker_a")
	checkerB := policyCaller(h, tenant, "hf_existing_checker_b")
	s := application.NewService(NewPublicationRepository(h.App, allowPolicy{}))
	ctx := context.Background()
	min, e := s.CreateContent(ctx, maker, application.CreateContentCommand{Content: application.ContentInput{Key: domain.BatchMinInvoices, Scope: domain.Tenant, Value: "600"}, Key: "existing-min-content-key", ReasonCode: "OPERATING_REQUIREMENT"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, []application.IntervalInput{{ContentVersionID: min.ContentVersionID, From: "2026-01-01"}}, "existing-min-alone-key")); !errors.Is(e, application.ErrInvalid) {
		t.Fatalf("dependent minimum alone: %v", e)
	}
	max, e := s.CreateContent(ctx, maker, application.CreateContentCommand{Content: application.ContentInput{Key: domain.BatchMaxInvoices, Scope: domain.Tenant, Value: "800"}, Key: "existing-max-content-key", ReasonCode: "OPERATING_REQUIREMENT"})
	if e != nil {
		t.Fatal(e)
	}
	entries := []application.IntervalInput{{ContentVersionID: min.ContentVersionID, From: "2026-01-01"}, {ContentVersionID: max.ContentVersionID, From: "2026-01-01"}}
	initial, e := s.SubmitSchedule(ctx, maker, policySubmit(uuid.Nil, entries, "existing-initial-proposal"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublishSchedule(ctx, checkerA, policyPublish(initial.ScheduleRevisionID, uuid.Nil, "existing-initial-publish")); e != nil {
		t.Fatal(e)
	}
	proposals := make([]uuid.UUID, 2)
	for i, key := range []string{"existing-race-proposal-a", "existing-race-proposal-b"} {
		p, e := s.SubmitSchedule(ctx, maker, policySubmit(initial.ScheduleRevisionID, entries, key))
		if e != nil {
			t.Fatal(e)
		}
		proposals[i] = p.ScheduleRevisionID
	}
	callers := []identity.RequestContext{checkerA, checkerB}
	errs := make([]error, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = s.PublishSchedule(ctx, callers[i], policyPublish(proposals[i], initial.ScheduleRevisionID, []string{"existing-race-publish-a", "existing-race-publish-b"}[i]))
		}(i)
	}
	close(start)
	wg.Wait()
	success, stale := 0, 0
	for _, e := range errs {
		if e == nil {
			success++
		} else if errors.Is(e, application.ErrStale) {
			stale++
		} else {
			t.Fatalf("race: %v", e)
		}
	}
	if success != 1 || stale != 1 {
		t.Fatalf("existing-head race success=%d stale=%d", success, stale)
	}
}

func TestPublicationReplayRechecksRealAuthority(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_REAL_AUTHORITY")
	rc := policyCaller(h, tenant, "hf_real_authority")
	var role uuid.UUID
	ctx := context.Background()
	if e := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'HF_REAL_AUTH','HF real authority') RETURNING id`, tenant).Scan(&role); e != nil {
		t.Fatal(e)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.draft')`, tenant, role)
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type) VALUES($1,$2,$3,'TENANT')`, tenant, rc.MembershipID, role)
	rc.SessionID = "hf-real-authority-session"
	rc.ClientType = identity.ClientBrowser
	rc.App = identity.AppBackoffice
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until) VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`, identitydomain.TokenHash(rc.SessionID), rc.Principal.ActorID, tenant)
	s := application.NewService(NewPublicationRepository(h.App, identitypg.NewHealthFinancePolicyAuthority(30*time.Minute)))
	cmd := policyContent("7", "real-authority-key-001")
	if _, e := s.CreateContent(ctx, rc, cmd); e != nil {
		t.Fatal(e)
	}
	h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1`, identitydomain.TokenHash(rc.SessionID))
	if _, e := s.CreateContent(ctx, rc, cmd); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatalf("revoked replay: %v", e)
	}
}
