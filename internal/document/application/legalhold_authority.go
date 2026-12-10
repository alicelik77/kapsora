package application

import (
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

// legalHoldScopeOf uses only the grant that carries legal-hold management. Legal
// holds have no member compatibility path: a staff actor must present an
// app-eligible TENANT or ORGANIZATION grant for this exact operation.
func legalHoldScopeOf(rc identity.RequestContext) Scope {
	if rc.TenantID == uuid.Nil || rc.MembershipID == uuid.Nil ||
		rc.Principal.ActorID == uuid.Nil || !rc.Has(PermissionLegalHold) ||
		(rc.App != identity.AppBackoffice && rc.App != identity.AppProvider) {
		return Scope{Denied: true}
	}
	ids := make([]uuid.UUID, 0)
	seen := make(map[uuid.UUID]struct{})
	for _, grant := range rc.PermissionScopes[PermissionLegalHold] {
		switch grant.Type {
		case "TENANT":
			if rc.App == identity.AppBackoffice && !grant.ID.Valid && grant.ID.UUID == uuid.Nil {
				return Scope{}
			}
		case ScopeOrganization:
			if rc.App == identity.AppProvider && grant.ID.Valid && grant.ID.UUID != uuid.Nil {
				if _, duplicate := seen[grant.ID.UUID]; !duplicate {
					seen[grant.ID.UUID] = struct{}{}
					ids = append(ids, grant.ID.UUID)
				}
			}
		}
	}
	if len(ids) == 0 {
		return Scope{Denied: true}
	}
	return Scope{OrganizationIDs: ids}
}

// LegalHoldAllowed lets the HTTP handler refuse malformed provenance before it
// parses a target or If-Match. The application independently checks the same
// operation before touching a hold.
func LegalHoldAllowed(rc identity.RequestContext) bool {
	return !legalHoldScopeOf(rc).Denied
}
