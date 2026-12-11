package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

func recordClaimResult(ctx context.Context, command string, view ClaimView, sourceCaseID uuid.UUID) {
	idempotency.RecordClaimAuthority(ctx, idempotency.ClaimAuthority{
		Command: command, ClaimID: view.Claim.ID, PersonID: view.Claim.PersonID,
		ProviderOrganizationID: view.Claim.ProviderOrganizationID, SourceCaseID: sourceCaseID,
	})
}

func recordReviewResult(ctx context.Context, command string, view ClaimView, originalStatus string, selected reviewAuthority) {
	idempotency.RecordClaimAuthority(ctx, idempotency.ClaimAuthority{
		Command: command, ClaimID: view.Claim.ID, PersonID: view.Claim.PersonID,
		ProviderOrganizationID: view.Claim.ProviderOrganizationID,
		OriginalStatus:         originalStatus, ReviewStage: selected.stage, Permission: selected.permission,
	})
}
