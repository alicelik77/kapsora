package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/application"
)

// A legacy draft can already contain an authorization ID that the current create
// and patch commands would refuse. Submit must check that stored association before
// the pipeline can draw from it, including when a returned claim has prior usage.
func TestSubmitRejectsPersistedForeignAuthorizationBeforeLedgerEffects(t *testing.T) {
	f := newFixture(t)
	f.publishAdjudicationRule(t, "LINEAGE_FINANCIAL", `serviceCode == "PHYSIO_SESSION"`, actionFinancialReview)
	ownedAuthorization := f.authorizeSessions(t, "4")
	draft := f.newClaim(t, []application.NewLineInput{
		f.physioLine(1, "2", physioTwoContract),
	}, func(in *application.NewClaimInput) { in.AuthorizationID = &ownedAuthorization })
	submitted := submitClaim(t, f, draft)
	if got := f.consumedTotal(t, ownedAuthorization); got != "2" {
		t.Fatalf("initial consumption = %s, want 2", got)
	}
	returned, err := f.claims.Return(context.Background(), f.financialRC(), submitted.Claim.ID,
		application.ReasonInput{ReasonCode: "CORRECTION", ExpectedVersion: submitted.Claim.RowVersion})
	if err != nil {
		t.Fatalf("return claim: %v", err)
	}
	if got := f.consumedTotal(t, ownedAuthorization); got != "0" {
		t.Fatalf("returned claim usage = %s, want 0", got)
	}

	foreignAuthorization := f.authorizeSessions(t, "2")
	ctx, cancel := f.h.Ctx()
	defer cancel()
	var requestID uuid.UUID
	if err := f.h.Admin.QueryRow(ctx, `SELECT request_id FROM service.authorization WHERE tenant_id=$1 AND id=$2`,
		f.tenant, foreignAuthorization).Scan(&requestID); err != nil {
		t.Fatalf("read authorization request: %v", err)
	}
	foreignPerson := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person (tenant_id, id, first_name, last_name, normalized_name)
		VALUES ($1, $2, 'Foreign', 'Member', 'foreign member')`, f.tenant, foreignPerson)
	f.h.AdminExec(`UPDATE service.service_request SET person_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, requestID, foreignPerson)
	f.h.AdminExec(`UPDATE claim.claim SET authorization_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant, returned.Claim.ID, foreignAuthorization)

	var beforeVersion int64
	var beforeStatus string
	var beforeLedgerCount, beforeAllocationCount int
	if err := f.h.Admin.QueryRow(ctx, `SELECT row_version, status FROM claim.claim WHERE tenant_id=$1 AND id=$2`,
		f.tenant, returned.Claim.ID).Scan(&beforeVersion, &beforeStatus); err != nil {
		t.Fatalf("read malformed claim: %v", err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM benefit.entitlement_ledger
		WHERE tenant_id=$1 AND entitlement_account_id=$2`, f.tenant, f.physioAcct).Scan(&beforeLedgerCount); err != nil {
		t.Fatalf("count ledger movements: %v", err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM claim.claim_line_authorization_allocation
		WHERE tenant_id=$1 AND authorization_id IN ($2,$3)`, f.tenant,
		ownedAuthorization, foreignAuthorization).Scan(&beforeAllocationCount); err != nil {
		t.Fatalf("count allocations: %v", err)
	}

	if _, err := f.claims.Submit(context.Background(), f.providerRC(), returned.Claim.ID,
		beforeVersion, application.AccessRequest{}); err == nil {
		t.Fatal("submitted persisted claim with another person's authorization")
	}
	var afterVersion int64
	var afterStatus string
	var afterLedgerCount, afterAllocationCount int
	if err := f.h.Admin.QueryRow(ctx, `SELECT row_version, status FROM claim.claim WHERE tenant_id=$1 AND id=$2`,
		f.tenant, returned.Claim.ID).Scan(&afterVersion, &afterStatus); err != nil {
		t.Fatalf("reload malformed claim: %v", err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM benefit.entitlement_ledger
		WHERE tenant_id=$1 AND entitlement_account_id=$2`, f.tenant, f.physioAcct).Scan(&afterLedgerCount); err != nil {
		t.Fatalf("recount ledger movements: %v", err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM claim.claim_line_authorization_allocation
		WHERE tenant_id=$1 AND authorization_id IN ($2,$3)`, f.tenant,
		ownedAuthorization, foreignAuthorization).Scan(&afterAllocationCount); err != nil {
		t.Fatalf("recount allocations: %v", err)
	}
	if afterVersion != beforeVersion || afterStatus != beforeStatus ||
		afterLedgerCount != beforeLedgerCount || afterAllocationCount != beforeAllocationCount ||
		f.consumedTotal(t, ownedAuthorization) != "0" || f.consumedTotal(t, foreignAuthorization) != "0" {
		t.Fatalf("denied submit changed state: claim %s/%d -> %s/%d, ledger %d -> %d, allocations %d -> %d",
			beforeStatus, beforeVersion, afterStatus, afterVersion,
			beforeLedgerCount, afterLedgerCount, beforeAllocationCount, afterAllocationCount)
	}
	if _, err := f.claims.Cancel(context.Background(), f.providerRC(), returned.Claim.ID,
		application.ReasonInput{ReasonCode: "PROVIDER_WITHDREW", ExpectedVersion: beforeVersion}); err == nil {
		t.Fatal("cancelled persisted claim with another person's authorization")
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT row_version, status FROM claim.claim WHERE tenant_id=$1 AND id=$2`,
		f.tenant, returned.Claim.ID).Scan(&afterVersion, &afterStatus); err != nil {
		t.Fatalf("reload claim after denied cancel: %v", err)
	}
	if err := f.h.Admin.QueryRow(ctx, `SELECT count(*) FROM benefit.entitlement_ledger
		WHERE tenant_id=$1 AND entitlement_account_id=$2`, f.tenant, f.physioAcct).Scan(&afterLedgerCount); err != nil {
		t.Fatalf("recount ledger after denied cancel: %v", err)
	}
	if afterVersion != beforeVersion || afterStatus != beforeStatus || afterLedgerCount != beforeLedgerCount ||
		f.consumedTotal(t, foreignAuthorization) != "0" {
		t.Fatalf("denied cancel changed claim or foreign hold: status %s/%d -> %s/%d, ledger %d -> %d",
			beforeStatus, beforeVersion, afterStatus, afterVersion, beforeLedgerCount, afterLedgerCount)
	}
	f.ledgerConserved(t)
}
