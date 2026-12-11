package dbtests

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

func TestMedicalReportProtectionMigrationBackfillsDanglingLinksAndKeepsTenantRLS(t *testing.T) {
	h := dbtest.NewAtVersion(t, 71)
	ctx := context.Background()
	a := h.CreateTenant("REPORT_PROTECT_A")
	b := h.CreateTenant("REPORT_PROTECT_B")
	var objectA, objectB uuid.UUID
	for _, item := range []struct {
		tenant uuid.UUID
		out    *uuid.UUID
		key    string
	}{{a, &objectA, "legacy-a"}, {b, &objectB, "legacy-b"}} {
		if err := h.Admin.QueryRow(ctx, `INSERT INTO document.object
 (tenant_id,object_key,original_filename,content_type,classification)
 VALUES($1,$2,'legacy.pdf','application/pdf','PERSONAL') RETURNING id`,
			item.tenant, item.key).Scan(item.out); err != nil {
			t.Fatal(err)
		}
	}
	h.AdminExec(`UPDATE document.object SET scan_status='CLEAN', bucket='secure',
 byte_size=1, sha256=decode(repeat('00',32),'hex') WHERE tenant_id=$1 AND id=$2`, a, objectA)
	dangling := uuid.New()
	var linkID uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO document.link
 (tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
 VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT') RETURNING id`,
		a, objectA, dangling).Scan(&linkID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Admin.Exec(ctx, `INSERT INTO document.link
 (tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
 VALUES($1,$2,'INVOICE',$3,'INVOICE')`, b, objectB, uuid.New()); err != nil {
		t.Fatal(err)
	}
	status, err := dbmigrate.UpTo(h.AdminURL, 72)
	if err != nil || status.Version != 72 || status.Dirty {
		t.Fatalf("upgrade: %+v %v", status, err)
	}
	var protected uuid.UUID
	if err := h.Admin.QueryRow(ctx, `SELECT report_id FROM document.medical_report_protection
 WHERE tenant_id=$1 AND object_id=$2`, a, objectA).Scan(&protected); err != nil || protected != dangling {
		t.Fatalf("dangling legacy relation: %v, %v", protected, err)
	}
	if err := h.AppTx(a, func(ctx context.Context, tx pgx.Tx) error {
		before, err := sqlcgen.New(tx).CountCleanMedicalReportDocuments(ctx,
			sqlcgen.CountCleanMedicalReportDocumentsParams{TenantID: a, ReportID: dangling, ReportType: "MEDICAL_REPORT"})
		if err != nil {
			return err
		}
		if before != 1 {
			t.Errorf("active clean link count = %d, want 1", before)
		}
		_, err = tx.Exec(ctx, `DELETE FROM document.link WHERE tenant_id=$1 AND id=$2`, a, linkID)
		if err != nil {
			return err
		}
		after, err := sqlcgen.New(tx).CountCleanMedicalReportDocuments(ctx,
			sqlcgen.CountCleanMedicalReportDocumentsParams{TenantID: a, ReportID: dangling, ReportType: "MEDICAL_REPORT"})
		if err != nil {
			return err
		}
		if after != 0 {
			t.Errorf("retained protection counted as active attachment: %d", after)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		tenant uuid.UUID
		want   int
	}{{a, 1}, {b, 0}} {
		if err := h.AppTx(item.tenant, func(ctx context.Context, tx pgx.Tx) error {
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM document.medical_report_protection`).Scan(&count); err != nil {
				return err
			}
			if count != item.want {
				t.Errorf("tenant %s sees %d protections, want %d", item.tenant, count, item.want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
