package application_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/pricing"
)

func newSpecialtyClaim(t *testing.T, f *fixture, lines []application.NewLineInput) application.ClaimView {
	t.Helper()
	rc := f.providerRC()
	rc.Permissions[application.PermissionClinicalRead] = struct{}{}
	rc.PermissionScopes[application.PermissionClinicalRead] = []identity.Scope{{Type: application.ScopeOrganization,
		ID: uuid.NullUUID{UUID: f.provider, Valid: true}}}
	view, err := f.claims.CreateClaim(context.Background(), rc, application.NewClaimInput{
		PersonID: f.person, ProgramID: f.program, EnrollmentID: f.enrollment,
		ProviderOrganizationID: f.provider, CaseID: &f.caseID,
		ServiceDateFrom: serviceDay, ServiceDateTo: serviceDay, Lines: lines,
	}, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func seedSpecialtyCatalogue(t *testing.T, f *fixture) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var deviceSystem, criterionSystem uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO catalog.code_system
      (tenant_id,code,name,version,authority,valid_from)
      VALUES ($1,'DEVICE_BARCODE','Device barcodes','2026','TENANT','2026-01-01') RETURNING id`, f.tenant).Scan(&deviceSystem); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`INSERT INTO catalog.code_value (tenant_id,code_system_id,code,display,valid_from)
      VALUES ($1,$2,'000012345','Implant','2026-01-01')`, f.tenant, deviceSystem)
	f.h.AdminExec(`INSERT INTO catalog.service_code_mapping
      (tenant_id,service_definition_id,code_system_id,code,valid_from)
      VALUES ($1,$2,$3,'000012345','2026-01-01')`, f.tenant, f.consult, deviceSystem)
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO catalog.code_system
      (tenant_id,code,name,version,authority,valid_from)
      VALUES ($1,'SURGERY_CRITERIA','Surgery criteria','2026','TENANT','2026-01-01') RETURNING id`, f.tenant).Scan(&criterionSystem); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`INSERT INTO catalog.code_value (tenant_id,code_system_id,code,display,valid_from)
      VALUES ($1,$2,'COMPLEX','Complex procedure','2026-01-01')`, f.tenant, criterionSystem)
	return deviceSystem, criterionSystem
}

