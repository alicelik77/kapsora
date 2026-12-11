package api

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/authorization/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
	servicerequestapp "github.com/celikbros/kapsora/internal/servicerequest/application"
)

func requestReceiptPermission(command string) string {
	switch command {
	case "service_request.create":
		return servicerequestapp.PermissionCreate
	case "service_request.submit":
		return servicerequestapp.PermissionSubmit
	case "service_request.return", "service_request.reject", "service_request.approve", "service_request.partially_approve":
		return servicerequestapp.PermissionReview
	case "service_request.cancel":
		return servicerequestapp.PermissionCancel
	default:
		return ""
	}
}

func (d routerDeps) requestAuthorizationIdempotent(command string,
	sessions *identityhttp.Middleware,
) func(http.Handler) http.Handler {
	return idempotency.Middleware(d.pool, idempotency.Options{
		CommandCode: command, Scope: idempotencyScope, Logger: d.logger,
		BeforeStoredResponse: func(w http.ResponseWriter, r *http.Request,
			stored idempotency.StoredResult,
		) bool {
			if stored.Status < 200 || stored.Status >= 300 {
				return false
			}
			return d.requestReceiptGate(w, r, stored, command, sessions)
		},
	})
}

func (d routerDeps) requestReceiptGate(w http.ResponseWriter, r *http.Request,
	stored idempotency.StoredResult, command string, sessions *identityhttp.Middleware,
) bool {
	permission := requestReceiptPermission(command)
	deny := func() bool {
		if sessions != nil {
			sessions.Deny(w, r, identity.ErrPermissionDenied, permission)
		} else {
			identityhttp.WriteAuthError(w, r, identity.ErrPermissionDenied, d.logger)
		}
		return true
	}
	if permission == "" || d.requests == nil || stored.RequestAuthorization == nil ||
		stored.Clinical != nil || stored.Claim != nil {
		return deny()
	}
	meta := stored.RequestAuthorization
	var body struct {
		ID                     uuid.UUID  `json:"id"`
		PersonID               uuid.UUID  `json:"personId"`
		ProviderOrganizationID *uuid.UUID `json:"providerOrganizationId"`
	}
	if err := json.Unmarshal(stored.Body, &body); err != nil || body.ID == uuid.Nil ||
		body.PersonID == uuid.Nil || meta.Version != 1 || meta.Command != command ||
		meta.Kind != "REQUEST" || meta.ResourceID != body.ID ||
		meta.SourceRequestID != body.ID || meta.PersonID != body.PersonID ||
		(body.ProviderOrganizationID != nil && *body.ProviderOrganizationID == uuid.Nil) ||
		(meta.ProviderOrganizationID != nil && *meta.ProviderOrganizationID == uuid.Nil) ||
		!meta.ProviderKnown || !sameOptionalUUID(meta.ProviderOrganizationID, body.ProviderOrganizationID) ||
		meta.AuthorizationID != uuid.Nil || meta.FulfilmentID != uuid.Nil || meta.VoucherID != uuid.Nil {
		return deny()
	}
	if command != "service_request.create" && caseReceiptPathID(r, "requestId") != body.ID {
		return deny()
	}
	original, ok := identity.FromContext(r.Context())
	if !ok {
		return deny()
	}
	current, err := d.ident.currentExportContext(r.Context(), original)
	if err != nil {
		return deny()
	}
	if _, err := d.requests.StoredReceiptAccess(r.Context(), current, body.ID, permission,
		meta.PersonID, meta.ProviderOrganizationID); err != nil {
		return deny()
	}
	return false
}

func sameOptionalUUID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func authorizationReceiptPermission(command string) (kind, permission string) {
	switch command {
	case "authorization.create", "authorization.extend", "authorization.cancel":
		return "AUTHORIZATION", authorizationapp.PermissionManage
	case "fulfilment.create", "fulfilment.complete", "fulfilment.cancel":
		return "FULFILMENT", authorizationapp.PermissionRecord
	case "voucher.redeem":
		return "FULFILMENT", authorizationapp.PermissionRedeem
	default:
		return "", ""
	}
}

