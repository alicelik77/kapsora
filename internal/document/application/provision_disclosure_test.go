package application_test

import (
	"crypto/sha256"
	"testing"
	"time"

	"github.com/google/uuid"

	authapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// A provision PDF has stricter source authority than generic provider document
// ownership. The document routes must not expose it to document.read alone.
func TestProvisionPDFRequiresSourceAuthorityOnGenericDocumentRoutes(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	one := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := f.h.Admin.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	person := one(`INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Test','Member','test member') RETURNING id`, f.tenant)
	f.h.AdminExec(`INSERT INTO benefit.program_type(tenant_id,code,display_name) VALUES($1,'PROV','Provision')`, f.tenant)
	program := one(`INSERT INTO benefit.program(tenant_id,sponsor_tenant_organization_id,payer_tenant_organization_id,code,name,program_type,valid_period)
		VALUES($1,$2,$2,'PROV','Provision','PROV',daterange('2026-01-01',NULL,'[)')) RETURNING id`, f.tenant, f.organization)
	f.h.AdminExec(`INSERT INTO party.membership_type(tenant_id,code,display_name) VALUES($1,'PROV','Provision')`, f.tenant)
	membership := one(`INSERT INTO party.sponsor_membership(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,valid_period)
		VALUES($1,$2,$3,'PROV',daterange('2026-01-01',NULL,'[)')) RETURNING id`, f.tenant, person, f.organization)
	plan := one(`INSERT INTO benefit.plan(tenant_id,program_id,code,name) VALUES($1,$2,'PROV','Provision') RETURNING id`, f.tenant, program)
	enrollment := one(`INSERT INTO benefit.enrollment(tenant_id,sponsor_membership_id,plan_id,valid_period)
		VALUES($1,$2,$3,daterange('2026-01-01',NULL,'[)')) RETURNING id`, f.tenant, membership, plan)
	request := one(`INSERT INTO service.service_request(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
		provider_tenant_organization_id,service_date,channel,status,submitted_at)
		VALUES($1,'PROV-REQ','PREAUTHORIZATION',$2,$3,$4,$5,'2026-11-11','PROVIDER_PORTAL','APPROVED',now()) RETURNING id`,
		f.tenant, person, program, enrollment, f.organization)
	authorization := one(`INSERT INTO service.authorization(tenant_id,request_id,authorization_reference,valid_to,idempotency_key)
		VALUES($1,$2,'PROV-AUTH',now()+interval '30 days','document-provision-disclosure') RETURNING id`, f.tenant, request)
	doc, err := f.svc.StoreRendered(ctx, f.tenant, application.RenderedFile{
		Filename: "provizyon-" + authorization.String() + "-r1.pdf", ContentType: "application/pdf",
		Classification: "PERSONAL", Body: []byte("%PDF-1.4\nsynthetic provision"), OwnerOrganizationID: &f.organization,
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("%PDF-1.4\nsynthetic provision"))
	f.h.AdminExec(`INSERT INTO service.provision_artifact(tenant_id,authorization_id,request_id,revision,template_version,
		source_authorization_version,source_request_version,snapshot,content_sha256,document_id,generated_at)
		VALUES($1,$2,$3,1,1,1,1,'{}'::jsonb,$4,$5,$6)`, f.tenant, authorization, request, digest[:], doc.Object.ID, time.Now().UTC())
	reader := f.scopedRC(f.organization)
	if _, err := f.svc.GetDocument(ctx, reader, doc.Object.ID); err == nil {
		t.Fatal("document.read exposed provision metadata")
	}
	if _, _, err := f.svc.Download(ctx, reader, doc.Object.ID, application.DownloadRequest{ReasonText: "provision check"}); err == nil {
		t.Fatal("document.read exposed provision bytes")
	}
	page, err := f.svc.ListDocuments(ctx, reader, application.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.Object.ID == doc.Object.ID {
			t.Fatal("document.read listed provision")
		}
	}
	reader.Permissions[authapp.PermissionRequestRead] = struct{}{}
	reader.PermissionScopes[authapp.PermissionRequestRead] = []identity.Scope{reader.Scopes[0]}
	reader.Permissions["health.clinical.read"] = struct{}{}
	reader.PermissionScopes["health.clinical.read"] = []identity.Scope{reader.Scopes[0]}
	if _, err := f.svc.GetDocument(ctx, reader, doc.Object.ID); err != nil {
		t.Fatalf("scoped request reader denied: %v", err)
	}
	if _, _, err := f.svc.Download(ctx, reader, doc.Object.ID, application.DownloadRequest{ReasonText: "authorized provision"}); err != nil {
		t.Fatalf("scoped request reader download denied: %v", err)
	}
}
