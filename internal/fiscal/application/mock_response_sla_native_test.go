package application_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/db/migrations"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	workflowapp "github.com/celikbros/kapsora/internal/workflow/application"
	workflowpg "github.com/celikbros/kapsora/internal/workflow/infrastructure/postgres"
)

func TestSyntheticSLAMigrationRoundTrip(t *testing.T) {
	h := dbtest.NewAtVersion(t, 93)
	ctx := context.Background()
	for _, name := range []string{"000093_fiscal_mock_response_sla.down.sql", "000093_fiscal_mock_response_sla.up.sql"} {
		var body []byte
		var err error
		if name == "000093_fiscal_mock_response_sla.up.sql" {
			body, err = migrations.FS.ReadFile(name)
		} else {
			body, err = os.ReadFile(filepath.Join("..", "..", "..", "db", "migrations", name))
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.Admin.Exec(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var exists bool
	if err := h.Admin.QueryRow(ctx, `SELECT to_regclass('fiscal.mock_response_sla') IS NOT NULL AND to_regclass('fiscal.mock_mailbox_clock') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		t.Fatalf("migration93 round trip: %v %v", exists, err)
	}
}

func TestSyntheticSLAClockWorkItemAndDeadline(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	tenant := h.CreateTenant("SLA" + uuid.NewString()[:6])
	maker := h.CreateActor("sla-maker-"+uuid.NewString()[:8], "SLA maker")
	h.CreateMembership(tenant, maker)
	provider := h.CreateTenantOrganization(tenant, "SLA provider", "PROVIDER")
	rc := testRC(tenant, maker, provider)
	for _, p := range []string{fiscal.PermissionMockManage, fiscal.PermissionMockResponsePrepare, fiscal.PermissionMockResponseApprove, workflowapp.PermissionRead, workflowapp.PermissionClaim} {
		rc.Permissions[p] = struct{}{}
		rc.PermissionScopes[p] = []identity.Scope{{Type: "TENANT"}}
	}
	source := &mailboxSource{raw: map[uuid.UUID][]byte{}, blocked: map[uuid.UUID]bool{}}
	codec, err := httpx.NewCursorCodec([]byte("synthetic-sla-native-test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	billing, err := billingapp.New(billingapp.Deps{Pool: h.App, Repo: billingpg.New(), Cursors: codec})
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := fiscal.New(h.App, source, func(_ context.Context, _ pgx.Tx, r identity.RequestContext) (identity.RequestContext, error) {
		return r, nil
	}, auditpg.New(), billing)
	if err != nil {
		t.Fatal(err)
	}
	mailbox, err := fiscal.NewMailboxService(inbox, &mock.Adapter{Pool: h.App, Cursors: codec}, nil, codec)
	if err != nil {
		t.Fatal(err)
	}
	enabled := func() bool { return true }
	clockNow := time.Date(2027, 11, 12, 9, 0, 0, 0, time.UTC)
	sla, err := fiscal.NewMockSLAService(inbox, workflowapp.FiscalDueRepository{}, enabled, func() time.Time { return clockNow })
	if err != nil {
		t.Fatal(err)
	}
	mailbox.AttachMockSLA(sla)
	response, err := fiscal.NewMockResponseService(inbox, &mock.ResponseAdapter{Pool: h.App}, &responseAuthority{actors: map[uuid.UUID]identity.RequestContext{maker: rc}}, enabled, nil)
	if err != nil {
		t.Fatal(err)
	}
	response.AttachMockSLA(sla)
	box, err := mailbox.Create(ctx, rc, provider)
	if err != nil {
		t.Fatal(err)
	}
	fixture, raw, err := mock.Lookup("invoice-2")
	if err != nil {
		t.Fatal(err)
	}
	var doc uuid.UUID
	err = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'sla.xml','application/xml',$4,decode($5,'hex'),'secure','CLEAN') RETURNING id`, tenant, provider, "sla/"+uuid.NewString(), len(raw), fixture.SHA256).Scan(&doc)
	if err != nil {
		t.Fatal(err)
	}
	source.raw[doc] = raw
	entry, err := mailbox.Enroll(ctx, rc, box.ID, box.RowVersion, "invoice-2", doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = mailbox.Poll(ctx, rc, box.ID, box.RowVersion+1, "synthetic-sla-poll-001", 10); err != nil {
		t.Fatal(err)
	}
	var inboxID uuid.UUID
	if err = h.Admin.QueryRow(ctx, `SELECT inbox_id FROM fiscal.mock_entry WHERE id=$1`, entry.ID).Scan(&inboxID); err != nil {
		t.Fatal(err)
	}
	record, err := sla.Get(ctx, rc, inboxID)
	if err != nil {
		t.Fatal(err)
	}
	due := fixture.SyntheticReceivedAt.Add(192 * time.Hour)
	initialClock, err := sla.GetClock(ctx, rc, box.ID)
	if err != nil || initialClock.RowVersion != 1 || !initialClock.EffectiveAt.Equal(fixture.SyntheticReceivedAt) || !initialClock.CurrentUTC.Equal(clockNow) {
		t.Fatalf("virtual receipt baseline: %+v %v", initialClock, err)
	}
	if !record.ReceivedAt.Equal(fixture.SyntheticReceivedAt) || !record.ReminderAt.Equal(due.Add(-24*time.Hour)) || !record.DueAt.Equal(due) {
		t.Fatalf("wrong immutable receipt clock: %+v", record)
	}
	var count int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM workflow.work_item WHERE tenant_id=$1 AND aggregate_type='FISCAL_MOCK_RESPONSE' AND aggregate_id=$2 AND due_at=$3 AND sla_minutes_snapshot=11520`, tenant, inboxID, due).Scan(&count); err != nil || count != 1 {
		t.Fatalf("explicit work item: %d %v", count, err)
	}
	work, err := workflowapp.New(workflowapp.Deps{Pool: h.App, Repo: workflowpg.New(), Cursors: codec})
	if err != nil {
		t.Fatal(err)
	}
	work.AttachFiscalVisibility(sla)
	if escalated, e := work.EscalateOverdue(ctx, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); e != nil || escalated != 0 {
		t.Fatalf("wall clock escalated virtual task: %d %v", escalated, e)
	}
	overdueFilter := true
	page, err := work.ListItems(ctx, rc, workflowapp.ItemFilter{Overdue: &overdueFilter, Limit: 20})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("wall clock marked virtual task overdue: %d %v", len(page.Items), err)
	}
	overdueFilter = false
	page, err = work.ListItems(ctx, rc, workflowapp.ItemFilter{Overdue: &overdueFilter, Limit: 20})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("virtual task missing from not-overdue: %d %v", len(page.Items), err)
	}
	page, err = work.ListItems(ctx, rc, workflowapp.ItemFilter{AggregateType: "FISCAL_MOCK_RESPONSE", Limit: 20})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("visible fiscal task: %d %v", len(page.Items), err)
	}
	if page.Items[0].SyntheticOverdue == nil || *page.Items[0].SyntheticOverdue || page.Items[0].ClockKind == nil || *page.Items[0].ClockKind != "SYNTHETIC_MAILBOX" {
		t.Fatalf("virtual clock projection before due: %+v", page.Items[0])
	}
	if _, err = work.GetItem(ctx, rc, record.WorkItemID); err != nil {
		t.Fatalf("visible detail: %v", err)
	}
	source.blocked[doc] = true
	page, err = work.ListItems(ctx, rc, workflowapp.ItemFilter{AggregateType: "FISCAL_MOCK_RESPONSE", Limit: 20})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("source revocation list: %d %v", len(page.Items), err)
	}
	if _, err = work.GetItem(ctx, rc, record.WorkItemID); !errors.Is(err, workflowapp.ErrWorkItemNotFound) {
		t.Fatalf("source revocation detail: %v", err)
	}
	if _, err = work.ClaimItem(ctx, rc, record.WorkItemID, 1); !errors.Is(err, workflowapp.ErrWorkItemNotFound) {
		t.Fatalf("source revocation claim: %v", err)
	}
	delete(source.blocked, doc)
	claimed, err := work.ClaimItem(ctx, rc, record.WorkItemID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = work.CompleteItem(ctx, rc, claimed.ID, "APPROVED", "", claimed.RowVersion); !errors.Is(err, workflowapp.ErrTransitionInvalid) {
		t.Fatalf("generic completion of fiscal task: %v", err)
	}
	var queueSLA *int
	if err = h.Admin.QueryRow(ctx, `SELECT sla_minutes FROM workflow.work_queue WHERE tenant_id=$1 AND code='FISCAL_MOCK_RESPONSE_V1'`, tenant).Scan(&queueSLA); err != nil || queueSLA != nil {
		t.Fatalf("queue SLA: %v %v", queueSLA, err)
	}
	if _, err = sla.AdvanceClock(ctx, rc, box.ID, 1, due.Add(-24*time.Hour-time.Nanosecond)); err != nil {
		t.Fatal(err)
	}
	if err = sla.SweepMailbox(ctx, rc, box.ID); err != nil {
		t.Fatal(err)
	}
	record, err = sla.Get(ctx, rc, inboxID)
	if err != nil || record.RemindedAt != nil || record.OverdueAt != nil {
		t.Fatalf("early reminder: %+v %v", record, err)
	}
	if _, err = sla.AdvanceClock(ctx, rc, box.ID, 2, due.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err = sla.SweepMailbox(ctx, rc, box.ID); err != nil {
		t.Fatal(err)
	}
	if err = sla.SweepMailbox(ctx, rc, box.ID); err != nil {
		t.Fatal(err)
	}
	record, err = sla.Get(ctx, rc, inboxID)
	if err != nil || record.RemindedAt == nil || record.OverdueAt != nil {
		t.Fatalf("reminder boundary: %+v %v", record, err)
	}
	if _, err = sla.AdvanceClock(ctx, rc, box.ID, 3, due.Add(-time.Nanosecond)); err != nil {
		t.Fatal(err)
	}
	draft, err := response.Create(ctx, rc, inboxID, fiscal.MockResponseContent{Decision: "ACCEPT"})
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := response.Submit(ctx, rc, draft.ID, draft.RowVersion)
	if err != nil || submitted.Status != "PENDING_APPROVAL" {
		t.Fatalf("before deadline submit: %+v %v", submitted, err)
	}
	if _, err = sla.AdvanceClock(ctx, rc, box.ID, 4, due); err != nil {
		t.Fatal(err)
	}
	if err = sla.SweepMailbox(ctx, rc, box.ID); err != nil {
		t.Fatal(err)
	}
	if err = sla.SweepMailbox(ctx, rc, box.ID); err != nil {
		t.Fatal(err)
	}
	record, err = sla.Get(ctx, rc, inboxID)
	if err != nil || record.OverdueAt == nil {
		t.Fatalf("exact deadline: %+v %v", record, err)
	}
	overdueFilter = true
	page, err = work.ListItems(ctx, rc, workflowapp.ItemFilter{Overdue: &overdueFilter, Limit: 20})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("virtual deadline missing from overdue worklist: %d %v", len(page.Items), err)
	}
	if page.Items[0].SyntheticOverdue == nil || !*page.Items[0].SyntheticOverdue {
		t.Fatalf("virtual clock projection at due: %+v", page.Items[0])
	}
	var overdueCount int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM fiscal.mock_response_sla_event WHERE tenant_id=$1 AND sla_id=$2 AND action='OVERDUE'`, tenant, record.ID).Scan(&overdueCount); err != nil || overdueCount != 1 {
		t.Fatalf("repeat sweep: %d %v", overdueCount, err)
	}
	if _, err = response.Approve(ctx, rc, submitted.ID, submitted.RowVersion); !errors.Is(err, fiscal.ErrMockDeadline) {
		t.Fatalf("approval after due: %v", err)
	}
	if _, err = sla.AdvanceClock(ctx, rc, box.ID, 5, due.Add(-time.Second)); !errors.Is(err, fiscal.ErrMockClock) {
		t.Fatalf("clock rewind: %v", err)
	}
	if err = h.AdminExecErr(`UPDATE fiscal.mock_response_sla SET due_at=due_at+interval '1 hour' WHERE id=$1`, record.ID); err == nil {
		t.Fatal("mutable SLA provenance")
	}
	if err = h.AdminExecErr(`UPDATE fiscal.mock_mailbox_clock SET advanced_to=advanced_to-interval '1 hour',row_version=row_version+1 WHERE mailbox_id=$1`, box.ID); err == nil {
		t.Fatal("mutable clock rewind")
	}
	var boxVersion int64
	if err = h.Admin.QueryRow(ctx, `SELECT row_version FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&boxVersion); err != nil {
		t.Fatal(err)
	}
	basic, basicRaw, err := mock.Lookup("invoice-1")
	if err != nil {
		t.Fatal(err)
	}
	var basicDoc uuid.UUID
	err = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'basic.xml','application/xml',$4,decode($5,'hex'),'secure','CLEAN') RETURNING id`, tenant, provider, "sla/"+uuid.NewString(), len(basicRaw), basic.SHA256).Scan(&basicDoc)
	if err != nil {
		t.Fatal(err)
	}
	source.raw[basicDoc] = basicRaw
	if _, err = mailbox.Enroll(ctx, rc, box.ID, boxVersion, "invoice-1", basicDoc); err != nil {
		t.Fatal(err)
	}
	source.blocked[basicDoc] = true
	if _, err = sla.GetClock(ctx, rc, box.ID); err == nil {
		t.Fatal("revoked secondary source exposed clock")
	}
	if err = sla.AuthorizeClockReplay(ctx, rc, box.ID); err == nil {
		t.Fatal("revoked secondary source replayed advance")
	}
	delete(source.blocked, basicDoc)
	noImport := rc
	noImport.Permissions = map[string]struct{}{}
	for p := range rc.Permissions {
		if p != fiscal.PermissionImport {
			noImport.Permissions[p] = struct{}{}
		}
	}
	if err = sla.AuthorizeClockReplay(ctx, noImport, box.ID); err == nil {
		t.Fatal("revoked import replayed advance")
	}
	closeTx, err := h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = (workflowapp.FiscalDueRepository{}).CloseFiscalDueTx(ctx, closeTx, tenant, inboxID, "ACKNOWLEDGED", due); err != nil {
		_ = closeTx.Rollback(ctx)
		t.Fatal(err)
	}
	if err = closeTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var status, outcome string
	if err = h.Admin.QueryRow(ctx, `SELECT status,outcome_code FROM workflow.work_item WHERE tenant_id=$1 AND id=$2`, tenant, record.WorkItemID).Scan(&status, &outcome); err != nil || status != "COMPLETED" || outcome != "SYNTHETIC_RESPONSE_ACKNOWLEDGED" {
		t.Fatalf("ack work item closure: %s %s %v", status, outcome, err)
	}
}
