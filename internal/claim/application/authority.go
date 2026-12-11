package application

import (
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

// scopeForPermission uses only the provenance of the operation being performed.
// An empty restricted scope is a denial, including missing or malformed grants.
func scopeForPermission(rc identity.RequestContext, permission string) Scope {
	denied := Scope{OrganizationIDs: []uuid.UUID{}}
	if !rc.Has(permission) {
		return denied
	}
	var ids []uuid.UUID
	for _, grant := range rc.PermissionScopes[permission] {
		switch grant.Type {
		case "TENANT":
			if !grant.ID.Valid && grant.ID.UUID == uuid.Nil {
				return Scope{}
			}
		case ScopeOrganization:
			if grant.ID.Valid && grant.ID.UUID != uuid.Nil {
				ids = append(ids, grant.ID.UUID)
			}
		}
	}
	if len(ids) == 0 {
		return denied
	}
	return Scope{OrganizationIDs: ids}
}

func permitsProvider(rc identity.RequestContext, permission string, provider uuid.UUID) bool {
	if provider == uuid.Nil {
		return false
	}
	scope := scopeForPermission(rc, permission)
	if !scope.Restricted() {
		return true
	}
	for _, id := range scope.OrganizationIDs {
		if id == provider {
			return true
		}
	}
	return false
}

func checkProviderPermission(rc identity.RequestContext, permission string, provider uuid.UUID) error {
	if !permitsProvider(rc, permission, provider) {
		return ErrProviderScope
	}
	return nil
}

type reviewAuthority struct {
	stage      string
	permission string
}

func permissionForStage(stage string) string {
	switch stage {
	case domain.StageMedical:
		return PermissionMedicalReview
	case domain.StageFinancial:
		return PermissionFinancialReview
	default:
		return ""
	}
}

// selectReviewAuthority is called immediately after the tenant-scoped discovery
// lock, before lifecycle or version checks can reveal anything about the row.
func selectReviewAuthority(rc identity.RequestContext, record ClaimRecord) (reviewAuthority, error) {
	if record.ProviderOrganizationID == uuid.Nil || record.PersonID == uuid.Nil {
		return reviewAuthority{}, ErrClaimNotFound
	}
	if stage, ok := domain.StageFor(record.Status); ok {
		permission := permissionForStage(stage)
		if !permitsProvider(rc, permission, record.ProviderOrganizationID) {
			return reviewAuthority{}, ErrClaimNotFound
		}
		return reviewAuthority{stage: stage, permission: permission}, nil
	}
	if record.Status == domain.StatusAutoAdjudicated {
		for _, stage := range []string{domain.StageMedical, domain.StageFinancial} {
			permission := permissionForStage(stage)
			if permitsProvider(rc, permission, record.ProviderOrganizationID) {
				return reviewAuthority{stage: stage, permission: permission}, nil
			}
		}
		return reviewAuthority{}, ErrClaimNotFound
	}
	// A non-review status can only be disclosed to a caller with a review
	// permission on this same provider, then the normal lifecycle error applies.
	if permitsProvider(rc, PermissionMedicalReview, record.ProviderOrganizationID) ||
		permitsProvider(rc, PermissionFinancialReview, record.ProviderOrganizationID) {
		return reviewAuthority{}, nil
	}
	return reviewAuthority{}, ErrClaimNotFound
}
