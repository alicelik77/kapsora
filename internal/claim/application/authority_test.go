package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

type reviewPolicyStub struct{ roles []string }

func (p reviewPolicyStub) Resolve(context.Context, identity.RequestContext, PolicyLookup) (PolicyAnswer, error) {
	return PolicyAnswer{Found: true, RequiredRoleCodes: p.roles}, nil
}

func TestClaimReviewAuthorityAutoAndPolicyStayOnSameProviderAndStage(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	rc := identity.RequestContext{
		Permissions: map[string]struct{}{PermissionMedicalReview: {}, PermissionFinancialReview: {}},
		PermissionScopes: map[string][]identity.Scope{
			PermissionMedicalReview: {org(a)}, PermissionFinancialReview: {org(b)},
		},
	}
	autoA := ClaimRecord{PersonID: uuid.New(), ProviderOrganizationID: a, Status: domain.StatusAutoAdjudicated}
	autoB := ClaimRecord{PersonID: uuid.New(), ProviderOrganizationID: b, Status: domain.StatusAutoAdjudicated}
	selected, err := selectReviewAuthority(rc, autoA)
	if err != nil || selected.stage != domain.StageMedical {
		t.Fatalf("AUTO A selected %+v: %v", selected, err)
	}
	selected, err = selectReviewAuthority(rc, autoB)
	if err != nil || selected.stage != domain.StageFinancial {
		t.Fatalf("AUTO B borrowed medical A: %+v, %v", selected, err)
	}
	rc.PermissionScopes[PermissionMedicalReview] = []identity.Scope{org(b)}
	selected, err = selectReviewAuthority(rc, autoB)
	if err != nil || selected.stage != domain.StageMedical {
		t.Fatalf("AUTO B both grants priority %+v: %v", selected, err)
	}
	service := &Service{policies: reviewPolicyStub{roles: []string{"FINANCIAL_REVIEWER"}}}
	selected, err = service.checkApprovalPolicy(context.Background(), rc, autoB, zero(), selected)
	if err != nil || selected.stage != domain.StageFinancial {
		t.Fatalf("AUTO policy did not select financial: %+v, %v", selected, err)
	}
	service.policies = reviewPolicyStub{roles: []string{"UNKNOWN_REVIEWER"}}
	if _, err := service.checkApprovalPolicy(context.Background(), rc, autoB, zero(), selected); !errors.Is(err, ErrApprovalNotPermitted) {
		t.Fatalf("unknown role granted approval: %v", err)
	}
	pending := autoB
	pending.Status = domain.StatusPendingMedical
	rc.PermissionScopes[PermissionMedicalReview] = []identity.Scope{org(a)}
	if _, err := selectReviewAuthority(rc, pending); !errors.Is(err, ErrClaimNotFound) {
		t.Fatalf("pending medical B borrowed financial B: %v", err)
	}
	rc.PermissionScopes[PermissionMedicalReview] = []identity.Scope{org(b)}
	selected, err = selectReviewAuthority(rc, pending)
	if err != nil {
		t.Fatal(err)
	}
	service.policies = reviewPolicyStub{roles: []string{"FINANCIAL_REVIEWER"}}
	if _, err := service.checkApprovalPolicy(context.Background(), rc, pending, zero(), selected); !errors.Is(err, ErrApprovalNotPermitted) {
		t.Fatalf("pending medical borrowed financial policy role: %v", err)
	}
}

func TestClaimPermissionScopeUsesOnlyNamedGrantProvenance(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	org := func(id uuid.UUID) identity.Scope {
		return identity.Scope{Type: ScopeOrganization, ID: uuid.NullUUID{UUID: id, Valid: true}}
	}
	rc := identity.RequestContext{
		Permissions: map[string]struct{}{PermissionRead: {}, PermissionCreate: {}},
		Scopes:      []identity.Scope{org(b)},
		PermissionScopes: map[string][]identity.Scope{
			PermissionRead:   {org(a), {Type: "TENANT", ID: uuid.NullUUID{UUID: b, Valid: true}}},
			PermissionCreate: {org(b)},
		},
	}
	if !permitsProvider(rc, PermissionRead, a) || permitsProvider(rc, PermissionRead, b) {
		t.Fatal("unrelated or malformed grant widened claim.read")
	}
	if !permitsProvider(rc, PermissionCreate, b) || permitsProvider(rc, PermissionCreate, a) {
		t.Fatal("claim.create did not retain its own provider")
	}
	rc.PermissionScopes[PermissionRead] = []identity.Scope{{Type: "TENANT"}, org(a)}
	if !permitsProvider(rc, PermissionRead, b) {
		t.Fatal("valid tenant read did not cover provider B")
	}
	delete(rc.PermissionScopes, PermissionRead)
	if permitsProvider(rc, PermissionRead, a) || permitsProvider(rc, PermissionRead, b) {
		t.Fatal("missing provenance inherited flattened scope")
	}
	rc.PermissionScopes[PermissionRead] = []identity.Scope{{Type: identity.ScopePerson, ID: uuid.NullUUID{UUID: a, Valid: true}}}
	if permitsProvider(rc, PermissionRead, a) {
		t.Fatal("person grant became provider access")
	}
}
