package application_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/document/domain"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

func TestLocalUploadScanAndAuthenticatedByteRead(t *testing.T) {
	f := newBase(t)
	local, err := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir(), MaxUploadBytes: 25 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	f.store = local
	f.local = true
	f.fake = newFakeScanner()
	f.scanner = f.fake
	f.build(t)
	rc := f.rc()
	content := []byte("private local document")
	digest := sha256.Sum256(content)
	reservation, err := f.svc.CreateUpload(t.Context(), rc, application.NewUploadInput{
		OriginalFilename: "evidence.txt", ContentType: "text/plain",
		ByteSize: int64(len(content)), Classification: domain.ClassInternal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reservation.Upload == nil || reservation.Upload.URL != "/api/v1/documents/"+reservation.Document.Object.ID.String()+"/bytes" {
		t.Fatalf("local upload route: %+v", reservation.Upload)
	}
	id := reservation.Document.Object.ID
	if err := f.svc.PutLocalBytes(t.Context(), rc, id, "text/plain", bytes.NewReader(content), int64(len(content)), application.DocumentAccess{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CompleteUpload(t.Context(), rc, id, hex.EncodeToString(digest[:]), int64(len(content))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.OpenBytes(t.Context(), rc, id, application.DownloadRequest{}); !errors.Is(err, application.ErrNotScanned) {
		t.Fatalf("unscanned read: %v", err)
	}
	// Simulate a crash after the atomic move but before the CLEAN row commits.
	if err := local.Move(t.Context(), "quarantine", reservation.Document.Object.ObjectKey,
		"secure", reservation.Document.Object.ObjectKey); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, id); err != nil {
		t.Fatal(err)
	}
	reader, doc, err := f.svc.OpenBytes(t.Context(), rc, id, application.DownloadRequest{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Errorf("close local document reader: %v", err)
		}
	})
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, content) || doc.Object.ScanStatus != domain.ScanClean {
		t.Fatalf("read status=%s bytes=%q", doc.Object.ScanStatus, got)
	}
	if exists, err := local.Exists(t.Context(), "quarantine", reservation.Document.Object.ObjectKey); err != nil || exists {
		t.Fatalf("quarantine retained: %t %v", exists, err)
	}
	otherTenant := rc
	otherTenant.TenantID = uuid.New()
	if _, _, err := f.svc.OpenBytes(t.Context(), otherTenant, id, application.DownloadRequest{}); err == nil {
		t.Fatal("another tenant read local bytes")
	}
	noRead := rc
	noRead.Permissions = map[string]struct{}{}
	noRead.PermissionScopes = nil
	if _, _, err := f.svc.OpenBytes(t.Context(), noRead, id, application.DownloadRequest{}); err == nil {
		t.Fatal("revoked document permission read local bytes")
	}
}
