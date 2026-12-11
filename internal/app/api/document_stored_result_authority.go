package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	documentapp "github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

func (d routerDeps) documentIdempotent(command string, sessions *identityhttp.Middleware) func(http.Handler) http.Handler {
	return idempotency.Middleware(d.pool, idempotency.Options{
		CommandCode: command, Scope: idempotencyScope, Logger: d.logger,
		BeforeStoredResponse: func(w http.ResponseWriter, r *http.Request, stored idempotency.StoredResult) bool {
			if stored.Status < 200 || stored.Status >= 300 {
				return false
			}
			return d.documentReceiptGate(w, r, stored, command, sessions)
		},
	})
}

func documentReceiptPermission(command string, meta *idempotency.DocumentAuthority) string {
	switch command {
	case "document.upload_create", "document.upload_complete":
		return documentapp.PermissionUpload
	case "document.link_create":
		if meta != nil && meta.Branch == "booking_evidence" {
			return documentapp.PermissionBookingEvidenceLink
		}
		return documentapp.PermissionLink
	}
	return ""
}

func (d routerDeps) documentReceiptGate(w http.ResponseWriter, r *http.Request,
	stored idempotency.StoredResult, command string, sessions *identityhttp.Middleware,
) bool {
	permission := documentReceiptPermission(command, stored.Document)
	denyWith := func(err error) bool {
		if sessions != nil {
			sessions.Deny(w, r, err, permission)
		} else {
			identityhttp.WriteAuthError(w, r, err, d.logger)
		}
		return true
	}
	deny := func() bool { return denyWith(identity.ErrPermissionDenied) }
	if permission == "" || d.documents == nil || stored.Clinical != nil ||
		stored.Claim != nil || stored.RequestAuthorization != nil {
		return deny()
	}
	original, ok := identity.FromContext(r.Context())
	if !ok {
		return denyWith(identity.ErrUnauthenticated)
	}
	current, err := d.ident.currentExportContext(r.Context(), original)
	if err != nil {
		return denyWith(err)
	}
	member := current.App == identity.AppMember
	if !member && current.App != identity.AppProvider && current.App != identity.AppBackoffice ||
		!documentapp.OperationAllowed(current, permission) {
		return deny()
	}
	person, personOK := current.PersonScope()
	if member && !personOK {
		return deny()
	}
	type receiptLink struct {
		ID                 uuid.UUID `json:"id"`
		DocumentID         uuid.UUID `json:"documentId"`
		AggregateType      string    `json:"aggregateType"`
		AggregateID        uuid.UUID `json:"aggregateId"`
		DocumentTypeCode   string    `json:"documentTypeCode"`
		RequiredPermission *string   `json:"requiredPermission"`
	}
	type receiptDocument struct {
		ID                    uuid.UUID     `json:"id"`
		OwnerOrganizationID   *uuid.UUID    `json:"ownerOrganizationId"`
		DuplicateOfDocumentID *uuid.UUID    `json:"duplicateOfDocumentId"`
		Links                 []receiptLink `json:"links"`
	}
	var body struct {
		ID                    uuid.UUID       `json:"id"`
		DocumentID            uuid.UUID       `json:"documentId"`
		Document              receiptDocument `json:"document"`
		OwnerOrganizationID   *uuid.UUID      `json:"ownerOrganizationId"`
		DuplicateOfDocumentID *uuid.UUID      `json:"duplicateOfDocumentId"`
		Links                 []receiptLink   `json:"links"`
		AggregateType         string          `json:"aggregateType"`
		AggregateID           uuid.UUID       `json:"aggregateId"`
		DocumentTypeCode      string          `json:"documentTypeCode"`
		RequiredPermission    *string         `json:"requiredPermission"`
	}
	if err := json.Unmarshal(stored.Body, &body); err != nil {
		return deny()
	}
	meta := stored.Document
	if member && (meta == nil || meta.Version != 2 || !meta.OwnerPersonKnown ||
		meta.OwnerPersonID == nil || *meta.OwnerPersonID != person ||
		meta.OwnerOrganizationID != nil) {
		return deny()
	}
	var documentID uuid.UUID
	switch command {
	case "document.upload_create":
		if stored.Status != http.StatusCreated || body.Document.ID == uuid.Nil {
			return deny()
		}
		documentID = body.Document.ID
		if member && (body.Document.OwnerOrganizationID != nil || body.Document.DuplicateOfDocumentID != nil) {
			return deny()
		}
	case "document.upload_complete":
		if stored.Status != http.StatusOK || body.ID == uuid.Nil ||
			body.ID != documentReceiptPathID(r, "documentId") {
			return deny()
		}
		documentID = body.ID
		if member && (body.OwnerOrganizationID != nil || body.DuplicateOfDocumentID != nil) {
			return deny()
		}
	case "document.link_create":
		if stored.Status != http.StatusCreated || meta == nil || body.ID == uuid.Nil ||
			body.DocumentID == uuid.Nil || body.DocumentID != documentReceiptPathID(r, "documentId") ||
			body.AggregateID == uuid.Nil || meta.Branch != "general" && meta.Branch != "booking_evidence" ||
			meta.LinkID != body.ID || meta.AggregateType != body.AggregateType ||
			meta.AggregateID != body.AggregateID || meta.DocumentTypeCode != body.DocumentTypeCode ||
			meta.RequiredPermission != stringValue(body.RequiredPermission) {
			return deny()
		}
		if meta.Branch == "booking_evidence" &&
			(body.AggregateType != "BOOKING" || body.DocumentTypeCode != "NO_SHOW_EVIDENCE" ||
				meta.RequiredPermission != "") {
			return deny()
		}
		if member && (meta.Branch != "general" || body.AggregateType != "SERVICE_REQUEST" ||
			body.DocumentTypeCode != "RECEIPT" || body.RequiredPermission != nil) {
			return deny()
		}
		documentID = body.DocumentID
	default:
		return deny()
	}
	if meta != nil && (meta.Version != 1 && !member || meta.Version != 2 && member || meta.Command != command ||
		meta.DocumentID != documentID || !meta.OwnerKnown ||
		(meta.OwnerOrganizationID != nil && *meta.OwnerOrganizationID == uuid.Nil) ||
		(command != "document.link_create" &&
			(meta.Branch != "" || meta.LinkID != uuid.Nil || meta.AggregateType != "" ||
				meta.AggregateID != uuid.Nil || meta.DocumentTypeCode != "" || meta.RequiredPermission != ""))) {
		return deny()
	}
	if member && (!meta.OwnerPersonKnown || meta.OwnerPersonID == nil ||
		*meta.OwnerPersonID != person) {
		return deny()
	}
	if meta == nil && command == "document.link_create" {
		return deny()
	}
	object, err := d.documents.StoredReceiptObject(r.Context(), current, documentID, permission)
	if err != nil {
		return deny()
	}
	if command == "document.upload_create" && !sameOptionalUUID(object.OwnerOrganizationID, body.Document.OwnerOrganizationID) ||
		command == "document.upload_complete" && !sameOptionalUUID(object.OwnerOrganizationID, body.OwnerOrganizationID) ||
		meta != nil && !sameOptionalUUID(object.OwnerOrganizationID, meta.OwnerOrganizationID) {
		return deny()
	}
	if member {
		if object.OwnerPersonID == nil || *object.OwnerPersonID != person ||
			object.OwnerOrganizationID != nil {
			return deny()
		}
		if command == "document.link_create" {
			if err := d.documents.StoredMemberRequest(r.Context(), current, meta.AggregateID, permission); err != nil {
				return deny()
			}
		}
		if !d.memberReceiptProjectionSafe(r, stored.Body, current, permission, documentID) {
			return deny()
		}
	}
	if command == "document.link_create" && meta.Branch == "booking_evidence" {
		provider, err := d.documents.StoredBookingEvidenceProvider(r.Context(), current, meta.AggregateID)
		if err != nil || object.OwnerOrganizationID == nil || provider != *object.OwnerOrganizationID {
			return deny()
		}
	}
	if command == "document.link_create" && meta.AggregateType == "MEDICAL_REPORT" {
		if meta.Branch != "general" || d.documents.StoredReportAttachment(r.Context(), current, meta.AggregateID) != nil {
			return deny()
		}
	}
	if command == "document.link_create" && meta.AggregateType == "INVOICE" {
		if meta.Branch != "general" || d.documents.StoredInvoiceAttachment(r.Context(), current, meta.AggregateID) != nil {
			return deny()
		}
	}
	if command == "document.upload_create" || command == "document.upload_complete" {
		access, ok := documentReceiptAccess(r)
		if !ok || d.documents.StoredInvoiceDisclosure(r.Context(), current, documentID) != nil ||
			d.documents.StoredReportDisclosure(r.Context(), current, documentID, access) != nil {
			return deny()
		}
	}
	return false
}

