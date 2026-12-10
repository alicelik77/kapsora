package dbtests

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// This runs the generated PostgreSQL query, so the three grant alternatives and
// sensitive narrowing are proved at the point before ORDER BY and LIMIT.
func TestMedicalReportTypeFilterSQLClinicalEligibility(t *testing.T) {
	h := dbtest.New(t)
	s := seedReport(h, "MR_TYPE_AUTH")
	ctx, cancel := h.Ctx()
	defer cancel()
	providerB := h.CreateTenantOrganization(s.tenant, "Second provider", "PROVIDER")
	var sensitiveCase uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO health.health_case
		(tenant_id, person_id, program_id, enrollment_id, case_type,
		 provider_organization_id, created_by)
		VALUES ($1, $2, $3, $4, 'OUTPATIENT', $5, $6) RETURNING id`,
		s.tenant, s.person, s.program, s.enrollment, s.provider, s.actor).Scan(&sensitiveCase); err != nil {
		t.Fatalf("insert sensitive case: %v", err)
	}
	h.AdminExec(`UPDATE health.health_case SET sensitivity='SENSITIVE'
		WHERE tenant_id=$1 AND id=$2`, s.tenant, sensitiveCase)
	var providerBCase uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO health.health_case
		(tenant_id, person_id, program_id, enrollment_id, case_type,
		 provider_organization_id, created_by)
		VALUES ($1, $2, $3, $4, 'OUTPATIENT', $5, $6) RETURNING id`,
		s.tenant, s.person, s.program, s.enrollment, providerB, s.actor).Scan(&providerBCase); err != nil {
		t.Fatalf("insert second provider case: %v", err)
	}
	insert := func(reference string, caseID, providerID *uuid.UUID) uuid.UUID {
		t.Helper()
		id := uuid.New()
		h.AdminExec(`INSERT INTO health.medical_report
			(id, tenant_id, person_id, case_id, reference, version_no, root_report_id,
			 report_type, issuing_provider_organization_id, issued_at, valid_from, valid_to,
			 status, created_by)
			VALUES ($1, $2, $3, $4, $5, 1, $1, 'FIZIK_TEDAVI', $6,
			 '2026-06-15', '2026-06-15', '2026-12-31', 'DRAFT', $7)`,
			id, s.tenant, s.person, caseID, reference, providerID, s.actor)
		return id
	}
	standard := insert("MR-20260615-TYPEAAAA", &s.healthCase, &s.provider)
	sensitive := insert("MR-20260615-TYPEBBBB", &sensitiveCase, &s.provider)
	unattached := insert("MR-20260615-TYPECCCC", nil, nil)
	otherProvider := insert("MR-20260615-TYPEDDDD", &providerBCase, &providerB)
	typeCode := "FIZIK_TEDAVI"
	type testcase struct {
		name   string
		params sqlcgen.ListMedicalReportsParams
		want   []uuid.UUID
	}
	base := sqlcgen.ListMedicalReportsParams{TenantID: s.tenant, ReportType: &typeCode, PageSize: 10}
	tests := []testcase{
		{name: "no clinical provenance", params: base},
		{name: "tenant clinical excludes sensitive", params: withReportTypeScopes(base, true, nil, nil, false, nil, nil, true), want: []uuid.UUID{standard, unattached, otherProvider}},
		{name: "tenant clinical and sensitive", params: withReportTypeScopes(base, true, nil, nil, true, nil, nil, true), want: []uuid.UUID{standard, sensitive, unattached, otherProvider}},
		{name: "tenant sensitive needs purpose", params: withReportTypeScopes(base, true, nil, nil, true, nil, nil, false), want: []uuid.UUID{standard, unattached, otherProvider}},
		{name: "provider A clinical", params: withReportTypeScopes(base, false, []uuid.UUID{s.provider}, nil, false, nil, nil, true), want: []uuid.UUID{standard}},
		{name: "provider A clinical and sensitive", params: withReportTypeScopes(base, false, []uuid.UUID{s.provider}, nil, false, []uuid.UUID{s.provider}, nil, true), want: []uuid.UUID{standard, sensitive}},
		{name: "provider grants do not combine", params: withReportTypeScopes(base, false, []uuid.UUID{s.provider}, nil, false, []uuid.UUID{providerB}, nil, true), want: []uuid.UUID{standard}},
		{name: "person clinical and sensitive", params: withReportTypeScopes(base, false, nil, &s.person, false, nil, &s.person, true), want: []uuid.UUID{standard, sensitive, unattached, otherProvider}},
		{name: "wrong person", params: withReportTypeScopes(base, false, nil, &s.actor, false, nil, &s.actor, true)},
		{name: "base provider boundary intersects clinical tenant", params: func() sqlcgen.ListMedicalReportsParams {
			p := withReportTypeScopes(base, true, nil, nil, true, nil, nil, true)
			p.ScopeIds = []uuid.UUID{s.provider}
			return p
		}(), want: []uuid.UUID{standard, sensitive}},
		{name: "unfiltered financial rows preserved", params: sqlcgen.ListMedicalReportsParams{TenantID: s.tenant, PageSize: 10}, want: []uuid.UUID{standard, sensitive, unattached, otherProvider}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := sqlcgen.New(h.Admin).ListMedicalReports(ctx, tc.params)
			if err != nil {
				t.Fatalf("list reports: %v", err)
			}
			got := make([]uuid.UUID, 0, len(rows))
			for _, row := range rows {
				got = append(got, row.ID)
			}
			slices.SortFunc(got, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
			want := slices.Clone(tc.want)
			slices.SortFunc(want, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
			if !slices.Equal(got, want) {
				t.Fatalf("IDs = %v, want %v", got, want)
			}
		})
	}
}

func withReportTypeScopes(p sqlcgen.ListMedicalReportsParams,
	clinicalTenant bool, clinicalOrgs []uuid.UUID, clinicalPerson *uuid.UUID,
	sensitiveTenant bool, sensitiveOrgs []uuid.UUID, sensitivePerson *uuid.UUID,
	purpose bool,
) sqlcgen.ListMedicalReportsParams {
	p.ClinicalTenant, p.ClinicalScopeIds = clinicalTenant, clinicalOrgs
	p.SensitiveTenant, p.SensitiveScopeIds, p.SensitivePurpose = sensitiveTenant, sensitiveOrgs, purpose
	if clinicalPerson != nil {
		p.ClinicalPersonID = uuid.NullUUID{UUID: *clinicalPerson, Valid: true}
	}
	if sensitivePerson != nil {
		p.SensitivePersonID = uuid.NullUUID{UUID: *sensitivePerson, Valid: true}
	}
	return p
}