func (d routerDeps) authorizationIdempotent(command string,
	sessions *identityhttp.Middleware,
) func(http.Handler) http.Handler {
	return idempotency.Middleware(d.pool, idempotency.Options{
		CommandCode: command, Scope: idempotencyScope, Logger: d.logger,
		BeforeStoredResponse: func(w http.ResponseWriter, r *http.Request,
			stored idempotency.StoredResult,
		) bool {
			if stored.Status < 200 || stored.Status >= 300 {
				return false
			}
			return d.authorizationReceiptGate(w, r, stored, command, sessions)
		},
	})
}

func (d routerDeps) authorizationReceiptGate(w http.ResponseWriter, r *http.Request,
	stored idempotency.StoredResult, command string, sessions *identityhttp.Middleware,
) bool {
	kind, permission := authorizationReceiptPermission(command)
	deny := func() bool {
		if sessions != nil {
			sessions.Deny(w, r, identity.ErrPermissionDenied, permission)
		} else {
			identityhttp.WriteAuthError(w, r, identity.ErrPermissionDenied, d.logger)
		}
		return true
	}
	if permission == "" || d.authorizations == nil || stored.Clinical != nil || stored.Claim != nil {
		return deny()
	}
	var body struct {
		ID              uuid.UUID `json:"id"`
		RequestID       uuid.UUID `json:"requestId"`
		AuthorizationID uuid.UUID `json:"authorizationId"`
	}
	if err := json.Unmarshal(stored.Body, &body); err != nil || body.ID == uuid.Nil {
		return deny()
	}
	if kind == "AUTHORIZATION" {
		if body.RequestID == uuid.Nil || body.AuthorizationID != uuid.Nil ||
			(command != "authorization.create" && caseReceiptPathID(r, "authorizationId") != body.ID) {
			return deny()
		}
	} else if body.AuthorizationID == uuid.Nil || body.RequestID != uuid.Nil ||
		(command != "fulfilment.create" && command != "voucher.redeem" &&
			caseReceiptPathID(r, "fulfilmentId") != body.ID) {
		return deny()
	}
	meta := stored.RequestAuthorization
	if meta == nil && command == "voucher.redeem" {
		// Legacy redemption has no immutable fulfilment-to-voucher link in the
		// response. The captured voucher identity is required for this subtype.
		return deny()
	}
	if meta != nil {
		if meta.Version != 1 || meta.Command != command || meta.Kind != kind ||
			meta.ResourceID != body.ID || meta.SourceRequestID == uuid.Nil ||
			meta.PersonID == uuid.Nil || !meta.ProviderKnown ||
			(meta.ProviderOrganizationID != nil && *meta.ProviderOrganizationID == uuid.Nil) ||
			meta.AuthorizationID == uuid.Nil ||
			(kind == "AUTHORIZATION" && (meta.AuthorizationID != body.ID ||
				meta.FulfilmentID != uuid.Nil || meta.VoucherID != uuid.Nil ||
				meta.SourceRequestID != body.RequestID)) ||
			(kind == "FULFILMENT" && (meta.FulfilmentID != body.ID ||
				meta.AuthorizationID != body.AuthorizationID ||
				(command == "voucher.redeem") != (meta.VoucherID != uuid.Nil))) {
			return deny()
		}
	}
	original, ok := identity.FromContext(r.Context())
	if !ok {
		return deny()
	}
	current, err := d.ident.currentExportContext(r.Context(), original)
	if err != nil {
		return deny()
	}
	voucherID := uuid.Nil
	if meta != nil {
		voucherID = meta.VoucherID
	}
	owner, err := d.authorizations.StoredReceiptAccess(r.Context(), current, kind,
		body.ID, permission, voucherID)
	if err != nil || (kind == "AUTHORIZATION" && owner.RequestID != body.RequestID) ||
		(kind == "FULFILMENT" && owner.AuthorizationID != body.AuthorizationID) ||
		!domain.Contains(domain.AuthorizableRequestStatuses, owner.RequestStatus) {
		return deny()
	}
	if meta != nil && (owner.RequestID != meta.SourceRequestID ||
		owner.AuthorizationID != meta.AuthorizationID || owner.PersonID != meta.PersonID ||
		!sameOptionalUUID(owner.ProviderOrganizationID, meta.ProviderOrganizationID)) {
		return deny()
	}
	return false
}