func seedOperator(t *testing.T, f *fixture) uuid.UUID {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var operator uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO provider.practitioner
      (tenant_id,provider_profile_id,full_name,registration_authority,
       registration_number_cipher,registration_number_hash,registration_number_masked)
      SELECT $1,p.id,'Test Operator','OTHER',decode('01','hex'),decode(repeat('ac',32),'hex'),'***'
      FROM provider.provider_profile p WHERE p.tenant_id=$1 AND p.tenant_organization_id=$2 RETURNING id`,
		f.tenant, f.provider).Scan(&operator); err != nil {
		t.Fatal(err)
	}
	return operator
}

func publishSurgicalPriceRule(t *testing.T, f *fixture, setCode string, criteriaSystem uuid.UUID, broad bool) uuid.UUID {
	t.Helper()
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var setID, versionID uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO rules.rule_set
      (tenant_id,code,name,domain_code,purpose,status)
		VALUES ($1,$2,'Surgery price','HEALTH','PRICE','ACTIVE') RETURNING id`, f.tenant, setCode).Scan(&setID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO rules.rule_set_version
      (tenant_id,rule_set_id,version_no,status,valid_from,input_schema,content_hash,published_at,published_by)
      VALUES ($1,$2,1,'PUBLISHED','2026-01-01','{"surgicalCriteria":"list"}'::jsonb,
      'surgery-rule',clock_timestamp(),$3) RETURNING id`, f.tenant, setID, f.actor).Scan(&versionID); err != nil {
		t.Fatal(err)
	}
	token := pricing.SurgicalCriterionRuleCode(criteriaSystem, "2026", "COMPLEX")
	condition := `"` + token + `" in surgicalCriteria`
	if broad {
		condition = "true"
	}
	f.h.AdminExec(`INSERT INTO rules.rule
      (tenant_id,rule_set_version_id,code,name,priority,condition,actions,explanation_code)
	      VALUES ($1,$2,$3,'Complex',10,$4,
      '[{"type":"ADJUST_PRICE","payload":{"method":"PERCENT","value":"150"}}]'::jsonb,'SURGERY_PRICE')`,
		f.tenant, versionID, token, condition)
	return versionID
}

func TestSpecialtyBarcodeAndSurgeryPriceEvidence(t *testing.T) {
	f := newFixture(t)
	_, criteria := seedSpecialtyCatalogue(t, f)
	operator := seedOperator(t, f)
	versionID := publishSurgicalPriceRule(t, f, "SURGERY_PRICE_A", criteria, false)
	otherVersionID := publishSurgicalPriceRule(t, f, "SURGERY_PRICE_B", criteria, true)
	device := f.consultLine(1)
	device.DeviceItem = &application.DeviceItem{Barcode: "000012345", CodeSystemCode: "DEVICE_BARCODE", CodeSystemVersion: "2026"}
	surgery := f.physioLine(2, "1", "250")
	surgery.Surgery = &application.SurgeryItem{OperatorPractitionerID: operator,
		SpecialCircumstanceCodeSystemID: &criteria, SpecialCircumstanceCodes: []string{"COMPLEX"}}
	draft := newSpecialtyClaim(t, f, []application.NewLineInput{device, surgery})
	draft, err := f.claims.GetClaim(context.Background(), f.medicalRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if draft.Lines[0].Line.DeviceItem == nil || draft.Lines[0].Line.DeviceItem.Barcode != "000012345" {
		t.Fatalf("device barcode lost: %+v", draft.Lines[0].Line.DeviceItem)
	}
	_ = submitClaim(t, f, draft)
	submitted, err := f.claims.GetClaim(context.Background(), f.medicalRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if submitted.Claim.Status != domain.StatusApproved && submitted.Claim.Status != domain.StatusAutoAdjudicated && submitted.Claim.Status != domain.StatusPendingFinancial {
		t.Fatalf("unexpected status %s", submitted.Claim.Status)
	}
	var surgical *application.PricingEvidence
	for _, line := range submitted.Lines {
		if line.Line.LineNo == 1 && (line.PricingEvidence == nil || line.PricingEvidence.ResultingContractAmount != consultPrice) {
			t.Fatalf("broad specialty rule adjusted unrelated line: %+v", line.PricingEvidence)
		}
		if line.Line.LineNo == 2 {
			surgical = line.PricingEvidence
		}
	}
	if surgical == nil || surgical.BaseContractAmount != "250" || surgical.ResultingContractAmount != "375" ||
		len(surgical.AppliedCriterionCodes) != 1 || surgical.AppliedCriterionCodes[0] != "COMPLEX" ||
		len(surgical.RuleSetVersionIDs) != 2 || surgical.RuleSetVersionIDs[0] != versionID || surgical.RuleSetVersionIDs[1] != otherVersionID {
		t.Fatalf("surgical pricing evidence: %+v", surgical)
	}
	financial, err := f.claims.GetClaim(context.Background(), f.sponsorHRRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range financial.Lines {
		if line.Line.DeviceItem != nil || line.Line.Surgery != nil || line.PricingEvidence != nil {
			t.Fatalf("clinical specialty leaked into financial view: %+v", line)
		}
	}
}

func TestUnpricedSurgeryCriterionNeedsFinancialReview(t *testing.T) {
	f := newFixture(t)
	_, criteria := seedSpecialtyCatalogue(t, f)
	operator := seedOperator(t, f)
	line := f.consultLine(1)
	line.Surgery = &application.SurgeryItem{OperatorPractitionerID: operator,
		SpecialCircumstanceCodeSystemID: &criteria, SpecialCircumstanceCodes: []string{"COMPLEX"}}
	draft := newSpecialtyClaim(t, f, []application.NewLineInput{line})
	_ = submitClaim(t, f, draft)
	submitted, err := f.claims.GetClaim(context.Background(), f.medicalRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if submitted.Claim.Status != domain.StatusPendingFinancial || len(submitted.Lines[0].PricingEvidence.UnpricedCriterionCodes) != 1 {
		t.Fatalf("unpriced criterion did not route to finance: %s %+v", submitted.Claim.Status, submitted.Lines[0].PricingEvidence)
	}
	financial, err := f.claims.GetClaim(context.Background(), f.financialRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(financial)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "COMPLEX") {
		t.Fatalf("clinical criterion leaked to financial response: %s", encoded)
	}
}

func TestSurgeryCriterionFromDifferentCatalogueCannotBorrowPriceRule(t *testing.T) {
	f := newFixture(t)
	_, trusted := seedSpecialtyCatalogue(t, f)
	publishSurgicalPriceRule(t, f, "SURGERY_PRICE_TRUSTED", trusted, true)
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var unrelated uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO catalog.code_system
      (tenant_id,code,name,version,authority,valid_from)
      VALUES ($1,'OTHER_CRITERIA','Other criteria','2026','TENANT','2026-01-01') RETURNING id`, f.tenant).Scan(&unrelated); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`INSERT INTO catalog.code_value (tenant_id,code_system_id,code,display,valid_from)
      VALUES ($1,$2,'COMPLEX','Unrelated code','2026-01-01')`, f.tenant, unrelated)
	operator := seedOperator(t, f)
	line := f.consultLine(1)
	line.Surgery = &application.SurgeryItem{OperatorPractitionerID: operator,
		SpecialCircumstanceCodeSystemID: &unrelated, SpecialCircumstanceCodes: []string{"COMPLEX"}}
	draft := newSpecialtyClaim(t, f, []application.NewLineInput{line})
	_ = submitClaim(t, f, draft)
	view, err := f.claims.GetClaim(context.Background(), f.medicalRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if view.Claim.Status != domain.StatusPendingFinancial || len(view.Lines[0].PricingEvidence.UnpricedCriterionCodes) != 1 ||
		len(view.Lines[0].PricingEvidence.AppliedCriterionCodes) != 0 {
		t.Fatalf("unrelated code borrowed trusted price: %s %+v", view.Claim.Status, view.Lines[0].PricingEvidence)
	}
}

