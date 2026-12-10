package healthhttp_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func resolveRequirement(t *testing.T, s *server, in application.RequiredReportRequest) application.RequiredReportResolution {
	t.Helper()
	ctx, cancel := s.h.Ctx()
	defer cancel()
	tx, err := s.h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	result, err := s.svc.ResolveRequiredReport(ctx, tx, in)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestRequiredMedicalReportResolverMatchesApprovedVersionAndAmbiguity(t *testing.T) {
	s := newServer(t)
	day := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	in := application.RequiredReportRequest{TenantID: s.tenant, ProgramID: s.program, PersonID: s.person, ServiceDefinitionID: s.definition, ServiceDate: day, ProviderOrganizationID: &s.provider}
	if got := resolveRequirement(t, s, in); got.Required {
		t.Fatalf("unconfigured requirement = %+v", got)
	}
	checker := s.h.CreateActor("report-requirement-checker", "Requirement Checker")
	s.h.AdminExec(`INSERT INTO health.medical_report_requirement (tenant_id,program_id,service_definition_id,schema_version,required,report_type,effective_from,source_ref,status,created_by,activated_by,activated_at) VALUES($1,$2,$3,'v1',true,$4,'2026-01-01','local-test','ACTIVE',$5,$6,clock_timestamp())`, s.tenant, s.program, s.definition, reportType, s.actor, checker)
	if got := resolveRequirement(t, s, in); !got.Required || got.ReasonCode != application.RequiredReportMissing {
		t.Fatalf("missing report = %+v", got)
	}
	draft := s.createDraft(t, nil)
	in.SelectedReportID = &draft.Id
	if got := resolveRequirement(t, s, in); got.ReportID != nil || got.ReasonCode != application.RequiredReportInvalid {
		t.Fatalf("unapproved report = %+v", got)
	}
	in.SelectedReportID = nil
	first := s.approvedReport(t, nil)
	if got := resolveRequirement(t, s, in); got.ReportID == nil || *got.ReportID != first.Id || got.ReportVersionNo != first.VersionNo || len(got.ReportDocumentIDs) == 0 {
		t.Fatalf("matching report = %+v", got)
	}
	wrong := uuid.New()
	in.SelectedReportID = &wrong
	if got := resolveRequirement(t, s, in); got.ReasonCode != application.RequiredReportInvalid || got.ReportID != nil {
		t.Fatalf("wrong selection = %+v", got)
	}
	in.SelectedReportID = nil
	other := s.otherOrg
	in.ProviderOrganizationID = &other
	if got := resolveRequirement(t, s, in); got.ReasonCode != application.RequiredReportMissing {
		t.Fatalf("wrong provider = %+v", got)
	}
	in.ProviderOrganizationID = &s.provider
	foreignPerson := uuid.New()
	in.PersonID = foreignPerson
	if got := resolveRequirement(t, s, in); got.ReasonCode != application.RequiredReportMissing {
		t.Fatalf("wrong person = %+v", got)
	}
	in.PersonID = s.person
	foreignCase := uuid.New()
	in.CaseID = &foreignCase
	if got := resolveRequirement(t, s, in); got.ReasonCode != application.RequiredReportMissing {
		t.Fatalf("wrong case = %+v", got)
	}
	in.CaseID = nil
	in.ServiceDate = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := resolveRequirement(t, s, in); !got.Required || got.ReasonCode != application.RequiredReportMissing {
		t.Fatalf("out-of-window report = %+v", got)
	}
	in.ServiceDate = day
	second := s.approvedReport(t, nil)
	if got := resolveRequirement(t, s, in); !got.Ambiguous || got.ReasonCode != application.RequiredReportAmbiguous {
		t.Fatalf("ambiguous reports = %+v", got)
	}
	in.SelectedReportID = &second.Id
	if got := resolveRequirement(t, s, in); got.ReportID == nil || *got.ReportID != second.Id {
		t.Fatalf("explicit report = %+v", got)
	}
}

func TestRequiredMedicalReportCandidatesNeedClinicalPermission(t *testing.T) {
	s := newServer(t)
	checker := s.h.CreateActor("candidate-checker", "Candidate Checker")
	s.h.AdminExec(`INSERT INTO health.medical_report_requirement (tenant_id,program_id,service_definition_id,schema_version,required,report_type,effective_from,source_ref,status,created_by,activated_by,activated_at) VALUES($1,$2,$3,'v1',true,$4,'2026-01-01','local-test','ACTIVE',$5,$6,clock_timestamp())`, s.tenant, s.program, s.definition, reportType, s.actor, checker)
	standard := s.approvedReport(t, nil)
	path := "/api/v1/medical-reports/candidates?programId=" + s.program.String() + "&personId=" + s.person.String() + "&serviceDefinitionId=" + s.definition.String() + "&serviceDate=2026-06-20&providerOrganizationId=" + s.provider.String()
	rec := s.do(t, http.MethodGet, path, sponsorHRPermissions, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("financial candidate response = %d: %s", rec.Code, rec.Body.String())
	}
	rec = s.do(t, http.MethodGet, path, providerReportPermissions, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), standard.Id.String()) || strings.Contains(rec.Body.String(), reportSummary) {
		t.Fatalf("clinical candidates = %d: %s", rec.Code, rec.Body.String())
	}
	caseID, _ := s.openCase(t, s.codeStrict, "PRIMARY")
	sensitive := s.approvedReport(t, &caseID)
	sensitivePath := path + "&caseId=" + caseID.String()
	if rec := s.do(t, http.MethodGet, sensitivePath, reviewerReportPermissions, nil); rec.Code != 428 {
		t.Fatalf("sensitive candidate without purpose = %d: %s", rec.Code, rec.Body.String())
	}
	rec = s.do(t, http.MethodGet, sensitivePath, reviewerReportPermissions, nil, "X-Access-Purpose", "MEDICAL_REVIEW")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), sensitive.Id.String()) {
		t.Fatalf("sensitive candidate with purpose = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestReportRequirementPublicationCanSupersedeOpenEndedVersion(t *testing.T) {
	s := newServer(t)
	s.svc.WithAdmissionConfigAuthority(admissionHTTPAuthority{})
	checker := s.h.CreateActor("requirement-publisher", "Requirement Publisher")
	checkerMembership := s.h.CreateMembership(s.tenant, checker)
	makeRC := func(actor, membership uuid.UUID) identity.RequestContext {
		grants := map[string]struct{}{"program.manage": {}, "platform.tenant_settings.manage": {}}
		scopes := []identity.Scope{{Type: "TENANT"}}
		return identity.RequestContext{TenantID: s.tenant, MembershipID: membership, App: identity.AppBackoffice, Principal: identity.Principal{ActorID: actor}, StepUpValid: true, Permissions: grants, PermissionScopes: map[string][]identity.Scope{"program.manage": scopes, "platform.tenant_settings.manage": scopes}}
	}
	makerRC, checkerRC := makeRC(s.actor, s.membership), makeRC(checker, checkerMembership)
	ctx, cancel := s.h.Ctx()
	defer cancel()
	first, err := s.svc.CreateReportRequirement(ctx, makerRC, application.ReportRequirement{ProgramID: s.program, ServiceDefinitionID: s.definition, SchemaVersion: "V1", Required: true, ReportType: reportType, EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), SourceRef: "local test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ActivateReportRequirement(ctx, makerRC, first.ID, first.RowVersion); err == nil {
		t.Fatal("maker activated own requirement")
	}
	if _, err := s.svc.ActivateReportRequirement(ctx, checkerRC, first.ID, first.RowVersion); err != nil {
		t.Fatal(err)
	}
	second, err := s.svc.CreateReportRequirement(ctx, makerRC, application.ReportRequirement{ProgramID: s.program, ServiceDefinitionID: s.definition, SupersedesRequirementID: &first.ID, SchemaVersion: "V2", Required: false, ReportType: reportType, EffectiveFrom: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), SourceRef: "local revised test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ActivateReportRequirement(ctx, checkerRC, second.ID, second.RowVersion); err != nil {
		t.Fatal(err)
	}
	in := application.RequiredReportRequest{TenantID: s.tenant, ProgramID: s.program, PersonID: s.person, ServiceDefinitionID: s.definition, ProviderOrganizationID: &s.provider, ServiceDate: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)}
	if got := resolveRequirement(t, s, in); !got.Required || got.RequirementID == nil || *got.RequirementID != first.ID {
		t.Fatalf("prior requirement = %+v", got)
	}
	in.ServiceDate = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	if got := resolveRequirement(t, s, in); got.Required {
		t.Fatalf("disabled successor = %+v", got)
	}
	var supersessions int
	if err := s.h.Admin.QueryRow(ctx, `SELECT count(*) FROM health.medical_report_requirement_supersession WHERE tenant_id=$1 AND old_requirement_id=$2 AND new_requirement_id=$3 AND cutoff_date='2026-07-01'`, s.tenant, first.ID, second.ID).Scan(&supersessions); err != nil {
		t.Fatal(err)
	}
	if supersessions != 1 {
		t.Fatalf("immutable supersession count = %d", supersessions)
	}
}

