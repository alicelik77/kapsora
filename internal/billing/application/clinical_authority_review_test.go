package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/application"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestMixedPersonInvoiceDescriptionsFollowInvoiceProviderClinicalGrant(t *testing.T) {
	f := newFixture(t)
	firstText, secondText := "PERSON_A_CLINICAL_DESCRIPTION", "PERSON_B_CLINICAL_DESCRIPTION"
	first := f.claimFor(t, f.provider, "CLM-20260301-CLINA001", "APPROVED", "300", &firstText)
	second := f.claimFor(t, f.provider, "CLM-20260301-CLINB001", "APPROVED", "450", &secondText)
	// Move the second real claim to a second enrolled person. Both claims retain
	// the same invoice provider, so a PERSON grant for the first cannot license
	// the second allocation's description.
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var secondPerson, membership, enrollment uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO party.person
		(tenant_id, first_name, last_name, normalized_name)
		VALUES ($1, 'Bora', 'Kaya', 'bora kaya') RETURNING id`, f.tenant).Scan(&secondPerson); err != nil {
		t.Fatalf("second person: %v", err)
	}
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO party.sponsor_membership
		(tenant_id, person_id, sponsor_tenant_organization_id, membership_type, status, valid_period)
		VALUES ($1, $2, $3, 'MEMBER', 'ACTIVE', daterange('2026-01-01', NULL, '[)')) RETURNING id`,
		f.tenant, secondPerson, f.sponsor).Scan(&membership); err != nil {
		t.Fatalf("second membership: %v", err)
	}
	if err := f.h.Admin.QueryRow(ctx, `INSERT INTO benefit.enrollment
		(tenant_id, sponsor_membership_id, plan_id, status, valid_period)
		SELECT $1, $2, plan_id, 'ACTIVE', daterange('2026-01-01', NULL, '[)')
		FROM benefit.enrollment WHERE tenant_id = $1 AND id = $3 RETURNING id`,
		f.tenant, membership, f.enrollment).Scan(&enrollment); err != nil {
		t.Fatalf("second enrollment: %v", err)
	}
	f.h.AdminExec(`UPDATE claim.claim SET person_id = $3, enrollment_id = $4
		WHERE tenant_id = $1 AND id = $2`, f.tenant, second, secondPerson, enrollment)

	view := f.createInvoice(t, f.financialRC(), "CLINMIX", "750")
	view, err := f.invoices.PutAllocations(context.Background(), f.financialRC(), view.Invoice.ID,
		[]application.AllocationInput{{ClaimID: first, AllocatedAmount: "300"}, {ClaimID: second, AllocatedAmount: "450"}},
		view.Invoice.RowVersion)
	if err != nil {
		t.Fatalf("mixed-person allocations: %v", err)
	}
	check := func(name string, scopes []identity.Scope, person *uuid.UUID, clinical bool) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			rc := f.clinicalRC()
			rc.PermissionScopes[healthapp.PermissionClinicalRead] = scopes
			if person != nil {
				rc.PersonID = uuid.NullUUID{UUID: *person, Valid: true}
				rc.NonPersonPermissions = map[string]struct{}{application.PermissionRead: {}}
			}
			got, err := f.invoices.GetInvoice(context.Background(), rc, view.Invoice.ID)
			if err != nil {
				t.Fatalf("invoice detail: %v", err)
			}
			want := application.ProjectionFinancial
			if clinical {
				want = application.ProjectionClinical
			}
			if got.Projection != want || len(got.Allocations) != 2 {
				t.Fatalf("projection/allocations = %s/%d, want %s/2", got.Projection, len(got.Allocations), want)
			}
			seen := map[string]bool{}
			for _, allocation := range got.Allocations {
				if (allocation.ClaimDescription != nil) != clinical {
					t.Fatalf("allocation description visibility = %v, want %t", allocation.ClaimDescription, clinical)
				}
				if allocation.ClaimDescription != nil {
					seen[*allocation.ClaimDescription] = true
				}
				if allocation.AllocatedAmount == "" || allocation.ClaimReference == "" {
					t.Fatal("financial allocation fields disappeared")
				}
			}
			if clinical && (!seen[firstText] || !seen[secondText]) {
				t.Fatalf("clinical descriptions = %v", seen)
			}
		})
	}
	org := func(id uuid.UUID) []identity.Scope {
		return []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: id, Valid: true}}}
	}
	check("same provider", org(f.provider), nil, true)
	check("other provider", org(f.other), nil, false)
	check("tenant", []identity.Scope{{Type: "TENANT"}}, nil, true)
	check("missing provenance", nil, nil, false)
	check("malformed provenance", []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}}}, nil, false)
	check("person bound to one allocation", []identity.Scope{{Type: "PERSON", ID: uuid.NullUUID{UUID: f.person, Valid: true}}}, &f.person, false)
}
