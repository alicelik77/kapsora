package documenthttp

import (
	"errors"
	"net/http"
	"time"

	kapsorav1 "github.com/celikbros/kapsora/api/generated/kapsorav1"
	"github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity"
)

// LinkDocument implements linkDocument.
func (h *Handler) LinkDocument(w http.ResponseWriter, r *http.Request) {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.require(w, r, PermissionLink)
		return
	}
	id, ok := h.pathUUID(w, r, "documentId", application.ErrObjectNotFound)
	if !ok {
		return
	}
	var body kapsorav1.CreateDocumentLink
	if !decodeJSON(w, r, &body) {
		return
	}
	in := application.NewLinkInput{
		AggregateType: body.AggregateType, AggregateID: body.AggregateId,
		DocumentTypeCode: body.DocumentTypeCode,
	}
	if body.Purpose != nil {
		in.Purpose = *body.Purpose
	}
	if body.RequiredPermission != nil {
		in.RequiredPermission = *body.RequiredPermission
	}
	general := application.OperationAllowed(rc, PermissionLink)
	bookingAlternative :=
		in.AggregateType == "BOOKING" && in.DocumentTypeCode == "NO_SHOW_EVIDENCE" &&
			in.RequiredPermission == "" &&
			application.OperationAllowed(rc, application.PermissionBookingEvidenceLink)
	if !general && !bookingAlternative {
		h.deny.Deny(w, r, identity.ErrPermissionDenied, PermissionLink)
		return
	}

	var link application.LinkRecord
	var err error
	if !general {
		link, err = h.svc.LinkBookingEvidence(r.Context(), rc, id, in)
	} else {
		link, err = h.svc.LinkDocument(r.Context(), rc, id, in)
		if errors.Is(err, application.ErrObjectNotFound) && bookingAlternative {
			// The general grant may cover a different organization. A failed
			// object lookup has no mutation, so the narrow source predicate can
			// independently authorize this exact evidence pair.
			link, err = h.svc.LinkBookingEvidence(r.Context(), rc, id, in)
		}
	}
	if errors.Is(err, identity.ErrPermissionDenied) {
		h.deny.Deny(w, r, err, application.PermissionBookingEvidenceLink)
		return
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, linkView(link))
}

// UnlinkDocument implements unlinkDocument.
func (h *Handler) UnlinkDocument(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionLink)
	if !ok {
		return
	}
	documentID, ok := h.pathUUID(w, r, "documentId", application.ErrObjectNotFound)
	if !ok {
		return
	}
	linkID, ok := h.pathUUID(w, r, "linkId", application.ErrLinkNotFound)
	if !ok {
		return
	}
	if err := h.svc.UnlinkDocument(r.Context(), rc, documentID, linkID); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func linkView(link application.LinkRecord) kapsorav1.DocumentLink {
	return kapsorav1.DocumentLink{
		Id: link.ID, DocumentId: link.ObjectID,
		AggregateType: link.AggregateType, AggregateId: link.AggregateID,
		DocumentTypeCode: link.DocumentTypeCode, Purpose: link.Purpose,
		RequiredPermission: link.RequiredPermission, CreatedBy: link.CreatedBy,
		CreatedAt: link.CreatedAt.UTC(),
	}
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	moment := t.UTC()
	return &moment
}
