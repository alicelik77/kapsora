package application

import (
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

// ReportTypeScope is the clinical grant provenance passed to the report list
// query. Its alternatives mirror ClinicalGrantFor: tenant, issuing provider or
// the exact person accepted by the resolver. An empty scope denies every row.
type ReportTypeScope struct {
	Tenant          bool
	OrganizationIDs []uuid.UUID
	PersonID        *uuid.UUID
}

func reportTypeScopeFor(rc identity.RequestContext, permission string) ReportTypeScope {
	var scope ReportTypeScope
	if !rc.Has(permission) {
		return scope
	}
	boundPerson, personBound := rc.PersonScope()
	seen := make(map[uuid.UUID]struct{})
	for _, grant := range rc.PermissionScopes[permission] {
		switch grant.Type {
		case "TENANT":
			if !grant.ID.Valid && grant.ID.UUID == uuid.Nil {
				scope.Tenant = true
			}
		case ScopeOrganization:
			if grant.ID.Valid && grant.ID.UUID != uuid.Nil {
				if _, exists := seen[grant.ID.UUID]; !exists {
					seen[grant.ID.UUID] = struct{}{}
					scope.OrganizationIDs = append(scope.OrganizationIDs, grant.ID.UUID)
				}
			}
		case identity.ScopePerson:
			if personBound && grant.ID.Valid && grant.ID.UUID == boundPerson {
				person := boundPerson
				scope.PersonID = &person
			}
		}
	}
	return scope
}
