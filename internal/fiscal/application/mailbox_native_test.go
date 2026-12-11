package application_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/gateway"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

type mailboxSource struct {
	raw     map[uuid.UUID][]byte
	blocked map[uuid.UUID]bool
}
type blockingGateway struct {
	inner   gateway.Port
	entered chan struct{}
	resume  chan struct{}
}

func (b *blockingGateway) FetchInbox(ctx context.Context, r gateway.FetchRequest) (gateway.FetchResult, error) {
	close(b.entered)
	select {
	case <-b.resume:
		return b.inner.FetchInbox(ctx, r)
	case <-ctx.Done():
		return gateway.FetchResult{}, ctx.Err()
	}
}
func (b *blockingGateway) GetStatus(ctx context.Context, r gateway.StatusRequest) (gateway.Status, error) {
	return b.inner.GetStatus(ctx, r)
}

func (s *mailboxSource) FiscalSourceOpenBytes(_ context.Context, _ identity.RequestContext, id uuid.UUID, max int64) ([]byte, error) {
	if s.blocked[id] || len(s.raw[id]) == 0 || int64(len(s.raw[id])) > max {
		return nil, fiscal.ErrSource
	}
	return s.raw[id], nil
}
func (s *mailboxSource) FiscalSourceAllowedTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID) (bool, error) {
	if s.blocked[id] {
		return false, nil
	}
	var digest []byte
	var status string
	err := tx.QueryRow(ctx, `SELECT sha256,scan_status FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id).Scan(&digest, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	hash := sha256.Sum256(s.raw[id])
	return status == "CLEAN" && bytes.Equal(digest, hash[:]), nil
}

func TestSyntheticMailboxDurablePollAndConflict(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	tenant := h.CreateTenant("MBX" + uuid.NewString()[:6])
	actor := h.CreateActor("mbx-"+uuid.NewString()[:8], "Mock operator")
	h.CreateMembership(tenant, actor)
	provider := h.CreateTenantOrganization(tenant, "Synthetic Provider", "PROVIDER")
	rc := testRC(tenant, actor, provider)
	rc.Permissions[fiscal.PermissionMockManage] = struct{}{}
	rc.PermissionScopes[fiscal.PermissionMockManage] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: provider, Valid: true}}}
	source := &mailboxSource{raw: map[uuid.UUID][]byte{}, blocked: map[uuid.UUID]bool{}}
	codec, err := httpx.NewCursorCodec([]byte("synthetic-mailbox-native-test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	billingSvc, err := billingapp.New(billingapp.Deps{Pool: h.App, Repo: billingpg.New(), Cursors: codec})
	if err != nil {
		t.Fatal(err)
	}
	refresh := func(_ context.Context, _ pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		return rc, nil
	}
	inbox, err := fiscal.New(h.App, source, refresh, auditpg.New(), billingSvc)
	if err != nil {
		t.Fatal(err)
	}
	adapter := &mock.Adapter{Pool: h.App, Cursors: codec}
	var clockNanos atomic.Int64
	clockNanos.Store(time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC).UnixNano())
	clock := func() time.Time { return time.Unix(0, clockNanos.Load()).UTC() }
	svc, err := fiscal.NewMailboxService(inbox, adapter, clock, codec)
	if err != nil {
		t.Fatal(err)
	}
	box, err := svc.Create(ctx, rc, provider)
	if err != nil {
		t.Fatal(err)
	}
	keyOf := map[string]string{}
	docOf := map[string]uuid.UUID{}
	entryOf := map[string]uuid.UUID{}
	addDoc := func(key string) uuid.UUID {
		t.Helper()
		f, raw, e := mock.Lookup(key)
		if e != nil {
			t.Fatal(e)
		}
		if original, ok := docOf[f.SHA256]; ok {
			return original
		}
		objectKey := "fiscal/mock/" + uuid.NewString()
		var id uuid.UUID
		e = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'synthetic.xml','application/xml',$4,decode($5,'hex'),'secure','CLEAN') RETURNING id`, tenant, provider, objectKey, len(raw), f.SHA256).Scan(&id)
		if e != nil {
			t.Fatal(e)
		}
		source.raw[id] = raw
		docOf[f.SHA256] = id
		keyOf[f.SHA256] = objectKey
		return id
	}
	for _, key := range []string{"invoice-1", "invoice-2", "invoice-3", "invoice-1-duplicate", "invoice-1-altered"} {
		doc := addDoc(key)
		entry, enrollErr := svc.Enroll(ctx, rc, box.ID, box.RowVersion, key, doc)
		err = enrollErr
		if err != nil {
			t.Fatalf("enroll %s: %v", key, err)
		}
		entryOf[key] = entry.ID
		box.RowVersion++
	}
	replayed, err := svc.Enroll(ctx, rc, box.ID, 1, "invoice-1", docOf["428fe9ef739ee88ebf4033cdaec7a541761e4e8c487fe94b6cfb42aa737ce6b3"])
	if err != nil || replayed.ID != entryOf["invoice-1"] {
		t.Fatalf("same-envelope enrollment replay: %v %+v", err, replayed)
	}
	listed, err := svc.List(ctx, rc, &provider, "", 20)
	if err != nil || len(listed.Items) != 1 || listed.Items[0].ID != box.ID {
		t.Fatalf("scoped mailbox list: %v %+v", err, listed)
	}
	box, err = svc.SetEnabled(ctx, rc, box.ID, box.RowVersion, false)
	if err != nil || box.Enabled {
		t.Fatalf("disable mailbox: %v %+v", err, box)
	}
	if _, err = svc.Poll(ctx, rc, box.ID, box.RowVersion, "synthetic-disabled-run", 2); !errors.Is(err, fiscal.ErrForbidden) {
		t.Fatalf("disabled mailbox polled: %v", err)
	}
	box, err = svc.SetEnabled(ctx, rc, box.ID, box.RowVersion, true)
	if err != nil || !box.Enabled {
		t.Fatalf("enable mailbox: %v %+v", err, box)
	}
	poll := func(key string, page int) {
		t.Helper()
		run, e := svc.Poll(ctx, rc, box.ID, box.RowVersion, key, page)
		if e != nil {
			t.Fatalf("poll %s: %v", key, e)
		}
		if run.Status != "COMPLETE" {
			t.Fatalf("run state %s", run.Status)
		}
		var v int64
		if e = h.Admin.QueryRow(ctx, `SELECT row_version FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&v); e != nil {
			t.Fatal(e)
		}
		box.RowVersion = v
	}
	adapter.Fault = func(context.Context, gateway.FetchRequest) error { return mock.ErrUnavailable }
	if _, err = svc.Poll(ctx, rc, box.ID, box.RowVersion, "synthetic-run-fail01", 2); !errors.Is(err, mock.ErrUnavailable) {
		t.Fatalf("transient transport: %v", err)
	}
	var attempts int
	var outcome string
	var next *time.Time
	if err = h.Admin.QueryRow(ctx, `SELECT attempt_count,outcome,next_eligible_at FROM fiscal.mock_entry WHERE mailbox_id=$1 AND sequence_no=1`, box.ID).Scan(&attempts, &outcome, &next); err != nil || attempts != 1 || outcome != "RETRY_PENDING" || next == nil {
		t.Fatalf("durable retry %d %s %v %v", attempts, outcome, next, err)
	}
	if _, err = svc.Poll(ctx, rc, box.ID, box.RowVersion, "synthetic-run-tooearly", 2); !errors.Is(err, fiscal.ErrMockBackoff) {
		t.Fatalf("backoff bypass: %v", err)
	}
	clockNanos.Store(next.Add(time.Second).UnixNano())
	adapter.Fault = nil
	firstDoc := docOf["428fe9ef739ee88ebf4033cdaec7a541761e4e8c487fe94b6cfb42aa737ce6b3"]
	source.blocked[firstDoc] = true
	if _, err = svc.Poll(ctx, rc, box.ID, box.RowVersion, "synthetic-run-hidden", 2); !errors.Is(err, fiscal.ErrSource) {
		t.Fatalf("source denial: %v", err)
	}
	var deniedCheckpoint int
	if err = h.Admin.QueryRow(ctx, `SELECT committed_sequence FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&deniedCheckpoint); err != nil || deniedCheckpoint != 0 {
		t.Fatalf("source denial skipped entry: %d %v", deniedCheckpoint, err)
	}
	delete(source.blocked, firstDoc)
	firstRunVersion := box.RowVersion
	poll("synthetic-run-0001", 2)
	poll("synthetic-run-0002", 2)
	poll("synthetic-run-0003", 2)
	var sequence int
	if err = h.Admin.QueryRow(ctx, `SELECT committed_sequence FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&sequence); err != nil || sequence != 5 {
		t.Fatalf("committed sequence %d %v", sequence, err)
	}
	var imported, duplicates, conflicts int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FILTER(WHERE outcome='IMPORTED'),count(*) FILTER(WHERE outcome='DUPLICATE'),count(*) FILTER(WHERE outcome='CONFLICT') FROM fiscal.mock_entry WHERE mailbox_id=$1`, box.ID).Scan(&imported, &duplicates, &conflicts); err != nil || imported != 3 || duplicates != 1 || conflicts != 1 {
		t.Fatalf("outcomes %d/%d/%d %v", imported, duplicates, conflicts, err)
	}
	var reviews int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM fiscal.review_inbox WHERE tenant_id=$1`, tenant).Scan(&reviews); err != nil || reviews != 3 {
		t.Fatalf("review rows %d %v", reviews, err)
	}
	detail, err := svc.Get(ctx, rc, box.ID)
	if err != nil || len(detail.Entries) != 5 {
		t.Fatalf("detail %v %+v", err, detail)
	}
	events, err := svc.History(ctx, rc, box.ID, "", 3)
	if err != nil || len(events.Items) != 3 || events.NextCursor == nil {
		t.Fatalf("history %v %+v", err, events)
	}
	source.blocked[docOf["428fe9ef739ee88ebf4033cdaec7a541761e4e8c487fe94b6cfb42aa737ce6b3"]] = true
	if _, err = svc.Get(ctx, rc, box.ID); !errors.Is(err, fiscal.ErrMockMailbox) {
		t.Fatalf("hidden detail %v", err)
	}
	if _, err = svc.Poll(ctx, rc, box.ID, firstRunVersion, "synthetic-run-0001", 2); !errors.Is(err, fiscal.ErrSource) && !errors.Is(err, fiscal.ErrMockMailbox) {
		t.Fatalf("revoked replay %v", err)
	}
	delete(source.blocked, docOf["428fe9ef739ee88ebf4033cdaec7a541761e4e8c487fe94b6cfb42aa737ce6b3"])
	blockedGateway := &blockingGateway{inner: adapter, entered: make(chan struct{}), resume: make(chan struct{})}
	blockedService, err := fiscal.NewMailboxService(inbox, blockedGateway, clock, codec)
	if err != nil {
		t.Fatal(err)
	}
	blockedErr := make(chan error, 1)
	go func() {
		_, e := blockedService.Poll(ctx, rc, box.ID, box.RowVersion, "synthetic-run-blocked", 2)
		blockedErr <- e
	}()
	<-blockedGateway.entered
	if _, err = svc.Poll(ctx, rc, box.ID, box.RowVersion, "synthetic-run-contend", 2); !errors.Is(err, fiscal.ErrMockBusy) {
		t.Fatalf("concurrent poll: %v", err)
	}
	clockNanos.Store(clock().Add(3 * time.Minute).UnixNano())
	if _, err = svc.Poll(ctx, rc, box.ID, box.RowVersion, "synthetic-run-recover", 2); err != nil {
		t.Fatalf("lease recovery: %v", err)
	}
	close(blockedGateway.resume)
	if err = <-blockedErr; !errors.Is(err, fiscal.ErrMockLease) {
		t.Fatalf("expired poll committed: %v", err)
	}
	if err = h.Admin.QueryRow(ctx, `SELECT committed_sequence FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&sequence); err != nil || sequence != 5 {
		t.Fatalf("lease changed checkpoint: %d %v", sequence, err)
	}
	var moneyRows int
	if err = h.Admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM billing.invoice WHERE tenant_id=$1)+(SELECT count(*) FROM billing.invoice_claim WHERE tenant_id=$1)+(SELECT count(*) FROM claim.claim WHERE tenant_id=$1)+(SELECT count(*) FROM billing.payment_record WHERE tenant_id=$1)`, tenant).Scan(&moneyRows); err != nil || moneyRows != 0 {
		t.Fatalf("synthetic retrieval changed financial rows: %d %v", moneyRows, err)
	}
}
