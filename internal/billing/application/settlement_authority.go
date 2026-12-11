package application

import (
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

// settlementOperationScope unions only valid grants carrying one of this operation's
// permissions. Payment's alternatives are independent: an invalid record_payment grant
// cannot hide a valid approve grant for the same provider.
func settlementOperationScope(rc identity.RequestContext, permissions ...string) Scope {
	ids := make([]uuid.UUID, 0)
	seen := make(map[uuid.UUID]struct{})
	for _, permission := range permissions {
		if !rc.Has(permission) {
			continue
		}
		for _, grant := range rc.PermissionScopes[permission] {
			switch grant.Type {
			case "TENANT":
				if !grant.ID.Valid && grant.ID.UUID == uuid.Nil {
					return Scope{}
				}
			case "ORGANIZATION":
				if grant.ID.Valid && grant.ID.UUID != uuid.Nil {
					if _, ok := seen[grant.ID.UUID]; !ok {
						seen[grant.ID.UUID] = struct{}{}
						ids = append(ids, grant.ID.UUID)
					}
				}
			}
		}
	}
	return Scope{OrganizationIDs: ids}
}

func checkSettlementOperationScope(rc identity.RequestContext, providerID uuid.UUID, permissions ...string) error {
	for _, permission := range permissions {
		if rc.CanActForOrganization(permission, providerID) {
			return nil
		}
	}
	return ErrProviderScope
}
