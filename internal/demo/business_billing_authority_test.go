package demo

import (
	"testing"

	"github.com/google/uuid"

	billingapp "github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestDemoBillingCallersCarryExplicitOperationScope(t *testing.T) {
	tenant, actor, provider := uuid.New(), uuid.New(), uuid.New()
	permissions := []string{
		billingapp.PermissionRead, billingapp.PermissionManage,
		billingapp.PermissionBatchCreate, billingapp.PermissionBatchSubmit,
		billingapp.PermissionBatchReview,
		billingapp.PermissionSettlementRead, billingapp.PermissionSettlementApprove,
		billingapp.PermissionSettlementRecordPayment,
		billingapp.PermissionClaimFinancialReview,
	}
	other := uuid.New()
	for _, tc := range []struct {
		name         string
		rc           identity.RequestContext
		otherAllowed bool
	}{
		{name: "provider", rc: rcOrganization(tenant, actor, provider, permissions...)},
		{name: "tenant", rc: rcTenant(tenant, actor, permissions...), otherAllowed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, permission := range permissions {
				if !tc.rc.CanActForOrganization(permission, provider) || tc.rc.CanActForOrganization(permission, other) != tc.otherAllowed {
					t.Fatalf("%s has incorrect operation scope for %s", tc.name, permission)
				}
			}
		})
	}
	for _, tc := range []struct {
		name string
		rc   identity.RequestContext
	}{
		{name: "provider_read_only", rc: rcOrganization(tenant, actor, provider, billingapp.PermissionSettlementRead)},
		{name: "tenant_read_only", rc: rcTenant(tenant, actor, billingapp.PermissionSettlementRead)},
	} {
		t.Run(tc.name+"_does_not_grant_commands", func(t *testing.T) {
			for _, permission := range []string{
				billingapp.PermissionSettlementApprove,
				billingapp.PermissionSettlementRecordPayment,
			} {
				if _, ok := tc.rc.Permissions[permission]; ok || tc.rc.CanActForOrganization(permission, provider) {
					t.Fatalf("%s unexpectedly grants %s", tc.name, permission)
				}
			}
		})
	}
}

func TestDemoReimbursementMemberCarriesOnlyPersonAuthority(t *testing.T) {
	tenant, actor, person, provider := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, permission := range []string{billingapp.PermissionServiceRequestRead, billingapp.PermissionServiceRequestCreate} {
		rc := rcPerson(tenant, actor, person, permission)
		grants := rc.PermissionScopes[permission]
		if len(grants) != 1 || grants[0].Type != identity.ScopePerson || !grants[0].ID.Valid || grants[0].ID.UUID != person {
			t.Fatalf("member %s is missing exact person provenance", permission)
		}
		if id, ok := rc.PersonScope(); !ok || id != person {
			t.Fatal("member resolved person does not match its permission")
		}
		other := billingapp.PermissionServiceRequestCreate
		if permission == other {
			other = billingapp.PermissionServiceRequestRead
		}
		if rc.Has(other) || len(rc.PermissionScopes[other]) != 0 {
			t.Fatalf("member unexpectedly receives %s", other)
		}
	}
	// A PERSON fixture must never inherit finance's tenant scope from rcTenant.
	rc := rcPerson(tenant, actor, person, billingapp.PermissionClaimFinancialReview)
	if rc.CanActForOrganization(billingapp.PermissionClaimFinancialReview, provider) {
		t.Fatal("member fixture inherited tenant-wide financial authority")
	}
}
