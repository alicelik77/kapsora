package application_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/db/migrations"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/gateway"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/outbox"
)

type responseAuthority struct {
	actors map[uuid.UUID]identity.RequestContext
	fail   error
}

func (a *responseAuthority) ResolveResponseActorTx(_ context.Context, _ pgx.Tx, _ uuid.UUID, actor uuid.UUID) (identity.RequestContext, error) {
	if a.fail != nil {
		return identity.RequestContext{}, a.fail
	}
	rc, ok := a.actors[actor]
	if !ok {
		return rc, fiscal.ErrForbidden
	}
	return rc, nil
}

func TestSyntheticResponseMakerCheckerLostAcknowledgement(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	tenant := h.CreateTenant("MRE" + uuid.NewString()[:6])
	maker := h.CreateActor("mre-maker-"+uuid.NewString()[:8], "Response maker")
	checker := h.CreateActor("mre-checker-"+uuid.NewString()[:8], "Response checker")
	h.CreateMembership(tenant, maker)
	h.CreateMembership(tenant, checker)
	provider := h.CreateTenantOrganization(tenant, "Response provider", "PROVIDER")
	makeRC := func(actor uuid.UUID) identity.RequestContext {
		rc := testRC(tenant, actor, provider)
		for _, permission := range []string{fiscal.PermissionMockManage, fiscal.PermissionMockResponsePrepare, fiscal.PermissionMockResponseApprove} {
			rc.Permissions[permission] = struct{}{}
			rc.PermissionScopes[permission] = []identity.Scope{{Type: "TENANT"}}
		}
		return rc
	}
	makerRC := makeRC(maker)
	checkerRC := makeRC(checker)
	source := &mailboxSource{raw: map[uuid.UUID][]byte{}, blocked: map[uuid.UUID]bool{}}
	codec, e := httpx.NewCursorCodec([]byte("synthetic-response-native-test-secret"))
	if e != nil {
		t.Fatal(e)
	}
	billing, e := billingapp.New(billingapp.Deps{Pool: h.App, Repo: billingpg.New(), Cursors: codec})
	if e != nil {
		t.Fatal(e)
	}
	refresh := func(_ context.Context, _ pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		return rc, nil
	}
	inbox, e := fiscal.New(h.App, source, refresh, auditpg.New(), billing)
	if e != nil {
		t.Fatal(e)
	}
	mailbox, e := fiscal.NewMailboxService(inbox, &mock.Adapter{Pool: h.App, Cursors: codec}, nil, codec)
	if e != nil {
		t.Fatal(e)
	}
	responseAdapter := &mock.ResponseAdapter{Pool: h.App}
	authority := &responseAuthority{actors: map[uuid.UUID]identity.RequestContext{maker: makerRC, checker: checkerRC}}
	runtimeEnabled := true
	response, e := fiscal.NewMockResponseService(inbox, responseAdapter, authority, func() bool { return runtimeEnabled }, nil)
	if e != nil {
		t.Fatal(e)
	}
	box, e := mailbox.Create(ctx, makerRC, provider)
	if e != nil {
		t.Fatal(e)
	}
	add := func(key string) uuid.UUID {
		t.Helper()
		fixture, raw, err := mock.Lookup(key)
		if err != nil {
			t.Fatal(err)
		}
		var id uuid.UUID
		err = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'response.xml','application/xml',$4,decode($5,'hex'),'secure','CLEAN') RETURNING id`, tenant, provider, "response/"+uuid.NewString(), len(raw), fixture.SHA256).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		source.raw[id] = raw
		return id
	}
	commercialDoc := add("invoice-2")
	entry, e := mailbox.Enroll(ctx, makerRC, box.ID, box.RowVersion, "invoice-2", commercialDoc)
	if e != nil {
		t.Fatal(e)
	}
	box.RowVersion++
	_, e = mailbox.Poll(ctx, makerRC, box.ID, box.RowVersion, "synthetic-response-poll-001", 10)
	if e != nil {
		t.Fatal(e)
	}
	var inboxID uuid.UUID
	e = h.Admin.QueryRow(ctx, `SELECT inbox_id FROM fiscal.mock_entry WHERE id=$1`, entry.ID).Scan(&inboxID)
	if e != nil {
		t.Fatal(e)
	}
	initial, e := response.Create(ctx, makerRC, inboxID, fiscal.MockResponseContent{Decision: "REJECT", ReasonCode: "SIM_TEST", ReasonText: "Synthetic example"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = response.Create(ctx, makerRC, inboxID, fiscal.MockResponseContent{Decision: "ACCEPT"}); !errors.Is(e, fiscal.ErrMockResponseConflict) {
		t.Fatalf("duplicate aggregate: %v", e)
	}
	submitted, e := response.Submit(ctx, makerRC, initial.ID, initial.RowVersion)
	if e != nil {
		t.Fatal(e)
	}
	returned, e := response.Return(ctx, checkerRC, initial.ID, submitted.RowVersion)
	if e != nil || returned.Status != "DRAFT" || returned.SubmitterID != nil {
		t.Fatalf("returned revision: %v %+v", e, returned)
	}
	if _, e = response.Approve(ctx, checkerRC, initial.ID, submitted.RowVersion); !errors.Is(e, fiscal.ErrMockResponseVersion) {
		t.Fatalf("stale approval: %v", e)
	}
	edited, e := response.Edit(ctx, makerRC, initial.ID, returned.RowVersion, fiscal.MockResponseContent{Decision: "REJECT", ReasonCode: "SIM_CORRECTION", ReasonText: "Corrected synthetic reason"})
	if e != nil || edited.ContentRevision != 2 {
		t.Fatalf("corrected revision: %v %+v", e, edited)
	}
	submitted, e = response.Submit(ctx, makerRC, initial.ID, edited.RowVersion)
	if e != nil {
		t.Fatal(e)
	}
	source.blocked[commercialDoc] = true
	if _, e = response.Approve(ctx, checkerRC, initial.ID, submitted.RowVersion); !errors.Is(e, fiscal.ErrMockResponse) {
		t.Fatalf("source loss during approval: %v", e)
	}
	delete(source.blocked, commercialDoc)
	if _, e = response.Approve(ctx, makerRC, initial.ID, submitted.RowVersion); !errors.Is(e, fiscal.ErrMockResponseSeparation) {
		t.Fatalf("maker self approval: %v", e)
	}
	approved, e := response.Approve(ctx, checkerRC, initial.ID, submitted.RowVersion)
	if e != nil {
		t.Fatal(e)
	}
	if approved.Status != "APPROVED" || approved.DeliveryKey == "" || approved.ApprovedSHA256 == "" {
		t.Fatalf("approval payload: %+v", approved)
	}
	if e = h.AdminExecErr(`UPDATE fiscal.mock_response SET reason_text='tampered' WHERE id=$1`, initial.ID); e == nil {
		t.Fatal("database allowed approved payload mutation")
	}
	if e = h.AdminExecErr(`INSERT INTO fiscal.mock_response_editor(tenant_id,response_id,actor_id,first_revision) VALUES($1,$2,$3,3)`, tenant, initial.ID, checker); e == nil {
		t.Fatal("database allowed editor after approval")
	}
	if _, e = response.Edit(ctx, makerRC, initial.ID, approved.RowVersion, fiscal.MockResponseContent{Decision: "ACCEPT"}); !errors.Is(e, fiscal.ErrMockResponseConflict) {
		t.Fatalf("approved content changed: %v", e)
	}
	var events int
	e = h.Admin.QueryRow(ctx, `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1 AND aggregate_id=$2 AND event_type=$3`, tenant, initial.ID, fiscal.MockResponseOutboxType).Scan(&events)
	if e != nil || events != 1 {
		t.Fatalf("outbox approval: %d %v", events, e)
	}
	var deliveryBoxVersion int64
	e = h.Admin.QueryRow(ctx, `SELECT row_version FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&deliveryBoxVersion)
	if e != nil {
		t.Fatal(e)
	}
	disabled, e := mailbox.SetEnabled(ctx, makerRC, box.ID, deliveryBoxVersion, false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = response.Get(ctx, checkerRC, initial.ID); e != nil {
		t.Fatalf("disabled mailbox hid approved response: %v", e)
	}
	if e = response.DispatchMockResponse(ctx, tenant, initial.ID); e == nil {
		t.Fatal("disabled mailbox allowed new send")
	}
	_, e = mailbox.SetEnabled(ctx, makerRC, box.ID, disabled.RowVersion, true)
	if e != nil {
		t.Fatal(e)
	}
	// Revocation blocks a new send. Re-enable it before the mock adapter persists.
	authority.fail = errors.New("temporary authority store failure")
	if e = response.DispatchMockResponse(ctx, tenant, initial.ID); outbox.KindOf(e) != outbox.KindTransient {
		t.Fatalf("transient authority failure dead-lettered: %v", e)
	}
	authority.fail = nil
	if e = h.AdminExecErr(`UPDATE fiscal.mock_response_delivery SET next_eligible_at=NULL WHERE tenant_id=$1 AND response_id=$2`, tenant, initial.ID); e != nil {
		t.Fatal(e)
	}
	delete(authority.actors, checker)
	if e = response.DispatchMockResponse(ctx, tenant, initial.ID); outbox.KindOf(e) != outbox.KindSecurity {
		t.Fatalf("revoked checker send: %v", e)
	}
	var receipts int
	e = h.Admin.QueryRow(ctx, `SELECT count(*) FROM fiscal.mock_response_adapter_receipt WHERE tenant_id=$1`, tenant).Scan(&receipts)
	if e != nil || receipts != 0 {
		t.Fatalf("revoked send persisted: %d %v", receipts, e)
	}
	authority.actors[checker] = checkerRC
	responseAdapter.AfterPersist = func() error { return errors.New("lost acknowledgement") }
	entered := make(chan struct{})
	resume := make(chan struct{})
	responseAdapter.BeforePersistTx = func(_ context.Context, _ pgx.Tx, _ gateway.ResponseRequest) error {
		close(entered)
		<-resume
		return nil
	}
	dispatched := make(chan error, 1)
	go func() { dispatched <- response.DispatchMockResponse(ctx, tenant, initial.ID) }()
	<-entered
	lockTx, lockErr := h.Admin.Begin(ctx)
	if lockErr != nil {
		t.Fatal(lockErr)
	}
	var graphAvailable bool
	lockErr = lockTx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('document-retention:' || $1::text,0))`, tenant).Scan(&graphAvailable)
	_ = lockTx.Rollback(ctx)
	if lockErr != nil || graphAvailable {
		t.Fatalf("send did not retain source graph lock: available=%v err=%v", graphAvailable, lockErr)
	}
	providerTx, providerErr := h.Admin.Begin(ctx)
	if providerErr != nil {
		t.Fatal(providerErr)
	}
	var lockedProvider uuid.UUID
	providerErr = providerTx.QueryRow(ctx, `SELECT id FROM directory.tenant_organization WHERE tenant_id=$1 AND id=$2 FOR UPDATE NOWAIT`, tenant, provider).Scan(&lockedProvider)
	_ = providerTx.Rollback(ctx)
	if providerErr == nil {
		t.Fatal("send did not retain active provider lock")
	}
	close(resume)
	if e = <-dispatched; outbox.KindOf(e) != outbox.KindTransient {
		t.Fatalf("lost acknowledgement: %v", e)
	}
	responseAdapter.BeforePersistTx = nil
	changed := []byte("different synthetic payload")
	changedHash := sha256.Sum256(changed)
	if _, e = responseAdapter.SendResponse(ctx, gateway.ResponseRequest{TenantID: tenant, ResponseID: initial.ID, DeliveryKey: approved.DeliveryKey, Payload: changed, SHA256: changedHash}); !errors.Is(e, mock.ErrResponseConflict) {
		t.Fatalf("same key changed payload: %v", e)
	}
	runtimeEnabled = false
	responseAdapter.AfterPersist = nil
	restarted, e := fiscal.NewMockResponseService(inbox, &mock.ResponseAdapter{Pool: h.App}, authority, func() bool { return runtimeEnabled }, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = restarted.DispatchMockResponse(ctx, tenant, initial.ID); e != nil {
		t.Fatalf("receipt reconciliation after runtime disable: %v", e)
	}
	loaded, e := response.Get(ctx, checkerRC, initial.ID)
	if !errors.Is(e, fiscal.ErrMockResponse) {
		t.Fatalf("disabled runtime exposed response: %v %+v", e, loaded)
	}
	runtimeEnabled = true
	loaded, e = response.Get(ctx, checkerRC, initial.ID)
	if e != nil || loaded.Status != "ACKNOWLEDGED" || loaded.ReceiptID == nil {
		t.Fatalf("acknowledgement: %v %+v", e, loaded)
	}
	if e = h.AdminExecErr(`UPDATE fiscal.mock_response_delivery SET receipt_id=NULL,acknowledged_at=NULL WHERE tenant_id=$1 AND response_id=$2`, tenant, initial.ID); e == nil {
		t.Fatal("database allowed receipt removal")
	}
	var readBoxVersion int64
	e = h.Admin.QueryRow(ctx, `SELECT row_version FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&readBoxVersion)
	if e != nil {
		t.Fatal(e)
	}
	stopped, e := mailbox.SetEnabled(ctx, makerRC, box.ID, readBoxVersion, false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = response.Get(ctx, checkerRC, initial.ID); e != nil {
		t.Fatalf("disabled mailbox hid historical receipt: %v", e)
	}
	_, e = mailbox.SetEnabled(ctx, makerRC, box.ID, stopped.RowVersion, true)
	if e != nil {
		t.Fatal(e)
	}
	source.blocked[commercialDoc] = true
	if _, e = response.Get(ctx, checkerRC, initial.ID); !errors.Is(e, fiscal.ErrMockResponse) {
		t.Fatalf("revoked source read: %v", e)
	}
	delete(source.blocked, commercialDoc)
	e = h.Admin.QueryRow(ctx, `SELECT count(*) FROM fiscal.mock_response_adapter_receipt WHERE tenant_id=$1`, tenant).Scan(&receipts)
	if e != nil || receipts != 1 {
		t.Fatalf("logical receipt count: %d %v", receipts, e)
	}
	e = h.Admin.QueryRow(ctx, `SELECT count(*) FROM fiscal.mock_response_event WHERE tenant_id=$1 AND response_id=$2 AND action='ACKNOWLEDGE'`, tenant, initial.ID).Scan(&events)
	if e != nil || events != 1 {
		t.Fatalf("ack event count: %d %v", events, e)
	}
	// A BASIC invoice from the same fixed catalog has no response path.
	basicDoc := add("invoice-1")
	var boxVersion int64
	e = h.Admin.QueryRow(ctx, `SELECT row_version FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&boxVersion)
	if e != nil {
		t.Fatal(e)
	}
	basicEntry, e := mailbox.Enroll(ctx, makerRC, box.ID, boxVersion, "invoice-1", basicDoc)
	if e != nil {
		t.Fatal(e)
	}
	boxVersion++
	_, e = mailbox.Poll(ctx, makerRC, box.ID, boxVersion, "synthetic-response-poll-002", 10)
	if e != nil {
		t.Fatal(e)
	}
	e = h.Admin.QueryRow(ctx, `SELECT inbox_id FROM fiscal.mock_entry WHERE id=$1`, basicEntry.ID).Scan(&inboxID)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = response.Create(ctx, makerRC, inboxID, fiscal.MockResponseContent{Decision: "ACCEPT"}); !errors.Is(e, fiscal.ErrMockResponseIneligible) {
		t.Fatalf("basic response allowed: %v", e)
	}
	var money int
	e = h.Admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM billing.invoice WHERE tenant_id=$1)+(SELECT count(*) FROM billing.invoice_claim WHERE tenant_id=$1)+(SELECT count(*) FROM claim.claim WHERE tenant_id=$1)+(SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1)`, tenant).Scan(&money)
	if e != nil || money != 0 {
		t.Fatalf("financial rows: %d %v", money, e)
	}
}

func TestSyntheticResponseMigrationRoundTrip(t *testing.T) {
	h := dbtest.NewAtVersion(t, 92)
	ctx := context.Background()
	for _, name := range []string{"000092_fiscal_mock_response.down.sql", "000092_fiscal_mock_response.up.sql"} {
		var body []byte
		var e error
		if name == "000092_fiscal_mock_response.up.sql" {
			body, e = migrations.FS.ReadFile(name)
		} else {
			body, e = os.ReadFile(filepath.Join("..", "..", "..", "db", "migrations", name))
		}
		if e != nil {
			t.Fatal(e)
		}
		if _, e = h.Admin.Exec(ctx, string(body)); e != nil {
			t.Fatalf("%s: %v", name, e)
		}
	}
	var exists bool
	if e := h.Admin.QueryRow(ctx, `SELECT to_regclass('fiscal.mock_response') IS NOT NULL`).Scan(&exists); e != nil || !exists {
		t.Fatalf("response migration round trip: %v %v", exists, e)
	}
}
