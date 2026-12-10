package authorizationhttp

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

func (h *Handler) recordAuthorizationReceipt(r *http.Request,
	view application.AuthorizationView, command string,
) {
	owner := view.ReceiptOwnership
	if owner.ResourceID == uuid.Nil || owner.ResourceID != view.Authorization.ID ||
		owner.RequestID == uuid.Nil || owner.RequestID != view.Authorization.RequestID ||
		owner.AuthorizationID != view.Authorization.ID || owner.PersonID == uuid.Nil {
		return
	}
	idempotency.RecordRequestAuthorizationAuthority(r.Context(), idempotency.RequestAuthorizationAuthority{
		Command: command, Kind: "AUTHORIZATION", ResourceID: view.Authorization.ID,
		SourceRequestID: owner.RequestID, AuthorizationID: owner.AuthorizationID,
		PersonID: owner.PersonID, ProviderKnown: true,
		ProviderOrganizationID: owner.ProviderOrganizationID,
	})
}

func (h *Handler) recordFulfilmentReceipt(r *http.Request,
	view application.FulfilmentView, command string,
) {
	owner := view.ReceiptOwnership
	if owner.ResourceID == uuid.Nil || owner.ResourceID != view.Fulfilment.ID ||
		owner.RequestID == uuid.Nil || owner.AuthorizationID == uuid.Nil ||
		owner.AuthorizationID != view.Fulfilment.AuthorizationID || owner.PersonID == uuid.Nil {
		return
	}
	idempotency.RecordRequestAuthorizationAuthority(r.Context(), idempotency.RequestAuthorizationAuthority{
		Command: command, Kind: "FULFILMENT", ResourceID: view.Fulfilment.ID,
		SourceRequestID: owner.RequestID, AuthorizationID: owner.AuthorizationID,
		FulfilmentID: view.Fulfilment.ID, VoucherID: view.RedeemedVoucherID,
		PersonID: owner.PersonID, ProviderKnown: true,
		ProviderOrganizationID: owner.ProviderOrganizationID,
	})
}
