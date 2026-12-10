package application_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/document/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestDocumentNativeTenantOwnedAllowanceNeedsValidReadProvenance(t *testing.T) {
	f := newFixture(t)
	owner := f.rc()
	doc := f.upload(t, owner, []byte("tenant owned document"), application.NewUploadInput{})
	if doc.Object.OwnerOrganizationID != nil {
		t.Fatalf("tenant owner changed: %v", doc.Object.OwnerOrganizationID)
	}
	provider := f.scopedRC(f.organization)
	if _, err := f.svc.GetDocument(t.Context(), provider, doc.Object.ID); err != nil {
		t.Fatalf("valid organization cannot read tenant-owned document: %v", err)
	}
	provider.PermissionScopes[application.PermissionRead] = nil
	if _, err := f.svc.GetDocument(t.Context(), provider, doc.Object.ID); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("explicit deny saw tenant-owned document: %v", err)
	}
	page, err := f.svc.ListDocuments(t.Context(), provider, application.Filter{Limit: 1})
	if !errors.Is(err, identity.ErrPermissionDenied) || len(page.Items) != 0 {
		t.Fatalf("denied list showed tenant-owned page: %+v, %v", page, err)
	}
}

func TestDocumentNativeUploadDigestUsesUploadGrantAndReturnedOwner(t *testing.T) {
	f := newFixture(t)
	content := []byte("same digest across providers")
	ownerA := f.scopedRC(f.organization)
	doc := f.upload(t, ownerA, content, application.NewUploadInput{})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatalf("scan canonical: %v", err)
	}
	digest := sha256.Sum256(content)
	input := application.NewUploadInput{OriginalFilename: "same.pdf", ContentType: "application/pdf",
		Classification: domain.ClassInternal, ByteSize: int64(len(content)), SHA256: hex.EncodeToString(digest[:])}
	hit, err := f.svc.CreateUpload(t.Context(), ownerA, input)
	if err != nil || hit.Upload != nil || hit.Document.Object.ID != doc.Object.ID {
		t.Fatalf("eligible digest did not return canonical object: %+v, %v", hit, err)
	}
	ownerB := f.scopedRC(f.other)
	other, err := f.svc.CreateUpload(t.Context(), ownerB, input)
	if err != nil || other.Upload == nil || other.Document.Object.ID == doc.Object.ID ||
		other.Document.Object.OwnerOrganizationID == nil || *other.Document.Object.OwnerOrganizationID != f.other {
		t.Fatalf("digest crossed upload grant: %+v, %v", other, err)
	}
}

func TestDocumentNativeMultipleUploadOwnersRequireSelectionAndScanHistoryUsesRead(t *testing.T) {
	f := newFixture(t)
	actor := f.scopedRC(f.organization)
	actor.PermissionScopes[application.PermissionUpload] = append(actor.PermissionScopes[application.PermissionUpload],
		identity.Scope{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true}})
	input := application.NewUploadInput{OriginalFilename: "scope.pdf", ContentType: "application/pdf",
		Classification: domain.ClassInternal, ByteSize: 4}
	if _, err := f.svc.CreateUpload(t.Context(), actor, input); err == nil {
		t.Fatal("multiple upload owners defaulted silently")
	}
	input.OwnerOrganizationID = &f.organization
	doc := f.upload(t, actor, []byte("data"), input)
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if history, err := f.svc.ScanHistory(t.Context(), actor, doc.Object.ID); err != nil || len(history) == 0 {
		t.Fatalf("read-scoped scan history failed: %v, %v", history, err)
	}
	actor.PermissionScopes[application.PermissionRead] = []identity.Scope{{
		Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.other, Valid: true},
	}}
	if _, err := f.svc.ScanHistory(t.Context(), actor, doc.Object.ID); !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("scan history borrowed upload scope: %v", err)
	}
}