func TestSpecialtySubmitRejectsDisabledMappingAndFinancialEditPreservesHiddenDetail(t *testing.T) {
	f := newFixture(t)
	seedSpecialtyCatalogue(t, f)
	line := f.consultLine(1)
	line.DeviceItem = &application.DeviceItem{Barcode: "000012345", CodeSystemCode: "DEVICE_BARCODE", CodeSystemVersion: "2026"}
	draft := newSpecialtyClaim(t, f, []application.NewLineInput{line})
	if _, err := f.claims.PutLines(context.Background(), f.providerRC(), draft.Claim.ID,
		[]application.NewLineInput{f.consultLine(2)}, draft.Claim.RowVersion); err == nil {
		t.Fatal("financial replacement deleted a hidden clinical line")
	}
	plain := f.consultLine(1)
	edited, err := f.claims.PutLines(context.Background(), f.providerRC(), draft.Claim.ID,
		[]application.NewLineInput{plain}, draft.Claim.RowVersion)
	if err != nil {
		t.Fatalf("financial edit of nonclinical amount lost eligibility: %v", err)
	}
	clinical, err := f.claims.GetClaim(context.Background(), f.medicalRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if clinical.Lines[0].Line.DeviceItem == nil || clinical.Lines[0].Line.DeviceItem.Barcode != "000012345" {
		t.Fatalf("financial edit erased hidden barcode: %+v", clinical.Lines[0].Line.DeviceItem)
	}
	f.h.AdminExec(`UPDATE catalog.service_code_mapping SET valid_to='2026-06-01'
      WHERE tenant_id=$1 AND service_definition_id=$2 AND code='000012345'`, f.tenant, f.consult)
	_, err = f.claims.Submit(context.Background(), f.providerRC(), draft.Claim.ID, edited.Claim.RowVersion, application.AccessRequest{})
	if err == nil {
		t.Fatal("disabled mapping accepted at submit")
	}
	after, err := f.claims.GetClaim(context.Background(), f.medicalRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if after.Claim.Status != domain.StatusDraft || after.Claim.RowVersion != edited.Claim.RowVersion {
		t.Fatalf("failed submit changed draft: %s/v%d", after.Claim.Status, after.Claim.RowVersion)
	}
}
