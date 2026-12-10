package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	billinggw "github.com/celikbros/kapsora/internal/billing/infrastructure/gateway"
	billingpg "github.com/celikbros/kapsora/internal/billing/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestConfiguredOvernightStayBillsTwoCivilDaysButDebitsOneNightAndOwnAncillary(t *testing.T) {
	f := newFixture(t)
	caseID, stayID, original, _ := f.inpatientStayFixture(t, 1)
	ancillary := f.authorizeService(t, f.physio, "SESSION", "2")
	admission := time.Date(2026, 6, 7, 23, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	discharge := time.Date(2026, 6, 8, 1, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	f.h.AdminExec(`UPDATE health.inpatient_stay SET admission_at=$2,discharge_at=$3,
  expected_discharge_at=$4 WHERE id=$1`, stayID, admission, discharge, admission.AddDate(0, 0, 8))
	var primaryProfile, ancillaryProfile uuid.UUID
	insertProfile := `INSERT INTO health.stay_quantity_profile(tenant_id,program_id,service_definition_id,
  version_no,basis,tenant_zone,source_reference,effective_from,status,created_by,published_at,published_by)
  VALUES($1,$2,$3,1,'INCLUSIVE_CIVIL_DAYS','Europe/Istanbul','TEST_CONFIG','2026-01-01',
  'PUBLISHED',$4,clock_timestamp(),$5) RETURNING id`
	if err := f.h.Admin.QueryRow(context.Background(), insertProfile, f.tenant, f.program, f.inpatient, f.actor, f.reviewer).Scan(&primaryProfile); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(context.Background(), insertProfile, f.tenant, f.program, f.physio, f.actor, f.reviewer).Scan(&ancillaryProfile); err != nil {
		t.Fatal(err)
	}
	insertRow := `INSERT INTO health.stay_billable_service(tenant_id,stay_id,service_definition_id,
  profile_id,profile_version_no,unit_type,basis,tenant_zone,start_date,end_date,
  billing_quantity,entitlement_quantity,authorization_id,source_revision,source_hash,state,
  accepted_by,frozen_at,frozen_by)
  VALUES($1,$2,$3,$4,1,$5,'INCLUSIVE_CIVIL_DAYS','Europe/Istanbul',
   '2026-06-07','2026-06-08',2,$6,$7,1,$8,'FROZEN',$9,clock_timestamp(),$10)`
	f.h.AdminExec(insertRow, f.tenant, stayID, f.inpatient, primaryProfile, "NIGHT", 1, original, strings.Repeat("a", 64), f.actor, f.reviewer)
	f.h.AdminExec(insertRow, f.tenant, stayID, f.physio, ancillaryProfile, "SESSION", 2, ancillary, strings.Repeat("b", 64), f.actor, f.reviewer)
	source, err := f.claims.GetCaseSource(context.Background(), f.providerRC(), caseID)
	if err != nil {
		t.Fatal(err)
	}
	if len(source.Lines) != 2 {
		t.Fatalf("source rows=%+v", source.Lines)
	}
	for _, line := range source.Lines {
		if line.Quantity != "2.000000" || line.StayBillingEvidence == nil {
			t.Fatalf("priced source=%+v", line)
		}
	}
	if _, err := f.claims.CreateFromCase(context.Background(), f.providerRC(), caseID, source.RowVersion,
		[]application.CaseCharge{{ServiceID: f.inpatient, Quantity: "2", LineAmount: "800"}}); err == nil {
		t.Fatal("partial configured stay source accepted")
	}
	draft, err := f.claims.CreateFromCase(context.Background(), f.providerRC(), caseID, source.RowVersion,
		[]application.CaseCharge{{ServiceID: f.inpatient, Quantity: "2", LineAmount: "800"},
			{ServiceID: f.physio, Quantity: "2", LineAmount: "500"}})
	if err != nil {
		t.Fatal(err)
	}
	submitted := submitClaim(t, f, draft)
	if submitted.Claim.Status != domain.StatusApproved {
		t.Fatalf("status=%s", submitted.Claim.Status)
	}
	if got := f.consumedTotal(t, original); got != "1" {
		t.Fatalf("admission debit=%s", got)
	}
	if got := f.consumedTotal(t, ancillary); got != "2" {
		t.Fatalf("ancillary debit=%s", got)
	}
	var snapshot string
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT snapshot::text FROM claim.claim_version
  WHERE tenant_id=$1 AND claim_id=$2 AND version_no=1`, f.tenant, submitted.Claim.ID).Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snapshot, `"billingQuantity": "2"`) || !strings.Contains(snapshot, `"entitlementQuantity": "1"`) ||
		!strings.Contains(snapshot, strings.Repeat("a", 64)) {
		t.Fatalf("frozen quantity evidence=%s", snapshot)
	}
	ready, err := f.claims.InvoiceReadiness(context.Background(), f.financialRC(), submitted.Claim.ID)
	if err != nil || !ready.Ready || ready.ApprovedTotal != "1300" {
		t.Fatalf("invoice readiness=%+v err=%v", ready, err)
	}
	submitStayInvoice(t, f, submitted.Claim.ID, "1300", "KPS2026000087")
}

func submitStayInvoice(t *testing.T, f *fixture, claimID uuid.UUID, amount, number string) {
	t.Helper()
	var documentID uuid.UUID
	if err := f.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
	 (tenant_id,owner_tenant_organization_id,object_key,original_filename,content_type,
	  byte_size,sha256,bucket,scan_status,uploaded_at)
	 VALUES($1,$2,$3,'stay-invoice.pdf','application/pdf',1024,sha256($3::text::bytea),
	  'secure','CLEAN',clock_timestamp()) RETURNING id`, f.tenant, f.provider, "stay-invoice/"+uuid.NewString()).Scan(&documentID); err != nil {
		t.Fatal(err)
	}
	invoices, err := billingapp.New(billingapp.Deps{Pool: f.h.App, Repo: billingpg.New(),
		Claims: billinggw.NewClaims(f.claims), DocumentSource: documentapp.NewInvoiceSourceAuthority(documentpg.New()),
		Audit: auditpg.New(), Now: func() time.Time { return fixtureNow }})
	if err != nil {
		t.Fatal(err)
	}
	billingRC := identity.RequestContext{TenantID: f.tenant, MembershipID: uuid.New(), App: identity.AppProvider,
		Principal: identity.Principal{ActorID: f.actor}, Permissions: map[string]struct{}{
			billingapp.PermissionRead: {}, billingapp.PermissionManage: {}, documentapp.PermissionLink: {}},
		PermissionScopes: map[string][]identity.Scope{
			billingapp.PermissionRead:   {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}},
			billingapp.PermissionManage: {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}},
			documentapp.PermissionLink:  {{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}},
		Scopes: []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}}
	invoice, err := invoices.CreateInvoice(context.Background(), billingRC, billingapp.CreateInvoiceInput{
		ProviderOrganizationID: f.provider, InvoiceNumber: number, InvoiceDate: serviceDay,
		CurrencyCode: "TRY", LineExtensionAmount: amount, TaxAmount: "0", PayableAmount: amount,
		DomainCode: "HEALTH", DocumentID: &documentID})
	if err != nil {
		t.Fatalf("create invoice: %v", err)
	}
	invoice, err = invoices.PutAllocations(context.Background(), billingRC, invoice.Invoice.ID,
		[]billingapp.AllocationInput{{ClaimID: claimID, AllocatedAmount: amount}}, invoice.Invoice.RowVersion)
	if err != nil {
		t.Fatalf("allocate invoice: %v", err)
	}
	invoice, err = invoices.SubmitInvoice(context.Background(), billingRC, invoice.Invoice.ID, invoice.Invoice.RowVersion)
	if err != nil {
		t.Fatalf("submit invoice: %v", err)
	}
	if invoice.Invoice.Status != "SUBMITTED" {
		t.Fatalf("invoice status=%s", invoice.Invoice.Status)
	}
}

