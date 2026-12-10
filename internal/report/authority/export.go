// Package authority interprets permission-specific grant provenance for report
// reads and exports. Resource access follows the stored provider boundary.
package authority

import (
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

const (
	Export          = "report.export"
	ExportSensitive = "report.export.sensitive"
	Read            = "report.read"
)

// Scope contains only well-formed grants carrying the named permission.
// An empty list with Tenant false grants nothing.
type Scope struct {
	Tenant        bool
	Organizations []uuid.UUID
}

func For(rc identity.RequestContext, permission string) Scope {
	var out Scope
	if !rc.Has(permission) {
		return out
	}
	seen := make(map[uuid.UUID]struct{})
	for _, grant := range rc.PermissionScopes[permission] {
		switch grant.Type {
		case "TENANT":
			if !grant.ID.Valid && grant.ID.UUID == uuid.Nil {
				out.Tenant = true
			}
		case "ORGANIZATION":
			if grant.ID.Valid && grant.ID.UUID != uuid.Nil {
				if _, ok := seen[grant.ID.UUID]; !ok {
					seen[grant.ID.UUID] = struct{}{}
					out.Organizations = append(out.Organizations, grant.ID.UUID)
				}
			}
		}
	}
	return out
}

// Allows checks a stored resource's provider boundary. A nil provider means tenant-wide.
func (s Scope) Allows(provider *uuid.UUID) bool {
	if s.Tenant {
		return true
	}
	if provider == nil || *provider == uuid.Nil {
		return false
	}
	for _, id := range s.Organizations {
		if id == *provider {
			return true
		}
	}
	return false
}

// IDs is the SQL scope argument: empty means tenant-wide, while an impossible id
// denies all rows when no valid grant exists.
func (s Scope) IDs() []uuid.UUID {
	if s.Tenant {
		return []uuid.UUID{}
	}
	if len(s.Organizations) == 0 {
		return []uuid.UUID{uuid.Nil}
	}
	return s.Organizations
}
