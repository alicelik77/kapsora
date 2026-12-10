package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestClaimCurrentAndHistoricalClinicalFieldsFollowOwnProviderGrant(t *testing.T) {
	f := newFixture(t)
	f.publishAdjudicationRule(t, "CONSULT_CLINICAL_SCOPE", `serviceCode == "CONSULT"`, actionMedicalReview)
	submitted := submitClaim(t, f, f.newClaim(t, []application.NewLineInput{f.consultLine(1)}, nil))
	reason := "CLINICAL_SCOPE_REASON"
	decided, err := f.claims.DecideLines(context.Background(), f.medicalRC(), submitted.Claim.ID,
		application.DecideInput{Decisions: []application.DecisionInput{{
			LineNo: 1, Decision: domain.DecisionApproved, ApprovedQuantity: "1",
			ApprovedAmount: consultPrice, PayerAmount: consultPayer, MemberAmount: consultMember,
			ReasonCode: "MEDICALLY_NECESSARY", ReasonText: &reason,
		}}, ExpectedVersion: submitted.Claim.RowVersion}, application.AccessRequest{})
	if err != nil {
		t.Fatalf("medical decision: %v", err)
	}
	returned, err := f.claims.Return(context.Background(), f.medicalRC(), decided.Claim.ID,
		application.ReasonInput{ReasonCode: "DOCUMENT_MISSING", ExpectedVersion: decided.Claim.RowVersion})
	if err != nil || returned.Claim.CurrentVersionNo != 2 {
		t.Fatalf("historical version setup: %v, version %d", err, returned.Claim.CurrentVersionNo)
	}

	check := func(name string, scopes []identity.Scope, clinical bool) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			rc := f.medicalRC()
			rc.PermissionScopes[application.PermissionClinicalRead] = scopes
			current, err := f.claims.GetClaim(context.Background(), rc, returned.Claim.ID, application.AccessRequest{})
			if err != nil {
				t.Fatalf("current claim: %v", err)
			}
			old, err := f.claims.GetVersion(context.Background(), rc, returned.Claim.ID, 1, application.AccessRequest{})
			if err != nil {
				t.Fatalf("historical claim: %v", err)
			}
			want := application.ProjectionFinancial
			if clinical {
				want = application.ProjectionClinical
			}
			if current.Projection != want || old.Projection != want {
				t.Fatalf("current/historical projection = %s/%s, want %s", current.Projection, old.Projection, want)
			}
			currentLine := lineByNo(t, current, 1)
			oldLine := versionLine(t, old, 1)
			if (currentLine.Line.Description != nil) != clinical || (oldLine.Line.Description != nil) != clinical ||
				(oldLine.Decision != nil && oldLine.Decision.ReasonText != nil) != clinical {
				t.Fatalf("clinical fields current/old = %v/%v; old reason = %+v", currentLine.Line.Description, oldLine.Line.Description, oldLine.Decision)
			}
			if currentLine.Line.LineAmount == "" || oldLine.Line.LineAmount == "" {
				t.Fatal("financial projection lost amounts")
			}
		})
	}
	org := func(id uuid.UUID) []identity.Scope {
		return []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: id, Valid: true}}}
	}
	check("same provider", org(f.provider), true)
	check("other provider", org(f.otherOrg), false)
	check("tenant", []identity.Scope{{Type: "TENANT"}}, true)
	check("missing provenance", nil, false)
	check("malformed tenant", []identity.Scope{{Type: "TENANT", ID: uuid.NullUUID{UUID: uuid.New(), Valid: true}}}, false)
}

func TestClaimFinancialRoundTripWithUnrelatedClinicalGrantPreservesLinks(t *testing.T) {
	f, _, report := sourceFixture(t)
	line := f.physioLine(1, "1", "250")
	line.MedicalReportID = &report
	draft := f.newClaim(t, []application.NewLineInput{line}, nil)
	rc := f.providerRC()
	rc.Permissions[application.PermissionClinicalRead] = struct{}{}
	rc.PermissionScopes[application.PermissionClinicalRead] = []identity.Scope{{Type: "ORGANIZATION", ID: uuid.NullUUID{UUID: f.otherOrg, Valid: true}}}
	// The base claim grant reaches provider A while this separate clinical
	// grant reaches only B. The A response is financial despite rc.Has=true.
	before, err := f.claims.GetClaim(context.Background(), rc, draft.Claim.ID, application.AccessRequest{})
	if err != nil || before.Projection != application.ProjectionFinancial || before.Lines[0].Line.Description != nil {
		t.Fatalf("financial draft: %v, projection %s", err, before.Projection)
	}
	roundTrip := f.physioLine(1, "1", "250")
	roundTrip.Description, roundTrip.DiagnosisID, roundTrip.MedicalReportID = nil, nil, nil
	updated, err := f.claims.PutLines(context.Background(), rc, draft.Claim.ID,
		[]application.NewLineInput{roundTrip}, draft.Claim.RowVersion)
	if err != nil || updated.Projection != application.ProjectionFinancial {
		t.Fatalf("financial round trip: %v, projection %s", err, updated.Projection)
	}
	stored, err := f.claims.GetClaim(context.Background(), f.medicalRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil {
		t.Fatal(err)
	}
	got := lineByNo(t, stored, 1).Line
	if got.Description == nil || *got.Description != *line.Description ||
		got.DiagnosisID == nil || *got.DiagnosisID != f.diagnosisID ||
		got.MedicalReportID == nil || *got.MedicalReportID != report {
		t.Fatalf("financial edit erased protected fields: %+v", got)
	}
	changedService := roundTrip
	changedService.ServiceDefinitionID = f.consult
	changedService.UnitType = "COUNT"
	if _, err := f.claims.PutLines(context.Background(), rc, draft.Claim.ID,
		[]application.NewLineInput{changedService}, updated.Claim.RowVersion); err == nil {
		t.Fatal("changing clinically linked service was accepted")
	}
	after, err := f.claims.GetClaim(context.Background(), f.medicalRC(), draft.Claim.ID, application.AccessRequest{})
	if err != nil || after.Claim.RowVersion != updated.Claim.RowVersion || lineByNo(t, after, 1).Line.ServiceDefinitionID != f.physio {
		t.Fatalf("denied service change mutated claim: %v, version %d", err, after.Claim.RowVersion)
	}
}
