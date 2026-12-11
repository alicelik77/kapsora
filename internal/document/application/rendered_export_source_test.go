package application_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/document/domain"
)

func TestRenderedExportLinkBindsFreshSourceToPersistedExport(t *testing.T) {
	f := newFixture(t)
	exportA, exportB := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{exportA, exportB} {
		f.h.AdminExec(`INSERT INTO report.export
			(id,tenant_id,kind,provider_organization_id,requested_by,expires_at,watermark)
			VALUES ($1,$2,'CLAIMS',$3,$4,$5,$6)`, id, f.tenant, f.organization,
			f.actor, time.Now().UTC().Add(time.Hour), "KAPSORA TEST EXPORT "+id.String())
	}
	owner := f.organization
	source, err := f.svc.StoreRenderedExport(t.Context(), f.tenant, exportA, "CLAIMS",
		application.RenderedFile{Filename: "export.csv", ContentType: "text/csv",
			Classification: domain.ClassInternal, Body: []byte("a,b\n1,2\n"),
			OwnerOrganizationID: &owner})
	if err != nil {
		t.Fatalf("store rendered export: %v", err)
	}
	link, err := f.svc.LinkRenderedExport(t.Context(), source, "export test")
	if err != nil {
		t.Fatalf("link rendered export: %v", err)
	}
	if link.AggregateID != exportA || link.ObjectID != source.DocumentID() {
		t.Fatalf("link escaped source binding: %+v", link)
	}
	var otherLinks int
	if err := f.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM document.link
		WHERE tenant_id=$1 AND aggregate_id=$2`, f.tenant, exportB).Scan(&otherLinks); err != nil {
		t.Fatal(err)
	}
	if otherLinks != 0 {
		t.Fatalf("same-owner wrong export received %d links", otherLinks)
	}
	if _, err := f.svc.LinkRenderedExport(t.Context(), application.RenderedExportSource{}, "forged"); err == nil {
		t.Fatal("zero source was accepted")
	}
}