func TestHistoricalRequiredReportIgnoresLaterSupersessionButNotEarlierPublication(t *testing.T) {
	s := newServer(t)
	checker := s.h.CreateActor("historical-requirement-checker", "Historical Checker")
	first, second := uuid.New(), uuid.New()
	s.h.AdminExec(`INSERT INTO health.medical_report_requirement
 (id,tenant_id,program_id,service_definition_id,schema_version,required,report_type,effective_from,source_ref,status,created_by,activated_by,activated_at)
 VALUES($1,$2,$3,$4,'HIST_V1',true,$5,'2026-01-01','first','ACTIVE',$6,$7,'2026-06-01T00:00:00Z'),
       ($8,$2,$3,$4,'HIST_V2',false,$5,'2026-07-01','second','ACTIVE',$6,$7,'2026-07-01T00:00:00Z')`,
		first, s.tenant, s.program, s.definition, reportType, s.actor, checker, second)
	s.h.AdminExec(`INSERT INTO health.medical_report_requirement_supersession
 (tenant_id,old_requirement_id,new_requirement_id,cutoff_date,activated_at,activated_by)
 VALUES($1,$2,$3,'2026-07-01','2026-07-01T00:00:00Z',$4)`, s.tenant, first, second, checker)
	ctx, cancel := s.h.Ctx()
	defer cancel()
	tx, err := s.h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	in := application.RequiredReportRequest{TenantID: s.tenant, ProgramID: s.program, ServiceDefinitionID: s.definition, ServiceDate: time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)}
	for _, tc := range []struct {
		name string
		at   time.Time
		want bool
	}{
		{"before publication", time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), false},
		{"before supersession", time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), true},
		{"after disabled successor", time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.svc.RequiredReportAtSubmit(ctx, tx, in, tc.at)
			if err != nil || got != tc.want {
				t.Fatalf("historical requirement = %t, %v; want %t", got, err, tc.want)
			}
		})
	}
}
