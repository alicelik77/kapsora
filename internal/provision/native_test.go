package provision

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authapp "github.com/celikbros/kapsora/internal/authorization/application"
	docapp "github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type nativeAuth struct {
	requestID, providerID uuid.UUID
	version               int64
}

func signatureTime(at time.Time) *time.Time { return &at }

type nativeTemplateAuthority struct{}

func (nativeTemplateAuthority) CheckTx(_ context.Context, _ pgx.Tx, rc identity.RequestContext, stepUp bool) error {
	if !rc.Has("program.manage") || !rc.Has("platform.tenant_settings.manage") {
		return identity.ErrPermissionDenied
	}
	if stepUp && !rc.StepUpValid {
		return identity.ErrStepUpRequired
	}
	return nil
}

func (f nativeAuth) Get(_ context.Context, rc identity.RequestContext, id uuid.UUID) (authapp.AuthorizationView, error) {
	if !rc.CanActForOrganization(authapp.PermissionRequestRead, f.providerID) && !rc.CanActForOrganization(authapp.PermissionManage, f.providerID) {
		return authapp.AuthorizationView{}, authapp.ErrAuthorizationNotFound
	}
	return authapp.AuthorizationView{Authorization: authapp.AuthorizationRecord{ID: id, RequestID: f.requestID, RowVersion: f.version}}, nil
}
func (f nativeAuth) GetForProvision(_ context.Context, rc identity.RequestContext, id uuid.UUID, operation string) (authapp.AuthorizationView, error) {
	if !rc.CanActForOrganization(authapp.PermissionManage, f.providerID) && !rc.CanActForOrganization(operation, f.providerID) {
		return authapp.AuthorizationView{}, authapp.ErrAuthorizationNotFound
	}
	return authapp.AuthorizationView{Authorization: authapp.AuthorizationRecord{ID: id, RequestID: f.requestID, RowVersion: f.version}}, nil
}

type nativeDocs struct {
	h             *dbtest.Harness
	tenant, owner uuid.UUID
	bodies        map[uuid.UUID][]byte
}

