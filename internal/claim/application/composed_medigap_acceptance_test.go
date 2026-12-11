package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// Composes the configured stay, mandatory clean report, entitlement debit and
// invoice path on one disposable PostgreSQL fixture. Prices are synthetic.
func TestComposedConfiguredStayReportAndExactInvoice(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	caseID, stayID, original, _ := f.inpatientStayFixture(t, 1)
	ancillary := f.authorizeService(t, f.physio, "SESSION", "1")
	admission := time.Date(2026, 6, 7, 23, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	discharge := time.Date(2026, 6, 8, 1, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	f.h.AdminExec(`UPDATE health.inpatient_stay SET admission_at=$2,discharge_at=$3,
  expected_discharge_at=$4 WHERE id=$1`, stayID, admission, discharge, admission.AddDate(0, 0, 8))
	profileSQL := `INSERT INTO health.stay_quantity_profile(tenant_id,program_id,service_definition_id,
  version_no,basis,tenant_zone,source_reference,effective_from,status,created_by,published_at,published_by)
  VALUES($1,$2,$3,1,'INCLUSIVE_CIVIL_DAYS','Europe/Istanbul','COMPOSED_TEST','2026-01-01',
  'PUBLISHED',$4,clock_timestamp(),$5) RETURNING id`
	var primaryProfile, ancillaryProfile uuid.UUID
	for _, item := range []struct {
		service uuid.UUID
		target  *uuid.UUID
	}{{f.inpatient, &primaryProfile}, {f.physio, &ancillaryProfile}} {
		if err := f.h.Admin.QueryRow(ctx, profileSQL, f.tenant, f.program, item.service, f.actor, f.reviewer).Scan(item.target); err != nil {
			t.Fatal(err)
		}
	}
	rowSQL := `INSERT INTO health.stay_billable_service(tenant_id,stay_id,service_definition_id,
  profile_id,profile_version_no,unit_type,basis,tenant_zone,start_date,end_date,
  billing_quantity,entitlement_quantity,authorization_id,source_revision,source_hash,state,
  accepted_by,frozen_at,frozen_by) VALUES($1,$2,$3,$4,1,$5,'INCLUSIVE_CIVIL_DAYS',
  'Europe/Istanbul',$6::date,$7::date,$8,$9,$10,1,$11,'FROZEN',$12,clock_timestamp(),$13)`
	f.h.AdminExec(rowSQL, f.tenant, stayID, f.inpatient, primaryProfile, "NIGHT", "2026-06-07", "2026-06-08", 2, 1, original, strings.Repeat("a", 64), f.actor, f.reviewer)
	f.h.AdminExec(rowSQL, f.tenant, stayID, f.physio, ancillaryProfile, "SESSION", "2026-06-08", "2026-06-08", 1, 1, ancillary, strings.Repeat("b", 64), f.actor, f.reviewer)
	var requirementID uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO health.medical_report_requirement
  (tenant_id,program_id,service_definition_id,schema_version,required,report_type,
   effective_from,source_ref,status,created_by,activated_at,activated_by)
  VALUES($1,$2,$3,'composed-v1',true,'FIZIK_TEDAVI','2026-06-08','COMPOSED_TEST',
   'ACTIVE',$4,clock_timestamp(),$5) RETURNING id`, f.tenant, f.program, f.physio, f.actor, f.reviewer).Scan(&requirementID); err != nil {
		t.Fatal(err)
	}
	source, err := f.claims.GetCaseSource(ctx, f.providerRC(), caseID)
	if err != nil || len(source.Lines) != 2 {
		t.Fatalf("source=%+v err=%v", source, err)
	}
	foreign := f.providerRC()
	foreign.Scopes = []identity.Scope{{Type: application.ScopeOrganization, ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}}}
	for permission := range foreign.PermissionScopes {
		foreign.PermissionScopes[permission] = foreign.Scopes
	}
	if _, err := f.claims.GetCaseSource(ctx, foreign, caseID); err == nil {
		t.Fatal("foreign provider read source")
	}
	draft, err := f.claims.CreateFromCase(ctx, f.providerRC(), caseID, source.RowVersion,
		[]application.CaseCharge{{ServiceID: f.inpatient, Quantity: "2", LineAmount: "800"},
			{ServiceID: f.physio, Quantity: "1", LineAmount: "250"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.claims.Submit(ctx, f.providerRC(), draft.Claim.ID, draft.Claim.RowVersion,
		application.AccessRequest{FinancialOnly: true}); !errors.Is(err, application.ErrRequiredTreatmentReport) {
		t.Fatalf("missing report submit=%v", err)
	}
	for _, hold := range []uuid.UUID{original, ancillary} {
		if got := f.consumedTotal(t, hold); got != "0" {
			t.Fatalf("hold %s debited before report: %s", hold, got)
		}
	}
	var allocationCount int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM claim.claim_line_authorization_allocation a
  JOIN claim.claim_version v ON v.tenant_id=a.tenant_id AND v.id=a.version_id WHERE v.claim_id=$1`, draft.Claim.ID).Scan(&allocationCount); err != nil {
		t.Fatal(err)
	}
	if allocationCount != 0 {
		t.Fatalf("premature allocations=%d", allocationCount)
	}
	report := uuid.New()
	f.h.AdminExec(`INSERT INTO health.medical_report(id,tenant_id,person_id,case_id,reference,
  root_report_id,report_type,issuing_provider_organization_id,issued_at,valid_from,valid_to,
  status,reviewed_by,reviewed_at,submitted_by,submitted_at)
  VALUES($1,$2,$3,$4,'MR-20260608-COMPOSED',$1,'FIZIK_TEDAVI',$5,'2026-06-08',
   '2026-06-08','2026-06-08','APPROVED',$6,$7,$6,$7)`, report, f.tenant, f.person, caseID, f.provider, f.reviewer, fixtureNow)
	f.h.AdminExec(`INSERT INTO health.medical_report_service
  (tenant_id,report_id,service_definition_id,covered_quantity) VALUES($1,$2,$3,1)`, f.tenant, report, f.physio)
	var documentID uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO document.object
  (tenant_id,object_key,bucket,classification,original_filename,content_type,byte_size,
   sha256,scan_status,owner_tenant_organization_id)
  VALUES($1,$2,'secure','HEALTH','composed-report.pdf','application/pdf',1024,
   sha256($2::text::bytea),'CLEAN',$3) RETURNING id`, f.tenant, "reports/"+report.String(), f.provider).Scan(&documentID); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`INSERT INTO document.link(tenant_id,object_id,aggregate_type,aggregate_id,
  document_type_code,required_permission) VALUES($1,$2,'MEDICAL_REPORT',$3,'FIZIK_TEDAVI','health.clinical.read')`, f.tenant, documentID, report)
	// Attach the exact approved report to the existing draft with clinical authority.
	clinical := f.providerRC()
	clinical.Permissions[application.PermissionClinicalRead] = struct{}{}
	clinical.PermissionScopes[application.PermissionClinicalRead] = clinical.Scopes
	withReport, err := f.claims.PutLines(ctx, clinical, draft.Claim.ID,
		[]application.NewLineInput{
			{LineNo: 1, ServiceDefinitionID: f.inpatient, UnitType: "NIGHT", Quantity: "2", LineAmount: "800"},
			{LineNo: 2, ServiceDefinitionID: f.physio, UnitType: "SESSION", Quantity: "1", LineAmount: "250", MedicalReportID: &report},
		}, draft.Claim.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := f.claims.Submit(ctx, clinical, withReport.Claim.ID, withReport.Claim.RowVersion,
		application.AccessRequest{FinancialOnly: true})
	if err != nil || submitted.Claim.Status != domain.StatusApproved {
		t.Fatalf("submit=%+v err=%v", submitted, err)
	}
	if _, err := f.claims.Submit(ctx, clinical, withReport.Claim.ID, withReport.Claim.RowVersion,
		application.AccessRequest{FinancialOnly: true}); err == nil {
		t.Fatal("stale duplicate submit accepted")
	}
	if got := f.consumedTotal(t, original); got != "1" {
		t.Fatalf("primary debit=%s", got)
	}
	if got := f.consumedTotal(t, ancillary); got != "1" {
		t.Fatalf("ancillary debit=%s", got)
	}
	var frozen string
	if err := f.h.Admin.QueryRow(ctx, `SELECT snapshot::text FROM claim.claim_version
  WHERE tenant_id=$1 AND claim_id=$2 AND version_no=1`, f.tenant, submitted.Claim.ID).Scan(&frozen); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{requirementID.String(), report.String(), documentID.String(), "composed-v1", "COMPOSED_TEST", `"billingQuantity": "2"`, `"entitlementQuantity": "1"`} {
		if !strings.Contains(frozen, token) {
			t.Fatalf("frozen evidence missing %q", token)
		}
	}
	ready, err := f.claims.InvoiceReadiness(ctx, f.financialRC(), submitted.Claim.ID)
	if err != nil || !ready.Ready || ready.ApprovedTotal != "1050" {
		t.Fatalf("readiness=%+v err=%v", ready, err)
	}
	submitStayInvoice(t, f, submitted.Claim.ID, "1050", "KPS2026000099")
	var invoiceStatus, invoiceTotal, allocationTotal string
	var invoiceRows int
	if err := f.h.Admin.QueryRow(ctx, `SELECT i.status,i.payable_amount::text,
  coalesce(sum(ic.allocated_amount),0)::text,count(ic.id)
  FROM billing.invoice i JOIN billing.invoice_claim ic
    ON ic.tenant_id=i.tenant_id AND ic.invoice_id=i.id AND ic.active
  WHERE i.tenant_id=$1 AND i.invoice_number='KPS2026000099' AND ic.claim_id=$2
  GROUP BY i.id`, f.tenant, submitted.Claim.ID).
		Scan(&invoiceStatus, &invoiceTotal, &allocationTotal, &invoiceRows); err != nil {
		t.Fatal(err)
	}
	if invoiceStatus != "SUBMITTED" || invoiceTotal != "1050.000000" ||
		allocationTotal != "1050.000000" || invoiceRows != 1 {
		t.Fatalf("invoice reread: status=%s total=%s allocation=%s rows=%d",
			invoiceStatus, invoiceTotal, allocationTotal, invoiceRows)
	}
	for _, hold := range []uuid.UUID{original, ancillary} {
		if got := f.consumedTotal(t, hold); got != "1" {
			t.Fatalf("post-invoice debit=%s", got)
		}
	}
}
