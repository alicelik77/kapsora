package application_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// The real document disclosure check assesses ownership, scan state and
// retention, while OpenBytes checks the digest. It does not compare the DB
// digest a second time after returning bytes. This source models that gap.
type reviewMailboxSource struct {
	*mailboxSource
	afterOpen func(uuid.UUID)
}

func (s *reviewMailboxSource) FiscalSourceOpenBytes(ctx context.Context, rc identity.RequestContext, id uuid.UUID, max int64) ([]byte, error) {
	raw, err := s.mailboxSource.FiscalSourceOpenBytes(ctx, rc, id, max)
	if err == nil && s.afterOpen != nil {
		s.afterOpen(id)
	}
	return raw, err
}

func (s *reviewMailboxSource) FiscalSourceAllowedTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID) (bool, error) {
	if s.blocked[id] {
		return false, nil
	}
	var status string
	err := tx.QueryRow(ctx, `SELECT scan_status FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return status == "CLEAN", err
}

func TestReviewSyntheticMailboxDigestDriftAndFailedReplay(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	tenant := h.CreateTenant("MBR" + uuid.NewString()[:6])
	actor := h.CreateActor("mbr-"+uuid.NewString()[:8], "Review operator")
	h.CreateMembership(tenant, actor)
	provider := h.CreateTenantOrganization(tenant, "Review Provider", "PROVIDER")
	rc := testRC(tenant, actor, provider)
	rc.Permissions[fiscal.PermissionMockManage] = struct{}{}
	rc.PermissionScopes[fiscal.PermissionMockManage] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: provider, Valid: true}}}
	codec, err := httpx.NewCursorCodec([]byte("synthetic-mailbox-review-secret"))
	if err != nil {
		t.Fatal(err)
	}
	billingSvc, err := billingapp.New(billingapp.Deps{Pool: h.App, Repo: billingpg.New(), Cursors: codec})
	if err != nil {
		t.Fatal(err)
	}
	source := &reviewMailboxSource{mailboxSource: &mailboxSource{raw: map[uuid.UUID][]byte{}, blocked: map[uuid.UUID]bool{}}}
	inbox, err := fiscal.New(h.App, source, func(_ context.Context, _ pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
		return rc, nil
	}, auditpg.New(), billingSvc)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := fiscal.NewMailboxService(inbox, &mock.Adapter{Pool: h.App, Cursors: codec}, func() time.Time { return time.Now().UTC() }, codec)
	if err != nil {
		t.Fatal(err)
	}
	box, err := svc.Create(ctx, rc, provider)
	if err != nil {
		t.Fatal(err)
	}
	addDoc := func(key string) (uuid.UUID, string) {
		t.Helper()
		f, raw, e := mock.Lookup(key)
		if e != nil {
			t.Fatal(e)
		}
		var id uuid.UUID
		e = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'synthetic.xml','application/xml',$4,decode($5,'hex'),'secure','CLEAN') RETURNING id`, tenant, provider, "fiscal/review/"+uuid.NewString(), len(raw), f.SHA256).Scan(&id)
		if e != nil {
			t.Fatal(e)
		}
		source.raw[id] = raw
		return id, f.SHA256
	}
	first, firstHash := addDoc("invoice-1")
	second, _ := addDoc("invoice-2")
	changeHash := func(id uuid.UUID, hash string) {
		t.Helper()
		if _, e := h.Admin.Exec(ctx, `UPDATE document.object SET sha256=decode($2,'hex') WHERE id=$1`, id, hash); e != nil {
			t.Fatal(e)
		}
	}
	other := sha256.Sum256([]byte("different stored document bytes"))
	otherHex := hex.EncodeToString(other[:])
	// Simulate the metadata change immediately after verified bytes leave the
	// read path, before enrollment's locked persistence transaction.
	t.Run("enrollment digest drift", func(t *testing.T) {
		source.afterOpen = func(id uuid.UUID) {
			if id == first {
				changeHash(id, otherHex)
			}
		}
		_, e := svc.Enroll(ctx, rc, box.ID, box.RowVersion, "invoice-1", first)
		if !errors.Is(e, fiscal.ErrSource) {
			t.Errorf("enrollment committed after source digest changed: %v", e)
		}
		changeHash(first, firstHash)
		source.afterOpen = nil
	})
	// Establish a clean two-entry run even if the first regression failed.
	var count int
	if e := h.Admin.QueryRow(ctx, `SELECT count(*) FROM fiscal.mock_entry WHERE mailbox_id=$1`, box.ID).Scan(&count); e != nil {
		t.Fatal(e)
	}
	if count == 0 {
		if _, e := svc.Enroll(ctx, rc, box.ID, box.RowVersion, "invoice-1", first); e != nil {
			t.Fatal(e)
		}
		box.RowVersion++
	} else {
		if e := h.Admin.QueryRow(ctx, `SELECT row_version FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&box.RowVersion); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := svc.Enroll(ctx, rc, box.ID, box.RowVersion, "invoice-2", second); e != nil {
		t.Fatal(e)
	}
	box.RowVersion++
	t.Run("persisted provenance is immutable", func(t *testing.T) {
		if _, e := h.Admin.Exec(ctx, `UPDATE fiscal.mock_entry SET raw_sha256=decode($2,'hex') WHERE mailbox_id=$1 AND sequence_no=1`, box.ID, otherHex); e == nil {
			t.Error("entry digest identity was mutable")
		}
		if _, e := h.Admin.Exec(ctx, `UPDATE fiscal.mock_mailbox SET fixture_version=fixture_version+1 WHERE id=$1`, box.ID); e == nil {
			t.Error("mailbox fixture identity was mutable")
		}
	})
	// A failed run has already committed sequence 1. Its receipt must cease to
	// be disclosable when that source is later revoked.
	t.Run("failed partial run replay", func(t *testing.T) {
		source.blocked[second] = true
		key := "review-partial-run-01"
		version := box.RowVersion
		if _, e := svc.Poll(ctx, rc, box.ID, version, key, 2); !errors.Is(e, fiscal.ErrSource) {
			t.Fatalf("wanted second-source failure, got %v", e)
		}
		delete(source.blocked, second)
		var committed int
		if e := h.Admin.QueryRow(ctx, `SELECT committed_sequence FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&committed); e != nil || committed != 1 {
			t.Fatalf("expected first entry durable, got %d, %v", committed, e)
		}
		source.blocked[first] = true
		_, e := svc.Poll(ctx, rc, box.ID, version, key, 2)
		if !errors.Is(e, fiscal.ErrSource) && !errors.Is(e, fiscal.ErrMockMailbox) {
			t.Errorf("failed run replay disclosed after first source loss: %v", e)
		}
		delete(source.blocked, first)
	})
	t.Run("poll digest drift", func(t *testing.T) {
		var currentVersion int64
		if e := h.Admin.QueryRow(ctx, `SELECT row_version FROM fiscal.mock_mailbox WHERE id=$1`, box.ID).Scan(&currentVersion); e != nil {
			t.Fatal(e)
		}
		source.afterOpen = func(id uuid.UUID) {
			if id == second {
				changeHash(id, otherHex)
			}
		}
		_, e := svc.Poll(ctx, rc, box.ID, currentVersion, "review-drift-poll-01", 1)
		if !errors.Is(e, fiscal.ErrSource) {
			t.Errorf("poll committed after source digest changed: %v", e)
		}
	})
	t.Run("inactive provider read", func(t *testing.T) {
		if _, e := h.Admin.Exec(ctx, `UPDATE directory.tenant_organization SET status='SUSPENDED' WHERE tenant_id=$1 AND id=$2`, tenant, provider); e != nil {
			t.Fatal(e)
		}
		if _, e := svc.Get(ctx, rc, box.ID); !errors.Is(e, fiscal.ErrMockMailbox) {
			t.Errorf("inactive provider mailbox detail disclosed: %v", e)
		}
		if _, e := svc.History(ctx, rc, box.ID, "", 10); !errors.Is(e, fiscal.ErrMockMailbox) {
			t.Errorf("inactive provider mailbox history disclosed: %v", e)
		}
	})
}
