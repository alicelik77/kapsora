package dbtests

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

// 087 must install before 088 introduces the durable purge-intent column.
func TestDocumentReferenceGuardMigration(t *testing.T) {
	h := dbtest.NewAtVersion(t, 86)
	status, err := dbmigrate.UpTo(h.AdminURL, 87)
	if err != nil || status.Version != 87 || status.Dirty {
		t.Fatalf("upgrade to 087: %+v %v", status, err)
	}
	ctx := context.Background()
	for _, target := range []struct{ table, trigger string }{
		{"document.link", "tg_document_reference_link"},
		{"billing.invoice", "tg_invoice_document_reference"},
		{"billing.reimbursement", "tg_reimbursement_document_reference"},
		{"accommodation.no_show", "tg_no_show_document_reference"},
		{"service.provision_artifact", "tg_provision_artifact_document_reference"},
		{"service.provision_signature", "tg_provision_signature_document_reference"},
		{"report.export", "tg_export_document_reference"},
		{"service.service_request", "tg_service_request_held_person"},
		{"health.medical_report", "tg_medical_report_held_person"},
		{"claim.claim", "tg_claim_held_person"},
		{"accommodation.booking", "tg_booking_held_person"},
		{"health.health_case", "tg_health_case_held_person"},
		{"billing.reimbursement", "tg_reimbursement_held_person"},
		{"billing.invoice_claim", "tg_invoice_claim_held_person"},
	} {
		var installed bool
		if err := h.Admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_trigger
			WHERE tgrelid=$1::regclass AND tgname=$2 AND NOT tgisinternal)`, target.table, target.trigger).Scan(&installed); err != nil {
			t.Fatal(err)
		}
		if !installed {
			t.Errorf("missing reference guard %s on %s", target.trigger, target.table)
		}
	}

	tenant := h.CreateTenant("REFERENCE_GUARD_087")
	object := uuid.New()
	if _, err := h.Admin.Exec(ctx, `INSERT INTO document.object
		(id,tenant_id,object_key,original_filename,content_type)
		VALUES($1,$2,$3,'evidence.pdf','application/pdf')`, object, tenant, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	link := uuid.New()
	if _, err := h.Admin.Exec(ctx, `INSERT INTO document.link
		(id,tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,$3,'SERVICE_REQUEST',$4,'RECEIPT')`, link, tenant, object, uuid.New()); err != nil {
		t.Fatalf("ordinary pending attachment should remain valid: %v", err)
	}
	if _, err := h.Admin.Exec(ctx, `UPDATE document.object SET purged_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, tenant, object); err != nil {
		t.Fatal(err)
	}
	_, err = h.Admin.Exec(ctx, `INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'SERVICE_REQUEST',$3,'OTHER')`, tenant, object, uuid.New())
	dbtest.ExpectSQLState(t, err, dbtest.SQLStateCheckViolation, "purged logical object")
	provider := h.CreateTenantOrganization(tenant, "Reference guard provider", "PROVIDER")
	_, err = h.Admin.Exec(ctx, `INSERT INTO billing.invoice
		(tenant_id,provider_organization_id,invoice_number,invoice_date,fiscal_year,
		provider_tax_id_hash,line_extension_amount,tax_amount,payable_amount,document_id)
		VALUES($1,$2,'GUARD-087','2026-03-17',2026,sha256('GUARD-087'::bytea),1,0,1,$3)`,
		tenant, provider, object)
	dbtest.ExpectSQLState(t, err, dbtest.SQLStateCheckViolation, "purged direct invoice reference")
	alias := uuid.New()
	if _, err := h.Admin.Exec(ctx, `INSERT INTO document.object
		(id,tenant_id,object_key,original_filename,content_type,duplicate_of_object_id)
		VALUES($1,$2,$3,'alias.pdf','application/pdf',$4)`, alias, tenant, uuid.NewString(), object); err != nil {
		t.Fatal(err)
	}
	_, err = h.Admin.Exec(ctx, `INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'SERVICE_REQUEST',$3,'ALIAS')`, tenant, alias, uuid.New())
	dbtest.ExpectSQLState(t, err, dbtest.SQLStateCheckViolation, "purged canonical object")
	_, err = h.Admin.Exec(ctx, `UPDATE document.link SET purpose='unchanged reference'
		WHERE tenant_id=$1 AND id=$2`, tenant, link)
	if err != nil {
		t.Fatalf("unchanged historic reference should remain writable: %v", err)
	}
}

func TestDocumentReferenceGuardRejectsDurablePurgeIntent(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	tenant := h.CreateTenant("REFERENCE_GUARD_INTENT")
	object := uuid.New()
	if _, err := h.Admin.Exec(ctx, `INSERT INTO document.object
		(id,tenant_id,object_key,original_filename,content_type,purge_pending_at)
		VALUES($1,$2,$3,'pending.pdf','application/pdf',clock_timestamp())`, object, tenant, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	_, err := h.Admin.Exec(ctx, `INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'SERVICE_REQUEST',$3,'RECEIPT')`, tenant, object, uuid.New())
	dbtest.ExpectSQLState(t, err, dbtest.SQLStateCheckViolation, "durable purge intent")
}

func TestDocumentReferenceGuardPreservesHeldOldEdge(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	tenant := h.CreateTenant("REFERENCE_GUARD_HELD")
	object := uuid.New()
	request := uuid.New()
	if _, err := h.Admin.Exec(ctx, `INSERT INTO document.object
		(id,tenant_id,object_key,original_filename,content_type)
		VALUES($1,$2,$3,'evidence.pdf','application/pdf')`, object, tenant, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	var link uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO document.link
		(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'SERVICE_REQUEST',$3,'RECEIPT') RETURNING id`, tenant, object, request).Scan(&link); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Admin.Exec(ctx, `INSERT INTO document.legal_hold
		(tenant_id,aggregate_type,aggregate_id,reason)
		VALUES($1,'SERVICE_REQUEST',$2,'retention review')`, tenant, request); err != nil {
		t.Fatal(err)
	}
	_, err := h.Admin.Exec(ctx, `DELETE FROM document.link WHERE tenant_id=$1 AND id=$2`, tenant, link)
	dbtest.ExpectSQLState(t, err, dbtest.SQLStateCheckViolation, "held aggregate link")
}
