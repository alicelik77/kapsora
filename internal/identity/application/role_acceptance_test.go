package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
)

// Each row receives a separate actor and one grant. This catches role leakage that a
// multi-role demo login, or a check of the template constants alone, would conceal.
func TestAllSystemRolesResolveIndependentPositiveAndNegativeAuthority(t *testing.T) {
	f := newAuthzFixture(t)
	ctx := context.Background()
	provider := f.h.CreateTenantOrganization(f.tenantA, "Acceptance provider", "PROVIDER")
	otherProvider := f.h.CreateTenantOrganization(f.tenantA, "Other acceptance provider", "PROVIDER")
	person := f.createPerson(t, f.tenantA, "Acceptance", "Member")
	otherPerson := f.createPerson(t, f.tenantA, "Other", "Member")
	type roleCase struct {
		code      string
		app       identity.App
		allowed   string
		forbidden string
	}
	cases := []roleCase{
		{"TENANT_ADMIN", identity.AppBackoffice, "identity.user.manage", "health.clinical.read"},
		{"PROGRAM_MANAGER", identity.AppBackoffice, "plan.manage", "plan.publish"},
		{"PLAN_PUBLISHER", identity.AppBackoffice, "plan.publish", "plan.manage"},
		{"CONTRACT_MANAGER", identity.AppBackoffice, "contract.manage", "contract.publish"},
		{"CONTRACT_PUBLISHER", identity.AppBackoffice, "contract.publish", "contract.manage"},
		{"RULE_AUTHOR", identity.AppBackoffice, "rule.draft", "rule.publish"},
		{"RULE_APPROVER", identity.AppBackoffice, "rule.publish", "rule.draft"},
		{"MEDICAL_REVIEWER", identity.AppBackoffice, "claim.medical.review", "settlement.approve"},
		{"FINANCIAL_REVIEWER", identity.AppBackoffice, "claim.financial.review", "health.clinical.read"},
		{"PAYER_APPROVER", identity.AppBackoffice, "settlement.approve", "report.export.sensitive"},
		{"AUDITOR", identity.AppBackoffice, "security.audit.read", "program.manage"},
		{"PROVIDER_ADMIN", identity.AppProvider, "provider.practitioner.manage", "health.clinical.read"},
		{"PROVIDER_STAFF", identity.AppProvider, "health.case.manage", "claim.financial.review"},
		{"PROVIDER_BILLING", identity.AppProvider, "batch.submit", "health.clinical.read"},
		{"PROVIDER_RESERVATION", identity.AppProvider, "accommodation.booking.manage", "health.case.read"},
		{"SPONSOR_HR", identity.AppBackoffice, "invoice.read", "health.clinical.read"},
		{"MEMBER", identity.AppMember, "accommodation.booking.create", "member.manage"},
	}
	if got := len(application.RoleTemplates()); got != len(cases) {
		t.Fatalf("role matrix has %d entries; templates have %d", len(cases), got)
	}
	seen := make(map[string]bool, len(cases))
	for i, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			if seen[tc.code] {
				t.Fatalf("duplicate role %s", tc.code)
			}
			seen[tc.code] = true
			template, ok := application.RoleTemplateByCode(tc.code)
			if !ok {
				t.Fatalf("missing template %s", tc.code)
			}
			actor := f.h.CreateActor(fmt.Sprintf("acceptance-role-%02d", i), tc.code)
			grant := application.GrantRoleInput{TenantID: f.tenantA, ActorID: actor, RoleCode: tc.code}
			switch tc.app {
			case identity.AppProvider:
				if template.Scope != application.ScopeOrganization {
					t.Fatalf("provider role has scope %s", template.Scope)
				}
				grant.ScopeType = application.ScopeOrganization
				grant.ScopeID = uuid.NullUUID{UUID: provider, Valid: true}
			case identity.AppMember:
				grant.ScopeType = application.ScopePerson
				grant.ScopeID = uuid.NullUUID{UUID: person, Valid: true}
			default:
				if template.Scope != application.ScopeTenant {
					t.Fatalf("backoffice role has scope %s", template.Scope)
				}
			}
			created, err := f.prov.GrantRole(ctx, grant)
			if err != nil || !created {
				t.Fatalf("grant: created=%t err=%v", created, err)
			}
			rc, err := f.authz.ResolveTenantContext(ctx, sessionFor(actor, f.tenantA), f.tenantA, tc.app, tc.code)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if !rc.Has(tc.allowed) || rc.Has(tc.forbidden) {
				t.Fatalf("allowed %s=%t forbidden %s=%t", tc.allowed, rc.Has(tc.allowed), tc.forbidden, rc.Has(tc.forbidden))
			}
			if _, err := identity.Require(identity.WithRequestContext(ctx, rc), tc.allowed); err != nil {
				t.Fatalf("allowed operation refused: %v", err)
			}
			if _, err := identity.Require(identity.WithRequestContext(ctx, rc), tc.forbidden); err == nil {
				t.Fatalf("forbidden operation %s authorized", tc.forbidden)
			}
			for _, app := range identity.Apps {
				if app == tc.app {
					continue
				}
				other, err := f.authz.ResolveTenantContext(ctx, sessionFor(actor, f.tenantA), f.tenantA, app, tc.code)
				if err != nil {
					t.Fatalf("resolve other app %s: %v", app, err)
				}
				if other.Has(tc.allowed) || len(other.Permissions) != 0 {
					t.Fatalf("role leaked into %s: %v", app, other.PermissionCodes())
				}
			}
			if _, err := f.authz.ResolveTenantContext(ctx, sessionFor(actor, f.tenantB), f.tenantB, tc.app, tc.code); !errors.Is(err, application.ErrNoMembership) {
				t.Fatalf("foreign tenant: %v", err)
			}
			switch tc.app {
			case identity.AppProvider:
				if !rc.CanActForOrganization(tc.allowed, provider) || rc.CanActForOrganization(tc.allowed, otherProvider) {
					t.Fatal("provider organization scope was not preserved with permission")
				}
			case identity.AppMember:
				bound, ok := rc.PersonScope()
				if !ok || bound != person || bound == otherPerson {
					t.Fatalf("member person scope=%s bound=%t", bound, ok)
				}
			default:
				if _, ok := rc.PersonScope(); ok {
					t.Fatal("non-member role acquired a person scope")
				}
			}
		})
	}
	for _, template := range application.RoleTemplates() {
		if !seen[template.Code] {
			t.Errorf("role %s has no independent authority test", template.Code)
		}
	}
}
