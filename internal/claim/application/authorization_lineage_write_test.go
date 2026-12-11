package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/application"
)

func TestCreateAndPatchRefuseForeignAuthorization(t *testing.T) {
	f := newFixture(t)
	authorizationID := f.authorizeSessions(t, "2")
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var requestID uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT request_id FROM service.authorization
		WHERE tenant_id=$1 AND id=$2`, f.tenant, authorizationID).Scan(&requestID); err != nil {
		t.Fatal(err)
	}
	foreignPerson := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person (tenant_id,id,first_name,last_name,normalized_name)
		VALUES ($1,$2,'Foreign','Member','foreign member')`, f.tenant, foreignPerson)
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, requestID, foreignPerson)

	var beforeCount int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM claim.claim WHERE tenant_id=$1`, f.tenant).Scan(&beforeCount); err != nil {
		t.Fatal(err)
	}
	_, err := f.claims.CreateClaim(context.Background(), f.providerRC(), application.NewClaimInput{
		PersonID: f.person, ProgramID: f.program, EnrollmentID: f.enrollment,
		ProviderOrganizationID: f.provider, CaseID: &f.caseID,
		AuthorizationID: &authorizationID, ServiceDateFrom: serviceDay, ServiceDateTo: serviceDay,
		Lines: []application.NewLineInput{f.physioLine(1, "1", physioTwoContract)},
	}, application.AccessRequest{})
	if err == nil {
		t.Fatal("created a claim with another person's authorization")
	}
	var afterCount int
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM claim.claim WHERE tenant_id=$1`, f.tenant).Scan(&afterCount); err != nil {
		t.Fatal(err)
	}
	if afterCount != beforeCount {
		t.Fatalf("foreign create changed claim count: %d -> %d", beforeCount, afterCount)
	}

	draft := f.newClaim(t, []application.NewLineInput{f.physioLine(1, "1", physioTwoContract)}, nil)
	_, err = f.claims.PatchDraft(context.Background(), f.providerRC(), draft.Claim.ID, application.DraftInput{
		ServiceDateFrom: serviceDay, ServiceDateTo: serviceDay,
		CaseID: &f.caseID, AuthorizationID: &authorizationID,
		ExpectedVersion: draft.Claim.RowVersion,
	})
	if err == nil {
		t.Fatal("patched a draft with another person's authorization")
	}
	var storedAuthorization uuid.NullUUID
	var storedVersion int64
	if err := f.h.Admin.QueryRow(ctx, `SELECT authorization_id,row_version FROM claim.claim
		WHERE tenant_id=$1 AND id=$2`, f.tenant, draft.Claim.ID).Scan(&storedAuthorization, &storedVersion); err != nil {
		t.Fatal(err)
	}
	if storedAuthorization.Valid || storedVersion != draft.Claim.RowVersion {
		t.Fatalf("foreign patch changed draft: authorization=%v version=%d, want nil/%d",
			storedAuthorization, storedVersion, draft.Claim.RowVersion)
	}

	// A request without an assigned provider is intentionally usable by this
	// provider when the member and enrollment still match.
	unassigned := f.authorizeSessions(t, "2")
	if err := f.h.Admin.QueryRow(ctx, `SELECT request_id FROM service.authorization
		WHERE tenant_id=$1 AND id=$2`, f.tenant, unassigned).Scan(&requestID); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`UPDATE service.service_request SET provider_tenant_organization_id=NULL
		WHERE tenant_id=$1 AND id=$2`, f.tenant, requestID)
	f.newClaim(t, []application.NewLineInput{f.physioLine(1, "1", physioTwoContract)},
		func(in *application.NewClaimInput) { in.AuthorizationID = &unassigned })
}
