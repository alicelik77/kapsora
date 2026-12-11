package application_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/document/application"
)

// ScanHistory has no ordinary HTTP route, but it is still an application read
// surface. A retained dangling report identity must not reveal scan metadata.
func TestReportAttachmentScanHistoryFailsClosedForDanglingProtection(t *testing.T) {
	f := newFixture(t)
	document := f.upload(t, f.rc(), []byte("scan history clinical"), application.NewUploadInput{})
	f.h.AdminExec(`INSERT INTO document.medical_report_protection
 (tenant_id,object_id,report_id) VALUES($1,$2,$3)`, f.tenant, document.Object.ID, uuid.New())
	if history, err := f.svc.ScanHistory(t.Context(), f.rc(), document.Object.ID); !errors.Is(err, application.ErrObjectNotFound) || len(history) != 0 {
		t.Fatalf("dangling protected scan history: rows=%d err=%v", len(history), err)
	}
}