func documentReceiptAccess(r *http.Request) (documentapp.DocumentAccess, bool) {
	req := documentapp.DocumentAccess{
		PurposeCode: strings.TrimSpace(r.Header.Get("X-Access-Purpose")),
		ReasonText:  strings.TrimSpace(r.Header.Get("X-Access-Reason")),
	}
	if decoded, err := url.QueryUnescape(req.ReasonText); err == nil {
		req.ReasonText = strings.TrimSpace(decoded)
	}
	switch projection := strings.TrimSpace(r.Header.Get("X-Access-Projection")); {
	case projection == "":
	case strings.EqualFold(projection, "FINANCIAL"):
		req.FinancialOnly = true
	default:
		return documentapp.DocumentAccess{}, false
	}
	return req, true
}

// The saved bytes are replayed verbatim. Inspect every nested document/link field,
// including unexpected wrappers, before allowing that immutable response out again.
func (d routerDeps) memberReceiptProjectionSafe(r *http.Request, body []byte,
	rc identity.RequestContext, permission string, documentID uuid.UUID,
) bool {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return false
	}
	var inspect func(any) bool
	inspect = func(v any) bool {
		switch current := v.(type) {
		case map[string]any:
			for key, child := range current {
				if (key == "duplicateOfDocumentId" || key == "ownerOrganizationId") && child != nil {
					return false
				}
				if key == "links" {
					links, ok := child.([]any)
					if !ok {
						return false
					}
					for _, item := range links {
						link, ok := item.(map[string]any)
						if !ok || link["documentId"] != documentID.String() ||
							link["aggregateType"] != "SERVICE_REQUEST" ||
							link["documentTypeCode"] != "RECEIPT" ||
							link["requiredPermission"] != nil {
							return false
						}
						if _, err := uuid.Parse(stringField(link["id"])); err != nil {
							return false
						}
						requestID, err := uuid.Parse(stringField(link["aggregateId"]))
						if err != nil || d.documents.StoredMemberRequest(r.Context(), rc, requestID, permission) != nil {
							return false
						}
					}
					continue
				}
				if !inspect(child) {
					return false
				}
			}
		case []any:
			for _, child := range current {
				if !inspect(child) {
					return false
				}
			}
		}
		return true
	}
	return inspect(value)
}

func stringField(value any) string {
	text, _ := value.(string)
	return text
}

func documentReceiptPathID(r *http.Request, key string) uuid.UUID {
	id, err := uuid.Parse(chi.URLParam(r, key))
	if err != nil {
		return uuid.Nil
	}
	return id
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
