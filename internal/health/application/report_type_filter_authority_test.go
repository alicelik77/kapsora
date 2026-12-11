package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// The report-type SQL predicate receives these scopes, then compares each one
// with the report's stored person and issuing provider. This matrix pins that
// extraction to decide, which remains the projection authority.
func TestReportTypeFilterScopesAgreeWithProjection(t *testing.T) {
	providerA, providerB := uuid.New(), uuid.New()
	personA, personB := uuid.New(), uuid.New()
	valid := func(kind string, id uuid.UUID) identity.Scope {
		return identity.Scope{Type: kind, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	grants := []struct {
		name         string
		clinical     []identity.Scope
		sensitive    []identity.Scope
		bound        uuid.NullUUID
		hasClinical  bool
		hasSensitive bool
	}{
		{name: "tenant both", clinical: []identity.Scope{{Type: "TENANT"}}, sensitive: []identity.Scope{{Type: "TENANT"}}, hasClinical: true, hasSensitive: true},
		{name: "clinical tenant only", clinical: []identity.Scope{{Type: "TENANT"}}, hasClinical: true},
		{name: "sensitive tenant only", sensitive: []identity.Scope{{Type: "TENANT"}}, hasSensitive: true},
		{name: "provider both", clinical: []identity.Scope{valid("ORGANIZATION", providerA)}, sensitive: []identity.Scope{valid("ORGANIZATION", providerA)}, hasClinical: true, hasSensitive: true},
		{name: "different providers", clinical: []identity.Scope{valid("ORGANIZATION", providerA)}, sensitive: []identity.Scope{valid("ORGANIZATION", providerB)}, hasClinical: true, hasSensitive: true},
		{name: "tenant clinical provider sensitive", clinical: []identity.Scope{{Type: "TENANT"}}, sensitive: []identity.Scope{valid("ORGANIZATION", providerB)}, hasClinical: true, hasSensitive: true},
		{name: "person both bound", clinical: []identity.Scope{valid("PERSON", personA)}, sensitive: []identity.Scope{valid("PERSON", personA)}, bound: uuid.NullUUID{UUID: personA, Valid: true}, hasClinical: true, hasSensitive: true},
		{name: "person grant unbound", clinical: []identity.Scope{valid("PERSON", personA)}, sensitive: []identity.Scope{valid("PERSON", personA)}, hasClinical: true, hasSensitive: true},
		{name: "person grant wrong binding", clinical: []identity.Scope{valid("PERSON", personA)}, sensitive: []identity.Scope{valid("PERSON", personA)}, bound: uuid.NullUUID{UUID: personB, Valid: true}, hasClinical: true, hasSensitive: true},
		{name: "malformed tenant and valid organization", clinical: []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: providerB, Valid: true}}, valid("ORGANIZATION", providerA)}, sensitive: []identity.Scope{{Type: "TENANT"}}, hasClinical: true, hasSensitive: true},
		{name: "malformed organization and valid tenant", clinical: []identity.Scope{{Type: "ORGANIZATION"}, {Type: "TENANT"}}, sensitive: []identity.Scope{{Type: "TENANT"}}, hasClinical: true, hasSensitive: true},
		{name: "malformed person and valid person", clinical: []identity.Scope{{Type: "PERSON"}, valid("PERSON", personA)}, sensitive: []identity.Scope{valid("PERSON", personA)}, bound: uuid.NullUUID{UUID: personA, Valid: true}, hasClinical: true, hasSensitive: true},
		{name: "zero organization", clinical: []identity.Scope{valid("ORGANIZATION", uuid.Nil)}, hasClinical: true},
		{name: "non-null zero tenant", clinical: []identity.Scope{valid("TENANT", uuid.Nil)}, hasClinical: true},
		{name: "null nonzero tenant", clinical: []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: providerA}}}, hasClinical: true},
		{name: "unsupported scope", clinical: []identity.Scope{valid("PROGRAM", providerA)}, hasClinical: true},
		{name: "scopes without permission", clinical: []identity.Scope{{Type: "TENANT"}}, sensitive: []identity.Scope{{Type: "TENANT"}}},
	}
	resources := []struct {
		name     string
		resource ClinicalResource
	}{
		{name: "provider A person A", resource: ClinicalResource{PersonID: personA, ProviderOrganizationID: &providerA}},
		{name: "provider B person A", resource: ClinicalResource{PersonID: personA, ProviderOrganizationID: &providerB}},
		{name: "no provider person A", resource: ClinicalResource{PersonID: personA}},
		{name: "provider A person B", resource: ClinicalResource{PersonID: personB, ProviderOrganizationID: &providerA}},
		{name: "no provider no person", resource: ClinicalResource{}},
	}
	for _, tc := range grants {
		t.Run(tc.name, func(t *testing.T) {
			rc := identity.RequestContext{PermissionScopes: map[string][]identity.Scope{
				PermissionClinicalRead: tc.clinical, PermissionSensitiveRead: tc.sensitive,
			}, PersonID: tc.bound, Permissions: map[string]struct{}{}}
			if tc.hasClinical {
				rc.Permissions[PermissionClinicalRead] = struct{}{}
			}
			if tc.hasSensitive {
				rc.Permissions[PermissionSensitiveRead] = struct{}{}
			}
			clinical := reportTypeScopeFor(rc, PermissionClinicalRead)
			sensitive := reportTypeScopeFor(rc, PermissionSensitiveRead)
			for _, row := range resources {
				for _, sensitivity := range []string{domain.SensitivityStandard, domain.SensitivitySensitive} {
					for _, req := range []AccessRequest{{}, {PurposeCode: "MEDICAL_REVIEW"}, {PurposeCode: "MEDICAL_REVIEW", FinancialOnly: true}} {
						projected, _ := decide(rc, sensitivity, req, row.resource)
						// This is the boolean shape SQL must apply before LIMIT.
						selected := !req.FinancialOnly && reportTypeScopeMatches(clinical, row.resource) &&
							(sensitivity != domain.SensitivitySensitive ||
								req.PurposeCode != "" && reportTypeScopeMatches(sensitive, row.resource))
						if selected != (projected.projection == ProjectionClinical) {
							t.Fatalf("resource=%s sensitivity=%s request=%+v selected=%t projection=%s", row.name, sensitivity, req, selected, projected.projection)
						}
					}
				}
			}
		})
	}
}

// Keep this model explicit: SQL checks TENANT, provider membership and PERSON
// independently. A malformed alternative must not cancel a valid alternative.
func reportTypeScopeMatches(scope ReportTypeScope, resource ClinicalResource) bool {
	if scope.Tenant {
		return true
	}
	if scope.PersonID != nil && resource.PersonID != uuid.Nil && *scope.PersonID == resource.PersonID {
		return true
	}
	if resource.ProviderOrganizationID != nil {
		for _, id := range scope.OrganizationIDs {
			if id == *resource.ProviderOrganizationID {
				return true
			}
		}
	}
	return false
}
