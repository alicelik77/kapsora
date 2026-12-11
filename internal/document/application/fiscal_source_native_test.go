package application_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

// Keep the byte-tamper cases independent of an optional local MinIO service.
func newFiscalSourceFixture(t *testing.T) *fixture {
	t.Helper()
	f := newBase(t)
	f.memory = objectstore.NewMemory()
	f.recorder = newRecordingStore(f.memory, f.secure)
	f.store = f.recorder
	f.fake = newFakeScanner()
	f.scanner = f.fake
	f.build(t)
	return f
}

func fiscalAllowed(t *testing.T, f *fixture, rc identity.RequestContext, id uuid.UUID) (bool, error) {
	t.Helper()
	var allowed bool
	err := f.h.AppTx(f.tenant, func(ctx context.Context, tx pgx.Tx) error {
		if err := documentgraph.Lock(ctx, tx, f.tenant); err != nil {
			return err
		}
		var err error
		allowed, err = f.svc.FiscalSourceAllowedTx(ctx, tx, rc, id)
		return err
	})
	return allowed, err
}

func TestFiscalSourceOpenBytesVerifiesBoundaryAndCurrentRead(t *testing.T) {
	f := newFiscalSourceFixture(t)
	rc := f.rc()
	content := []byte("synthetic source bytes")
	doc := f.upload(t, rc, content, application.NewUploadInput{})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.FiscalSourceOpenBytes(t.Context(), rc, doc.Object.ID, int64(len(content)))
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("exact bounded read: bytes=%q err=%v", got, err)
	}
	if got, err := f.svc.FiscalSourceOpenBytes(t.Context(), rc, doc.Object.ID, int64(len(content)-1)); err == nil || got != nil {
		t.Fatalf("undersized bound returned bytes=%q err=%v", got, err)
	}
	if got, err := f.svc.FiscalSourceOpenBytes(t.Context(), rc, doc.Object.ID, 16<<20+1); err == nil || got != nil {
		t.Fatalf("oversized bound returned bytes=%q err=%v", got, err)
	}
	revoked := rc
	revoked.Permissions = map[string]struct{}{}
	revoked.PermissionScopes = nil
	if got, err := f.svc.FiscalSourceOpenBytes(t.Context(), revoked, doc.Object.ID, 1024); err == nil || got != nil {
		t.Fatalf("revoked read returned bytes=%q err=%v", got, err)
	}
	foreign := rc
	foreign.TenantID = uuid.New()
	if got, err := f.svc.FiscalSourceOpenBytes(t.Context(), foreign, doc.Object.ID, 1024); err == nil || got != nil {
		t.Fatalf("foreign tenant read returned bytes=%q err=%v", got, err)
	}
	// Metadata remains the originally scanned size and digest. Same-length and
	// longer secure-store replacements must both be rejected by the bridge.
	for _, tampered := range [][]byte{[]byte("synthetic source byteZ"), []byte("synthetic source bytes EXTRA")} {
		f.memory.Put(f.secure, doc.Object.ObjectKey, tampered)
		if got, err := f.svc.FiscalSourceOpenBytes(t.Context(), rc, doc.Object.ID, 1024); err == nil || got != nil {
			t.Fatalf("tampered secure bytes returned bytes=%q err=%v", got, err)
		}
	}
}

func TestFiscalSourceAllowedTxRechecksScopeAndCanonicalPurge(t *testing.T) {
	f := newFiscalSourceFixture(t)
	owner := f.scopedRC(f.organization)
	content := []byte("source held under one provider")
	doc := f.upload(t, owner, content, application.NewUploadInput{OwnerOrganizationID: &f.organization})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := fiscalAllowed(t, f, owner, doc.Object.ID); err != nil || !ok {
		t.Fatalf("owner clean source allowed=%t err=%v", ok, err)
	}
	foreignProvider := f.scopedRC(f.other)
	if ok, err := fiscalAllowed(t, f, foreignProvider, doc.Object.ID); err != nil || ok {
		t.Fatalf("foreign provider allowed=%t err=%v", ok, err)
	}
	revoked := owner
	revoked.Permissions = map[string]struct{}{}
	revoked.PermissionScopes = nil
	if ok, err := fiscalAllowed(t, f, revoked, doc.Object.ID); err != nil || ok {
		t.Fatalf("revoked document read allowed=%t err=%v", ok, err)
	}
	canonical := f.fetch(t, doc.Object.ID)
	alias := uuid.New()
	f.h.AdminExec(`INSERT INTO document.object
		(id,tenant_id,object_key,bucket,classification,original_filename,content_type,
		 owner_tenant_organization_id,byte_size,sha256,scan_status,duplicate_of_object_id)
		VALUES($1,$2,$3,'secure','INTERNAL','alias.xml','application/xml',
		 $4,$5,$6,'CLEAN',$7)`, alias, f.tenant, canonical.ObjectKey,
		f.organization, *canonical.ByteSize, canonical.SHA256, canonical.ID)
	if ok, err := fiscalAllowed(t, f, owner, alias); err != nil || !ok {
		t.Fatalf("clean alias allowed=%t err=%v", ok, err)
	}
	f.h.AdminExec(`UPDATE document.object SET purge_pending_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, f.tenant, canonical.ID)
	if ok, err := fiscalAllowed(t, f, owner, alias); err != nil || ok {
		t.Fatalf("alias with canonical purge pending allowed=%t err=%v", ok, err)
	}
}

func TestFiscalSourceAllowedTxPreservesRetainedProtection(t *testing.T) {
	for _, tc := range []struct {
		name, filename, relation string
	}{
		{"invoice", "invoice.xml", `INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id) VALUES($1,$2,$3)`},
		{"report", "report.xml", `INSERT INTO document.medical_report_protection(tenant_id,object_id,report_id) VALUES($1,$2,$3)`},
		{"provision", "provizyon-synthetic-r1.pdf", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFiscalSourceFixture(t)
			rc := f.rc()
			doc := f.upload(t, rc, []byte("protected source "+tc.name), application.NewUploadInput{OriginalFilename: "source.xml"})
			if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
				t.Fatal(err)
			}
			if ok, err := fiscalAllowed(t, f, rc, doc.Object.ID); err != nil || !ok {
				t.Fatalf("baseline source allowed=%t err=%v", ok, err)
			}
			if tc.relation != "" {
				f.h.AdminExec(tc.relation, f.tenant, doc.Object.ID, uuid.New())
			} else {
				// A provision-prefixed file without its source artifact is never public.
				f.h.AdminExec(`UPDATE document.object SET original_filename=$3 WHERE tenant_id=$1 AND id=$2`,
					f.tenant, doc.Object.ID, tc.filename)
			}
			ok, err := fiscalAllowed(t, f, rc, doc.Object.ID)
			if ok {
				t.Fatalf("%s protection allowed source (err=%v)", tc.name, err)
			}
		})
	}
}
