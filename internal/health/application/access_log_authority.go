package application

import (
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

// CanReadTenantAccessLog requires a tenant-wide grant of audit.read itself.
// RequestContext contains only grants eligible for its resolved app, so this
// check also retains the resolver's app boundary without a second app policy.
func CanReadTenantAccessLog(rc identity.RequestContext) bool {
	if !rc.Has(PermissionAuditRead) {
		return false
	}
	for _, scope := range rc.PermissionScopes[PermissionAuditRead] {
		if scope.Type == "TENANT" && !scope.ID.Valid && scope.ID.UUID == uuid.Nil {
			return true
		}
	}
	return false
}
