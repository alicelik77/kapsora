package healthhttp_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestReportSpecialtyRoundTripCorrectionAndFinancialRedaction(t *testing.T) {
	s := newServer(t)
	schemaID := uuid.New()
	checker := s.h.CreateActor("schema-checker", "Schema Checker")
	s.h.AdminExec(`INSERT INTO health.medical_report_detail_schema
      (id,tenant_id,report_type,report_subtype,schema_version,allowed_detail_keys,
       allowed_service_definition_ids,preparation_types,source_ref,effective_from,status,created_by,activated_by,activated_at)
      VALUES ($1,$2,'IVF','FERTILITY','LOCAL_V1',
       ARRAY['attemptCount','sharedChild','diagnosisExplanation','selectedServiceDefinitionId','plannedAdmissionDate'],
       ARRAY[$3]::uuid[],ARRAY['SPECIALIST']::text[],'synthetic test configuration','2026-01-01','ACTIVE',
       $4,$5,clock_timestamp())`, schemaID, s.tenant, s.definition, s.actor, checker)
	body := map[string]any{
		"personId": s.person, "reportType": "IVF", "reportSubtype": "FERTILITY",
		"issuedAt": "2026-06-15", "validFrom": "2026-06-15", "validTo": "2026-12-31",
		"issuingProviderOrganizationId": s.provider,
		"externalReportNumber":          "OUT-001", "preparationType": "SPECIALIST",
		"specialtyDetails": map[string]any{"schemaVersion": "LOCAL_V1", "attemptCount": 2,
			"sharedChild": false, "diagnosisExplanation": "Synthetic clinical detail marker",
			"selectedServiceDefinitionId": s.definition, "plannedAdmissionDate": "2026-06-16"},
	}
	noSchema := map[string]any{}
	for k, v := range body {
		noSchema[k] = v
	}
	noSchema["reportType"] = "GENERIC"
	delete(noSchema, "reportSubtype")
	delete(noSchema, "specialtyDetails")
	if rec := s.do(t, http.MethodPost, "/api/v1/medical-reports", providerReportPermissions, noSchema); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unconfigured preparation accepted: %d %s", rec.Code, rec.Body.String())
	}
	emptySchema := uuid.New()
	s.h.AdminExec(`INSERT INTO health.medical_report_detail_schema
      (id,tenant_id,report_type,report_subtype,schema_version,allowed_detail_keys,
       allowed_service_definition_ids,preparation_types,source_ref,effective_from,status,created_by,activated_by,activated_at)
      VALUES ($1,$2,'IVF','EMPTY','EMPTY_V1','{}','{}','{}','synthetic empty vocabulary','2026-01-01','ACTIVE',$3,$4,clock_timestamp())`,
		emptySchema, s.tenant, s.actor, checker)
	noVocabulary := map[string]any{}
	for k, v := range body {
		noVocabulary[k] = v
	}
	noVocabulary["reportSubtype"] = "EMPTY"
	delete(noVocabulary, "specialtyDetails")
	if rec := s.do(t, http.MethodPost, "/api/v1/medical-reports", providerReportPermissions, noVocabulary); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty preparation vocabulary accepted: %d %s", rec.Code, rec.Body.String())
	}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"wrong schema", func(b map[string]any) { b["specialtyDetails"].(map[string]any)["schemaVersion"] = "WRONG" }},
		{"negative count", func(b map[string]any) { b["specialtyDetails"].(map[string]any)["attemptCount"] = -1 }},
		{"invalid admission date", func(b map[string]any) { b["specialtyDetails"].(map[string]any)["plannedAdmissionDate"] = "2026-02-30" }},
		{"unconfigured field", func(b map[string]any) { b["specialtyDetails"].(map[string]any)["factorCode"] = "NOT_ALLOWED" }},
		{"foreign service", func(b map[string]any) {
			b["specialtyDetails"].(map[string]any)["selectedServiceDefinitionId"] = uuid.New()
		}},
		{"preparation vocabulary", func(b map[string]any) { b["preparationType"] = "UNLISTED"; delete(b, "specialtyDetails") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyBody := map[string]any{}
			for k, v := range body {
				copyBody[k] = v
			}
			details := map[string]any{}
			for k, v := range body["specialtyDetails"].(map[string]any) {
				details[k] = v
			}
			copyBody["specialtyDetails"] = details
			tc.change(copyBody)
			bad := s.do(t, http.MethodPost, "/api/v1/medical-reports", providerReportPermissions, copyBody)
			if bad.Code != http.StatusUnprocessableEntity && bad.Code != http.StatusBadRequest {
				t.Fatalf("invalid %s = %d: %s", tc.name, bad.Code, bad.Body.String())
			}
		})
	}
	rec := s.do(t, http.MethodPost, "/api/v1/medical-reports", providerReportPermissions, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create specialty report = %d: %s", rec.Code, rec.Body.String())
	}
	first := decode[struct {
		Id               uuid.UUID `json:"id"`
		RowVersion       int64     `json:"rowVersion"`
		SpecialtyDetails struct {
			SharedChild          *bool   `json:"sharedChild"`
			AttemptCount         *int    `json:"attemptCount"`
			PlannedAdmissionDate *string `json:"plannedAdmissionDate"`
		} `json:"specialtyDetails"`
	}](t, rec)
	if first.SpecialtyDetails.SharedChild == nil || *first.SpecialtyDetails.SharedChild || first.SpecialtyDetails.AttemptCount == nil || *first.SpecialtyDetails.AttemptCount != 2 || first.SpecialtyDetails.PlannedAdmissionDate == nil || *first.SpecialtyDetails.PlannedAdmissionDate != "2026-06-16" {
		t.Fatalf("specialty create lost false/count: %s", rec.Body.String())
	}
	patch := map[string]any{"reportType": "IVF", "reportSubtype": "FERTILITY", "issuedAt": "2026-06-15",
		"validFrom": "2026-06-15", "validTo": "2026-12-31", "issuingProviderOrganizationId": s.provider,
		"externalReportNumber": "OUT-001", "preparationType": "UNLISTED"}
	badPatch := s.do(t, http.MethodPatch, "/api/v1/medical-reports/"+first.Id.String(), providerReportPermissions,
		patch, "If-Match", ifMatch(first.RowVersion))
	if badPatch.Code != http.StatusUnprocessableEntity {
		t.Fatalf("draft changed prep bypassed pinned vocabulary: %d %s", badPatch.Code, badPatch.Body.String())
	}
	s.putServices(t, first.Id, etagOf(t, rec))
	s.linkCleanDocument(t, first.Id, "IVF")
	read := s.do(t, http.MethodGet, "/api/v1/medical-reports/"+first.Id.String(), providerReportPermissions, nil)
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), "OUT-001") {
		t.Fatalf("specialty read = %d: %s", read.Code, read.Body.String())
	}
	financial := s.do(t, http.MethodGet, "/api/v1/medical-reports/"+first.Id.String(), sponsorHRPermissions, nil)
	if financial.Code != http.StatusOK {
		t.Fatalf("financial read = %d: %s", financial.Code, financial.Body.String())
	}
	for _, secret := range []string{"OUT-001", "SPECIALIST", "Synthetic clinical detail marker", "specialtyDetails"} {
		if strings.Contains(financial.Body.String(), secret) {
			t.Fatalf("financial projection leaked %s: %s", secret, financial.Body.String())
		}
	}
	draft := s.getReport(t, first.Id, providerReportPermissions)
	s.command(t, first.Id, "submit", providerReportPermissions, nil)
	s.command(t, first.Id, "start-review", reviewerReportPermissions, nil)
	s.command(t, first.Id, "approve", reviewerReportPermissions, nil)
	_ = draft
	correction := s.do(t, http.MethodPost, "/api/v1/medical-reports", providerReportPermissions,
		map[string]any{"personId": s.person, "supersedesReportId": first.Id})
	if correction.Code != http.StatusCreated || !strings.Contains(correction.Body.String(), "OUT-001") ||
		!strings.Contains(correction.Body.String(), "Synthetic clinical detail marker") || !strings.Contains(correction.Body.String(), "2026-06-16") {
		t.Fatalf("correction did not copy specialty snapshot = %d: %s", correction.Code, correction.Body.String())
	}
	old := s.do(t, http.MethodGet, "/api/v1/medical-reports/"+first.Id.String(), providerReportPermissions, nil)
	if !strings.Contains(old.Body.String(), "Synthetic clinical detail marker") {
		t.Fatal("original specialty snapshot changed")
	}
}