func TestConfiguredRequiredReportBlocksClaimBeforeAnyDebit(t *testing.T) {
	f := newFixture(t)
	caseID, _, original, _ := f.inpatientStayFixture(t, 1)
	f.h.AdminExec(`INSERT INTO health.medical_report_requirement
  (tenant_id,program_id,service_definition_id,schema_version,required,report_type,
   effective_from,source_ref,status,created_by,activated_at,activated_by)
  VALUES($1,$2,$3,'test-v1',true,'PSYCHIATRY','2026-01-01','TEST_CONFIG',
   'ACTIVE',$4,clock_timestamp(),$5)`, f.tenant, f.program, f.inpatient, f.actor, f.reviewer)
	draft := inpatientDraft(t, f, caseID, "1")
	_, err := f.claims.Submit(context.Background(), f.providerRC(), draft.Claim.ID,
		draft.Claim.RowVersion, application.AccessRequest{FinancialOnly: true})
	if !errors.Is(err, application.ErrRequiredTreatmentReport) {
		t.Fatalf("submit err=%v", err)
	}
	if got := f.consumedTotal(t, original); got != "0" {
		t.Fatalf("hold debited on missing report: %s", got)
	}
	var count int
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM claim.claim_line_authorization_allocation a
  JOIN claim.claim_version v ON v.tenant_id=a.tenant_id AND v.id=a.version_id
  WHERE v.claim_id=$1`, draft.Claim.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("missing-report allocation rows=%d", count)
	}
}

func TestConfiguredStayReturnReappliesFrozenDebitNotBillingQuantity(t *testing.T) {
	f := newFixture(t)
	f.publishAdjudicationRule(t, "CONFIGURED_STAY_REVIEW", `serviceCode == "INPATIENT_DAY"`, actionFinancialReview)
	caseID, stayID, original, _ := f.inpatientStayFixture(t, 1)
	var profileID uuid.UUID
	if err := f.h.Admin.QueryRow(context.Background(), `INSERT INTO health.stay_quantity_profile
  (tenant_id,program_id,service_definition_id,version_no,basis,tenant_zone,source_reference,
   effective_from,status,created_by,published_at,published_by)
  VALUES($1,$2,$3,1,'INCLUSIVE_CIVIL_DAYS','Europe/Istanbul','TEST_CORRECTION',
   '2026-01-01','PUBLISHED',$4,clock_timestamp(),$5) RETURNING id`,
		f.tenant, f.program, f.inpatient, f.actor, f.reviewer).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`INSERT INTO health.stay_billable_service
  (tenant_id,stay_id,service_definition_id,profile_id,profile_version_no,unit_type,basis,tenant_zone,
   start_date,end_date,billing_quantity,entitlement_quantity,authorization_id,source_revision,source_hash,
   state,accepted_by,frozen_at,frozen_by)
  VALUES($1,$2,$3,$4,1,'NIGHT','INCLUSIVE_CIVIL_DAYS','Europe/Istanbul',
   '2026-06-07','2026-06-08',2,1,$5,1,$6,'FROZEN',$7,clock_timestamp(),$8)`,
		f.tenant, stayID, f.inpatient, profileID, original, strings.Repeat("c", 64), f.actor, f.reviewer)
	source, err := f.claims.GetCaseSource(context.Background(), f.providerRC(), caseID)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := f.claims.CreateFromCase(context.Background(), f.providerRC(), caseID, source.RowVersion,
		[]application.CaseCharge{{ServiceID: f.inpatient, Quantity: "2", LineAmount: "800"}})
	if err != nil {
		t.Fatal(err)
	}
	submitted := submitClaim(t, f, draft)
	if submitted.Claim.Status != domain.StatusPendingFinancial {
		t.Fatalf("status=%s", submitted.Claim.Status)
	}
	if got := f.consumedTotal(t, original); got != "1" {
		t.Fatalf("first debit=%s", got)
	}
	returned, err := f.claims.Return(context.Background(), f.financialRC(), submitted.Claim.ID,
		application.ReasonInput{ReasonCode: "AMOUNT_CORRECTION", ExpectedVersion: submitted.Claim.RowVersion})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.consumedTotal(t, original); got != "0" {
		t.Fatalf("return debit=%s", got)
	}
	old := allocationRows(t, f, submitted.Claim.ID, 1)
	if len(old) != 1 || old[0].applied != "1.000000" {
		t.Fatalf("old receipt=%+v", old)
	}
	edited, err := f.claims.PutLines(context.Background(), f.providerRC(), returned.Claim.ID,
		[]application.NewLineInput{{LineNo: 1, ServiceDefinitionID: f.inpatient, UnitType: "NIGHT",
			Quantity: "2", LineAmount: "790"}}, returned.Claim.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	again := submitClaim(t, f, edited)
	next := allocationRows(t, f, again.Claim.ID, 2)
	if len(next) != 1 || next[0].applied != "1.000000" || next[0].key == old[0].key {
		t.Fatalf("replacement receipt=%+v old=%+v", next, old)
	}
	if got := f.consumedTotal(t, original); got != "1" {
		t.Fatalf("replacement debit=%s", got)
	}
}

func TestConfiguredAncillarySourceUsesFrozenStartDateForReportChoice(t *testing.T) {
	f := newFixture(t)
	caseID, stayID, original, _ := f.inpatientStayFixture(t, 1)
	ancillary := f.authorizeService(t, f.physio, "SESSION", "1")
	admission := time.Date(2026, 6, 7, 23, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	discharge := time.Date(2026, 6, 8, 1, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	f.h.AdminExec(`UPDATE health.inpatient_stay SET admission_at=$2,discharge_at=$3,
  expected_discharge_at=$4 WHERE id=$1`, stayID, admission, discharge, admission.AddDate(0, 0, 8))
	var primaryProfile, ancillaryProfile uuid.UUID
	profileSQL := `INSERT INTO health.stay_quantity_profile(tenant_id,program_id,service_definition_id,
  version_no,basis,tenant_zone,source_reference,effective_from,status,created_by,published_at,published_by)
  VALUES($1,$2,$3,1,'INCLUSIVE_CIVIL_DAYS','Europe/Istanbul','TEST_REPORT_DATE',
   '2026-01-01','PUBLISHED',$4,clock_timestamp(),$5) RETURNING id`
	if err := f.h.Admin.QueryRow(context.Background(), profileSQL, f.tenant, f.program, f.inpatient, f.actor, f.reviewer).Scan(&primaryProfile); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(context.Background(), profileSQL, f.tenant, f.program, f.physio, f.actor, f.reviewer).Scan(&ancillaryProfile); err != nil {
		t.Fatal(err)
	}
	rowSQL := `INSERT INTO health.stay_billable_service(tenant_id,stay_id,service_definition_id,
  profile_id,profile_version_no,unit_type,basis,tenant_zone,start_date,end_date,
  billing_quantity,entitlement_quantity,authorization_id,source_revision,source_hash,state,
  accepted_by,frozen_at,frozen_by)
  VALUES($1,$2,$3,$4,1,$5,'INCLUSIVE_CIVIL_DAYS','Europe/Istanbul',
   $6::date,$7::date,$8,$9,$10,1,$11,'FROZEN',$12,clock_timestamp(),$13)`
	f.h.AdminExec(rowSQL, f.tenant, stayID, f.inpatient, primaryProfile, "NIGHT", "2026-06-07", "2026-06-08", 2, 1, original, strings.Repeat("d", 64), f.actor, f.reviewer)
	f.h.AdminExec(rowSQL, f.tenant, stayID, f.physio, ancillaryProfile, "SESSION", "2026-06-08", "2026-06-08", 1, 1, ancillary, strings.Repeat("e", 64), f.actor, f.reviewer)
	report := uuid.New()
	f.h.AdminExec(`INSERT INTO health.medical_report(id,tenant_id,person_id,case_id,reference,
  root_report_id,report_type,issuing_provider_organization_id,issued_at,valid_from,valid_to,
  status,reviewed_by,reviewed_at,submitted_by,submitted_at)
  VALUES($1,$2,$3,$4,'MR-20260608-ABCDEFGH',$1,'FIZIK_TEDAVI',$5,'2026-06-08',
   '2026-06-08','2026-06-08','APPROVED',$6,$7,$6,$7)`, report, f.tenant, f.person, caseID, f.provider, f.reviewer, fixtureNow)
	f.h.AdminExec(`INSERT INTO health.medical_report_service
  (tenant_id,report_id,service_definition_id,covered_quantity) VALUES($1,$2,$3,1)`, f.tenant, report, f.physio)
	var documentID, requirementID uuid.UUID
	if err := f.h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
	 (tenant_id,object_key,bucket,classification,original_filename,content_type,byte_size,
	  sha256,scan_status,owner_tenant_organization_id)
	 VALUES($1,$2,'secure','HEALTH','treatment-report.pdf','application/pdf',1024,
	  sha256($2::text::bytea),'CLEAN',$3) RETURNING id`, f.tenant, "reports/"+report.String(), f.provider).Scan(&documentID); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`INSERT INTO document.link(tenant_id,object_id,aggregate_type,aggregate_id,
	 document_type_code,required_permission)
	 VALUES($1,$2,'MEDICAL_REPORT',$3,'FIZIK_TEDAVI','health.clinical.read')`, f.tenant, documentID, report)
	if err := f.h.Admin.QueryRow(context.Background(), `INSERT INTO health.medical_report_requirement
	 (tenant_id,program_id,service_definition_id,schema_version,required,report_type,
	  effective_from,source_ref,status,created_by,activated_at,activated_by)
	 VALUES($1,$2,$3,'physio-v1',true,'FIZIK_TEDAVI','2026-06-08','TEST_REPORT_DATE',
	  'ACTIVE',$4,clock_timestamp(),$5) RETURNING id`, f.tenant, f.program, f.physio, f.actor, f.reviewer).Scan(&requirementID); err != nil {
		t.Fatal(err)
	}
	source, err := f.claims.GetCaseSource(context.Background(), f.providerRC(), caseID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, line := range source.Lines {
		if line.ServiceID == f.physio {
			found = len(line.ReportIDs) == 1 && line.ReportIDs[0] == report &&
				line.StayBillingEvidence != nil && line.StayBillingEvidence.StartDate.Format("2006-01-02") == "2026-06-08"
		}
	}
	if !found {
		t.Fatalf("ancillary report candidate at its service day missing: %+v", source.Lines)
	}
	rc := f.providerRC()
	rc.Permissions[application.PermissionClinicalRead] = struct{}{}
	rc.PermissionScopes[application.PermissionClinicalRead] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}
	draft, err := f.claims.CreateFromCase(context.Background(), rc, caseID, source.RowVersion,
		[]application.CaseCharge{{ServiceID: f.inpatient, Quantity: "2", LineAmount: "800"},
			{ServiceID: f.physio, Quantity: "1", LineAmount: "250", MedicalReportID: &report}})
	if err != nil {
		t.Fatalf("explicit valid ancillary report rejected: %v", err)
	}
	submitted, err := f.claims.Submit(context.Background(), rc, draft.Claim.ID, draft.Claim.RowVersion,
		application.AccessRequest{FinancialOnly: true})
	if err != nil {
		t.Fatalf("required report claim submit: %v", err)
	}
	if submitted.Claim.Status != domain.StatusApproved {
		t.Fatalf("required report claim status=%s", submitted.Claim.Status)
	}
	var frozen string
	if err := f.h.Admin.QueryRow(context.Background(), `SELECT snapshot::text FROM claim.claim_version
	 WHERE tenant_id=$1 AND claim_id=$2 AND version_no=1`, f.tenant, submitted.Claim.ID).Scan(&frozen); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{requirementID.String(), report.String(), documentID.String(), "physio-v1", "TEST_REPORT_DATE"} {
		if !strings.Contains(frozen, token) {
			t.Fatalf("frozen required report evidence lacks %s: %s", token, frozen)
		}
	}
	ready, err := f.claims.InvoiceReadiness(context.Background(), f.financialRC(), submitted.Claim.ID)
	if err != nil || !ready.Ready || ready.ApprovedTotal != "1050" {
		t.Fatalf("required report invoice readiness=%+v err=%v", ready, err)
	}
	submitStayInvoice(t, f, submitted.Claim.ID, "1050", "KPS2026000088")
}