func (d *nativeDocs) StoreRendered(_ context.Context, _ uuid.UUID, in docapp.RenderedFile) (docapp.Document, error) {
	id := uuid.New()
	sum := sha256.Sum256(in.Body)
	d.h.AdminExec(`INSERT INTO document.object(id,tenant_id,object_key,bucket,classification,original_filename,content_type,byte_size,sha256,scan_status,owner_tenant_organization_id)
        VALUES($1,$2,$3,'secure','PERSONAL',$4,'application/pdf',$5,$6,'CLEAN',$7)`, id, d.tenant, id.String(), in.Filename, len(in.Body), sum[:], d.owner)
	d.bodies[id] = append([]byte(nil), in.Body...)
	return docapp.Document{Object: docapp.ObjectRecord{ID: id}}, nil
}
func (d *nativeDocs) OpenBoundRenderedPDF(_ context.Context, _ uuid.UUID, id uuid.UUID, digest []byte) (io.ReadCloser, error) {
	body := d.bodies[id]
	sum := sha256.Sum256(body)
	if !bytes.Equal(sum[:], digest) {
		return nil, errors.New("digest mismatch")
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

func TestNativeProvisionRevisionAndSignature(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	tenant := h.CreateTenant("provision-" + uuid.NewString()[:8])
	provider := h.CreateTenantOrganization(tenant, "Özel İstanbul Sağlık Merkezi", "PROVIDER")
	actor := h.CreateActor("provision-"+uuid.NewString(), "Reviewer")
	one := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := h.Admin.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	person := one(`INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name) VALUES($1,'Çağıl','Özğür','cagil ozgur') RETURNING id`, tenant)
	h.AdminExec(`INSERT INTO benefit.program_type(tenant_id,code,display_name) VALUES($1,'HEALTH','Health')`, tenant)
	program := one(`INSERT INTO benefit.program(tenant_id,sponsor_tenant_organization_id,payer_tenant_organization_id,code,name,program_type,valid_period)
        VALUES($1,$2,$2,'P','Plan','HEALTH',daterange('2026-01-01',NULL,'[)')) RETURNING id`, tenant, provider)
	h.AdminExec(`INSERT INTO party.membership_type(tenant_id,code,display_name) VALUES($1,'MEMBER','Member')`, tenant)
	member := one(`INSERT INTO party.sponsor_membership(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,valid_period)
        VALUES($1,$2,$3,'MEMBER',daterange('2026-01-01',NULL,'[)')) RETURNING id`, tenant, person, provider)
	plan := one(`INSERT INTO benefit.plan(tenant_id,program_id,code,name) VALUES($1,$2,'PLAN','Plan') RETURNING id`, tenant, program)
	enrollment := one(`INSERT INTO benefit.enrollment(tenant_id,sponsor_membership_id,plan_id,valid_period)
        VALUES($1,$2,$3,daterange('2026-01-01',NULL,'[)')) RETURNING id`, tenant, member, plan)
	request := one(`INSERT INTO service.service_request(tenant_id,request_reference,request_type,person_id,program_id,enrollment_id,
        provider_tenant_organization_id,service_date,channel,status,submitted_at)
        VALUES($1,'REQ-1','PREAUTHORIZATION',$2,$3,$4,$5,'2026-11-11','PROVIDER_PORTAL','APPROVED',now()) RETURNING id`, tenant, person, program, enrollment, provider)
	authorization := one(`INSERT INTO service.authorization(tenant_id,request_id,authorization_reference,valid_to,idempotency_key)
        VALUES($1,$2,'AUTH-1',now()+interval '30 days','native-provision') RETURNING id`, tenant, request)
	docs := &nativeDocs{h: h, tenant: tenant, owner: provider, bodies: map[uuid.UUID][]byte{}}
	orgScope := identity.Scope{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: provider, Valid: true}}
	rc := identity.RequestContext{TenantID: tenant, Principal: identity.Principal{ActorID: actor},
		Permissions:      map[string]struct{}{authapp.PermissionManage: {}, authapp.PermissionRequestRead: {}, "health.clinical.read": {}},
		PermissionScopes: map[string][]identity.Scope{authapp.PermissionManage: {orgScope}, authapp.PermissionRequestRead: {orgScope}, "health.clinical.read": {orgScope}}}
	svc := &Service{Pool: h.App, Authorization: nativeAuth{requestID: request, providerID: provider, version: 1}, Documents: docs,
		Now: func() time.Time { return time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC) },
		RefreshContext: func(_ context.Context, original identity.RequestContext) (identity.RequestContext, error) {
			return original, nil
		}}
	a, err := svc.Generate(ctx, rc, authorization, 1)
	if err != nil {
		t.Fatal(err)
	}
	again, err := svc.Generate(ctx, rc, authorization, 1)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != again.ID || a.ContentSHA256 != again.ContentSHA256 || len(docs.bodies) != 1 {
		t.Fatal("duplicate generation changed canonical revision")
	}
	reader, got, err := svc.Download(ctx, rc, authorization, 1)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(reader)
	_ = reader.Close()
	if DigestOf(body) != got.ContentSHA256 {
		t.Fatal("download does not match persisted digest")
	}
	h.AdminExec(`UPDATE service.service_request SET current_version_no=2 WHERE id=$1`, request)
	newer, err := svc.Generate(ctx, rc, authorization, 1)
	if err != nil {
		t.Fatal(err)
	}
	if newer.Revision != 2 || newer.ID == a.ID || newer.ContentSHA256 == a.ContentSHA256 {
		t.Fatal("changed source did not create revision")
	}
	caseID := one(`INSERT INTO health.health_case(tenant_id,person_id,program_id,enrollment_id,case_type,provider_organization_id,service_request_id)
        VALUES($1,$2,$3,$4,'INPATIENT',$5,$6) RETURNING id`, tenant, person, program, enrollment, provider, request)
	stayID := one(`INSERT INTO health.inpatient_stay(tenant_id,case_id,provider_organization_id,admission_at,estimated_days,
        expected_discharge_at,status,service_request_id,authorization_id)
        VALUES($1,$2,$3,'2026-11-01T09:00:00Z',10,'2026-11-11T09:00:00Z','ADMITTED',$4,$5) RETURNING id`, tenant, caseID, provider, request, authorization)
	if _, err := svc.Generate(ctx, rc, authorization, 1); !errors.Is(err, ErrDischargeRequired) {
		t.Fatalf("missing discharge: %v", err)
	}
	svc.TemplateAuthority = nativeTemplateAuthority{}
	maker := rc
	maker.StepUpValid = true
	maker.Permissions["program.manage"] = struct{}{}
	maker.Permissions["platform.tenant_settings.manage"] = struct{}{}
	policy, err := svc.CreateTemplatePolicy(ctx, maker, program, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), false, "Program decision 2026/11")
	if err != nil {
		t.Fatalf("create template policy: %v", err)
	}
	withoutStepUp := maker
	withoutStepUp.StepUpValid = false
	if _, err := svc.CreateTemplatePolicy(ctx, withoutStepUp, program, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), true, "unauthorized"); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("template write without step-up: %v", err)
	}
	if _, err := svc.ActivateTemplatePolicy(ctx, maker, program, policy.Version, policy.RowVersion); !errors.Is(err, ErrTemplateChecker) {
		t.Fatalf("maker activated policy: %v", err)
	}
	checker := maker
	checker.Principal.ActorID = h.CreateActor("template-checker-"+uuid.NewString(), "Checker")
	if _, err := svc.ActivateTemplatePolicy(ctx, checker, program, policy.Version, policy.RowVersion); err != nil {
		t.Fatalf("activate template policy: %v", err)
	}
	if _, err := svc.ActivateTemplatePolicy(ctx, checker, program, policy.Version, policy.RowVersion); !errors.Is(err, ErrTemplateStale) {
		t.Fatalf("template stale activation: %v", err)
	}
	preDischarge, err := svc.Generate(ctx, rc, authorization, 1)
	if err != nil || preDischarge.Revision != 3 || preDischarge.Snapshot.TemplatePolicyID != policy.ID.String() {
		t.Fatalf("configured pre-discharge provision: %+v %v", preDischarge, err)
	}
	h.AdminExec(`UPDATE health.inpatient_stay SET status='DISCHARGED',discharge_at='2026-11-11T08:00:00Z' WHERE id=$1`, stayID)
	discharged, err := svc.Generate(ctx, rc, authorization, 1)
	if err != nil {
		t.Fatal(err)
	}
	if discharged.Revision != 4 || discharged.Snapshot.CaseID != caseID.String() || discharged.Snapshot.DischargeAt == "" {
		t.Fatal("discharge snapshot missing")
	}
	if _, err := svc.RecordSignature(ctx, rc, authorization, 1, "Çağıl Özğür", signatureTime(time.Date(2026, 11, 11, 12, 1, 0, 0, time.UTC)), nil); !errors.Is(err, ErrSignatureDocument) {
		t.Fatal("future signature accepted")
	}
	if _, err := svc.RecordSignature(ctx, rc, authorization, 1, "Çağıl Özğür", signatureTime(time.Time{}), nil); !errors.Is(err, ErrSignatureDocument) {
		t.Fatal("zero signature timestamp accepted")
	}
	if _, err := svc.RecordSignature(ctx, rc, authorization, 1, "Çağıl Özğür", signatureTime(a.GeneratedAt.Add(-time.Nanosecond)), nil); !errors.Is(err, ErrSignatureDocument) {
		t.Fatal("pre-generation signature timestamp accepted")
	}
	otherPerson := one(`INSERT INTO party.person(tenant_id,first_name,last_name,normalized_name)
        VALUES($1,'Other','Person','other person') RETURNING id`, tenant)
	foreignDigest := sha256.Sum256([]byte("x"))
	foreignDoc := one(`INSERT INTO document.object(tenant_id,object_key,bucket,classification,original_filename,
        content_type,byte_size,sha256,scan_status,owner_person_id)
        VALUES($1,$2,'secure','PERSONAL','signed.pdf','application/pdf',1,$3,'CLEAN',$4) RETURNING id`,
		tenant, uuid.NewString(), foreignDigest[:], otherPerson)
	h.AdminExec(`INSERT INTO document.link(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
        VALUES($1,$2,'SERVICE_REQUEST',$3,'SIGNED_PROVISION')`, tenant, foreignDoc, request)
	if _, err := svc.RecordSignature(ctx, rc, authorization, 1, "Çağıl Özğür", &a.GeneratedAt, &foreignDoc); !errors.Is(err, ErrSignatureDocument) {
		t.Fatalf("foreign signed document accepted: %v", err)
	}
	sig, err := svc.RecordSignature(ctx, rc, authorization, 1, "Çağıl Özğür", &a.GeneratedAt, nil)
	if err != nil || sig.ID == uuid.Nil {
		t.Fatalf("signature evidence: %v", err)
	}
	personalDigest := sha256.Sum256([]byte("personal"))
	personalDoc := one(`INSERT INTO document.object(tenant_id,object_key,bucket,classification,original_filename,
        content_type,byte_size,sha256,scan_status,owner_tenant_organization_id)
        VALUES($1,$2,'secure','PERSONAL','signed-personal.pdf','application/pdf',1,$3,'CLEAN',$4) RETURNING id`,
		tenant, uuid.NewString(), personalDigest[:], provider)
	h.AdminExec(`INSERT INTO document.link(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
        VALUES($1,$2,'SERVICE_REQUEST',$3,'SIGNED_PROVISION')`, tenant, personalDoc, request)
	if _, err := svc.RecordSignature(ctx, rc, authorization, 3, "Signer", &preDischarge.GeneratedAt, &personalDoc); !errors.Is(err, ErrSignatureDocument) {
		t.Fatalf("non-health signed document accepted: %v", err)
	}
	healthDigest := sha256.Sum256([]byte("health"))
	healthDoc := one(`INSERT INTO document.object(tenant_id,object_key,bucket,classification,original_filename,
        content_type,byte_size,sha256,scan_status,owner_tenant_organization_id)
        VALUES($1,$2,'secure','HEALTH','signed-health.pdf','application/pdf',1,$3,'CLEAN',$4) RETURNING id`,
		tenant, uuid.NewString(), healthDigest[:], provider)
	h.AdminExec(`INSERT INTO document.link(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code,required_permission)
        VALUES($1,$2,'SERVICE_REQUEST',$3,'SIGNED_PROVISION','health.clinical.read')`, tenant, healthDoc, request)
	signed, err := svc.RecordSignature(ctx, rc, authorization, 3, "Signer", &preDischarge.GeneratedAt, &healthDoc)
	if err != nil || signed.SignedDocumentID == nil || *signed.SignedDocumentID != healthDoc {
		t.Fatalf("signed scan not bound to artifact revision: %+v %v", signed, err)
	}
	historical, err := svc.Get(ctx, rc, authorization, 1)
	if err != nil || historical.Signature == nil || historical.Signature.ID != sig.ID {
		t.Fatal("historical signature missing")
	}
	history, err := svc.List(ctx, rc, authorization)
	if err != nil || len(history) != 4 || history[3].Signature == nil || history[3].Signature.ID != sig.ID {
		t.Fatal("list omitted recorded signature")
	}
	fresh, err := svc.Get(ctx, rc, authorization, 4)
	if err != nil || fresh.Signature != nil {
		t.Fatal("new revision inherited old signature")
	}
	serverInstant := time.Date(2026, 11, 11, 12, 0, 0, 123456789, time.UTC)
	svc.Now = func() time.Time { return serverInstant }
	serverStamped, err := svc.RecordSignature(ctx, rc, authorization, 4, "Server time", nil, nil)
	if err != nil || serverStamped.CollectedAt.Before(serverInstant.Add(-time.Microsecond)) || serverStamped.CollectedAt.After(serverInstant.Add(time.Microsecond)) {
		t.Fatalf("omitted timestamp did not use one server instant: %+v %v", serverStamped, err)
	}
	serverStampedRead, err := svc.Get(ctx, rc, authorization, 4)
	if err != nil || serverStampedRead.Signature == nil || !serverStampedRead.Signature.CollectedAt.Equal(serverStamped.CollectedAt) {
		t.Fatalf("server collection time not persisted: %+v %v", serverStampedRead.Signature, err)
	}
	if _, err := svc.RecordSignature(ctx, rc, authorization, 1, "Different", &a.GeneratedAt, nil); !errors.Is(err, ErrSignatureExists) {
		t.Fatalf("duplicate signature: %v", err)
	}
	other := h.CreateTenantOrganization(tenant, "Foreign", "PROVIDER")
	denied := rc
	denied.PermissionScopes = map[string][]identity.Scope{authapp.PermissionRequestRead: {orgScope}, authapp.PermissionManage: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: other, Valid: true}}}, "health.clinical.read": {orgScope}}
	if _, err := svc.Generate(ctx, denied, authorization, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read A/manage B generated A: %v", err)
	}
	if _, err := svc.RecordSignature(ctx, denied, authorization, 1, "Test", &a.GeneratedAt, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read A/manage B signed A: %v", err)
	}
	var count int
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM service.provision_access WHERE tenant_id=$1 AND artifact_id=$2`, tenant, a.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("reprint access count %d: %v", count, err)
	}
	_ = pgx.ErrNoRows
}
