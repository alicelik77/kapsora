package schedulerapp

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	workflowapp "github.com/celikbros/kapsora/internal/workflow/application"
)

func TestFiscalSLAJobRealIdentityAndSource(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	cfg := config.Config{}
	cfg.Demo.Enabled = true
	cfg.Session.SigningKey = []byte("fiscal-scheduler-native-test-key-32")
	cfg.Documents.Backend = "local"
	cfg.Documents.Home = t.TempDir()
	cfg.Documents.MaxUploadBytes = 2 << 20
	cfg.Documents.ScannerMaxStreamBytes = 2 << 20
	job, closeJob, err := newFiscalSLAJob(cfg, h.App, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer closeJob()
	if metrics, e := job.Run(ctx); e != nil || metrics["examined"] != 0 {
		t.Fatalf("empty scheduler: %v %v", metrics, e)
	}
	tenant := h.CreateTenant("FSJ" + uuid.NewString()[:6])
	actor := h.CreateActor("fsj-"+uuid.NewString()[:8], "SLA operator")
	member := h.CreateMembership(tenant, actor)
	provider := h.CreateTenantOrganization(tenant, "SLA job provider", "PROVIDER")
	var role uuid.UUID
	err = h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'FISCAL_SLA_JOB_TEST','Synthetic SLA job') RETURNING id`, tenant).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	for _, permission := range []string{"fiscal.mock.manage", "fiscal.edocument.read", "fiscal.edocument.import", "document.read"} {
		h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,$3)`, tenant, role, permission)
	}
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id) VALUES($1,$2,$3)`, tenant, member, role)
	fixture, raw, err := mock.Lookup("invoice-2")
	if err != nil {
		t.Fatal(err)
	}
	var doc, inbox, mailbox, entry uuid.UUID
	err = h.Admin.QueryRow(ctx, `INSERT INTO document.object(tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,byte_size,sha256,bucket,scan_status) VALUES($1,$2,$3,'sla-job.xml','application/xml',$4,decode($5,'hex'),'secure','CLEAN') RETURNING id`, tenant, provider, uuid.NewString(), len(raw), fixture.SHA256).Scan(&doc)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Admin.QueryRow(ctx, `INSERT INTO fiscal.review_inbox(tenant_id,document_id,provider_organization_id,xml_uuid,raw_sha256,invoice_number,issue_date,profile_id,invoice_type_code,currency_code,payable_amount,created_by) VALUES($1,$2,$3,$4,decode($5,'hex'),'SYN2026000000002','2026-11-11','TICARIFATURA','SATIS','TRY','20.000000',$6) RETURNING id`, tenant, doc, provider, fixture.ETTN, fixture.SHA256, actor).Scan(&inbox)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Admin.QueryRow(ctx, `INSERT INTO fiscal.mock_mailbox(tenant_id,provider_organization_id,fixture_set,fixture_version,created_by) VALUES($1,$2,$3,$4,$5) RETURNING id`, tenant, provider, mock.FixtureSet, mock.FixtureVersion, actor).Scan(&mailbox)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Admin.QueryRow(ctx, `INSERT INTO fiscal.mock_entry(tenant_id,mailbox_id,sequence_no,envelope_id,document_id,raw_sha256,expected_ettn,synthetic_received_at,fixture_key,outcome,inbox_id) VALUES($1,$2,1,$3,$4,decode($5,'hex'),$6,$7,'invoice-2','IMPORTED',$8) RETURNING id`, tenant, mailbox, fixture.EnvelopeID, doc, fixture.SHA256, fixture.ETTN, fixture.SyntheticReceivedAt, inbox).Scan(&entry)
	if err != nil {
		t.Fatal(err)
	}
	due := fixture.SyntheticReceivedAt.Add(192 * time.Hour)
	var work uuid.UUID
	err = h.AppTx(tenant, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		work, e = (workflowapp.FiscalDueRepository{}).RaiseFiscalDueTx(ctx, tx, tenant, inbox, due)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO fiscal.mock_mailbox_clock(tenant_id,mailbox_id,advanced_to,updated_by) VALUES($1,$2,$3,$4)`, tenant, mailbox, fixture.SyntheticReceivedAt, actor)
	var sla uuid.UUID
	err = h.Admin.QueryRow(ctx, `INSERT INTO fiscal.mock_response_sla(tenant_id,inbox_id,mailbox_id,entry_id,work_item_id,received_at,reminder_at,due_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, tenant, inbox, mailbox, entry, work, fixture.SyntheticReceivedAt, due.Add(-24*time.Hour), due).Scan(&sla)
	if err != nil {
		t.Fatal(err)
	}
	if metrics, e := job.Run(ctx); e != nil || metrics["examined"] != 0 {
		t.Fatalf("virtual clock untouched: %v %v", metrics, e)
	}
	h.AdminExec(`UPDATE fiscal.mock_mailbox_clock SET advanced_to=$3,row_version=row_version+1 WHERE tenant_id=$1 AND mailbox_id=$2`, tenant, mailbox, due)
	h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='document.read'`, tenant, role)
	if metrics, e := job.Run(ctx); e != nil || metrics["examined"] != 1 {
		t.Fatalf("revoked source scheduler: %v %v", metrics, e)
	}
	var events int
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM fiscal.mock_response_sla_event WHERE tenant_id=$1 AND sla_id=$2`, tenant, sla).Scan(&events); err != nil || events != 0 {
		t.Fatalf("revoked source produced events: %d %v", events, err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'document.read')`, tenant, role)
	if metrics, e := job.Run(ctx); e != nil || metrics["examined"] != 1 {
		t.Fatalf("authorized scheduler: %v %v", metrics, e)
	}
	if err = h.Admin.QueryRow(ctx, `SELECT count(*) FROM fiscal.mock_response_sla_event WHERE tenant_id=$1 AND sla_id=$2 AND action IN('REMINDER','OVERDUE')`, tenant, sla).Scan(&events); err != nil || events != 2 {
		t.Fatalf("deadline events: %d %v", events, err)
	}
	if metrics, e := job.Run(ctx); e != nil || metrics["examined"] != 0 {
		t.Fatalf("repeat scheduler: %v %v", metrics, e)
	}
}
