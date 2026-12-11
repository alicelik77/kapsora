package application

import (
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

// reimbursementPersonGrant binds the operation's permission to the resolved
// person on the same valid PERSON grant. A flat permission or a separate person
// grant cannot authorize the operation.
func reimbursementPersonGrant(rc identity.RequestContext, permission string, personID uuid.UUID) bool {
	if !rc.Has(permission) || personID == uuid.Nil || !rc.PersonID.Valid || rc.PersonID.UUID != personID {
		return false
	}
	for _, scope := range rc.PermissionScopes[permission] {
		if scope.Type == identity.ScopePerson && scope.ID.Valid && scope.ID.UUID == personID {
			return true
		}
	}
	return false
}

func reimbursementFinanceGrant(rc identity.RequestContext, providerID uuid.UUID, permissions ...string) bool {
	for _, permission := range permissions {
		if rc.CanActForOrganization(permission, providerID) {
			return true
		}
	}
	return false
}

func reimbursementReadGrant(rc identity.RequestContext, record ReimbursementRecord) bool {
	if reimbursementPersonGrant(rc, PermissionServiceRequestRead, record.PersonID) {
		return true
	}
	return reimbursementFinanceGrant(rc, record.ProviderOrganizationID, PermissionClaimFinancialReview)
}
