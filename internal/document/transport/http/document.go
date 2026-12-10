package documenthttp

import (
	"encoding/hex"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"

	kapsorav1 "github.com/celikbros/kapsora/api/generated/kapsorav1"
	"github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/document/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// ListDocuments implements listDocuments.
func (h *Handler) ListDocuments(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionRead)
	if !ok {
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	var fields []domain.FieldError
	filter := application.Filter{
		Cursor: r.URL.Query().Get("cursor"), Limit: queryLimit(r),
		ScanStatus:     r.URL.Query().Get("scanStatus"),
		Classification: r.URL.Query().Get("classification"),
		AggregateType:  r.URL.Query().Get("aggregateType"),
		AggregateID:    queryUUID(r, "aggregateId", &fields),
	}
	if len(fields) > 0 {
		writeValidation(w, r, fields)
		return
	}
	page, err := h.svc.ListDocumentsWithAccess(r.Context(), rc, filter, access)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := kapsorav1.DocumentPage{Items: make([]kapsorav1.Document, 0, len(page.Items))}
	for _, doc := range page.Items {
		out.Items = append(out.Items, documentView(doc))
	}
	if page.NextCursor != "" {
		cursor := page.NextCursor
		out.NextCursor = &cursor
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateUpload implements createUpload.
func (h *Handler) CreateUpload(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionUpload)
	if !ok {
		return
	}
	var body kapsorav1.CreateUpload
	if !decodeJSON(w, r, &body) {
		return
	}
	in := application.NewUploadInput{
		OriginalFilename: body.OriginalFilename, ContentType: body.ContentType,
		ByteSize: body.ByteSize, Classification: domain.ClassInternal,
		OwnerOrganizationID: body.OwnerOrganizationId,
	}
	if body.Classification != nil {
		in.Classification = string(*body.Classification)
	}
	if body.Sha256 != nil {
		in.SHA256 = *body.Sha256
	}

	reservation, err := h.svc.CreateUpload(r.Context(), rc, in)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	idempotency.RecordDocumentAuthority(r.Context(), idempotency.DocumentAuthority{
		Command: "document.upload_create", DocumentID: reservation.Document.Object.ID,
		OwnerKnown: true, OwnerOrganizationID: reservation.Document.Object.OwnerOrganizationID,
		OwnerPersonKnown: rc.App == identity.AppMember,
		OwnerPersonID:    memberReceiptPerson(rc, reservation.Document.Object.OwnerPersonID),
	})
	out := kapsorav1.DocumentUpload{Document: documentView(reservation.Document)}
	if reservation.Upload != nil {
		out.Upload = &kapsorav1.PresignedUpload{
			Url: reservation.Upload.URL, Method: kapsorav1.PresignedUploadMethod(reservation.Upload.Method),
			ExpiresAt: reservation.Upload.ExpiresAt.UTC(), Headers: reservation.Upload.Headers,
		}
	}
	writeJSON(w, http.StatusCreated, out)
}

// CompleteUpload implements completeUpload.
func (h *Handler) CompleteUpload(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionUpload)
	if !ok {
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	id, ok := h.pathUUID(w, r, "documentId", application.ErrObjectNotFound)
	if !ok {
		return
	}
	var body kapsorav1.CompleteUpload
	if !decodeJSON(w, r, &body) {
		return
	}
	doc, err := h.svc.CompleteUploadWithAccess(r.Context(), rc, id, body.Sha256, body.ByteSize, access)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	idempotency.RecordDocumentAuthority(r.Context(), idempotency.DocumentAuthority{
		Command: "document.upload_complete", DocumentID: doc.Object.ID,
		OwnerKnown: true, OwnerOrganizationID: doc.Object.OwnerOrganizationID,
		OwnerPersonKnown: rc.App == identity.AppMember,
		OwnerPersonID:    memberReceiptPerson(rc, doc.Object.OwnerPersonID),
	})
	writeJSON(w, http.StatusOK, documentView(doc))
}

// GetDocument implements getDocument.
func (h *Handler) GetDocument(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionRead)
	if !ok {
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	id, ok := h.pathUUID(w, r, "documentId", application.ErrObjectNotFound)
	if !ok {
		return
	}
	doc, err := h.svc.GetDocumentWithAccess(r.Context(), rc, id, access)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, documentView(doc))
}

// DownloadDocument implements downloadDocument. The body is optional: a download with no
// stated reason is still audited, with an empty one.
func (h *Handler) DownloadDocument(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionRead)
	if !ok {
		return
	}
	id, ok := h.pathUUID(w, r, "documentId", application.ErrObjectNotFound)
	if !ok {
		return
	}
	var body kapsorav1.DownloadDocument
	if !decodeOptionalJSON(w, r, &body) {
		return
	}
	req := application.DownloadRequest{}
	if body.PurposeCode != nil {
		req.PurposeCode = *body.PurposeCode
	}
	if body.ReasonText != nil {
		req.ReasonText = *body.ReasonText
	}

	url, doc, err := h.svc.Download(r.Context(), rc, id, req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, kapsorav1.DocumentDownload{
		Url: url.URL, Method: kapsorav1.DocumentDownloadMethod(url.Method),
		ExpiresAt:      url.ExpiresAt.UTC(),
		Classification: kapsorav1.DocumentClassification(doc.Object.Classification),
	})
}

func (h *Handler) PutBytes(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionUpload)
	if !ok {
		return
	}
	id, ok := h.pathUUID(w, r, "documentId", application.ErrObjectNotFound)
	if !ok {
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	if r.ContentLength < 1 {
		http.Error(w, "Content-Length required", http.StatusLengthRequired)
		return
	}
	if err := h.svc.PutLocalBytes(r.Context(), rc, id, r.Header.Get("Content-Type"), r.Body, r.ContentLength, access); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) GetBytes(w http.ResponseWriter, r *http.Request) {
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.deny.Deny(w, r, identity.ErrUnauthenticated, PermissionRead)
		return
	}
	id, ok := h.pathUUID(w, r, "documentId", application.ErrObjectNotFound)
	if !ok {
		return
	}
	if r.Header.Get("Range") != "" {
		w.Header().Set("Content-Range", "bytes */*")
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	access, ok := h.accessRequest(w, r)
	if !ok {
		return
	}
	body, doc, err := h.svc.OpenBytes(r.Context(), rc, id, application.DownloadRequest{PurposeCode: access.PurposeCode, ReasonText: access.ReasonText})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	defer func() { _ = body.Close() }()
	w.Header().Set("Content-Type", doc.Object.ContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "attachment")
	// A clean object has a recorded size. A short or overlong upstream body is a
	// failed transfer, not a successful partial document response.
	if doc.Object.ByteSize == nil || *doc.Object.ByteSize < 0 {
		h.logger.Error("document byte stream has no valid size", "document_id", id)
		panic(http.ErrAbortHandler)
	}
	if copyErr := copyDocumentBytes(w, body, *doc.Object.ByteSize); copyErr != nil {
		h.logger.Error("document byte stream failed", "document_id", id)
		panic(http.ErrAbortHandler)
	}
}

// copyDocumentBytes verifies the persisted size without buffering the object.
func copyDocumentBytes(w io.Writer, body io.Reader, size int64) error {
	_, copyErr := io.CopyN(w, body, size)
	if copyErr == nil {
		var extra [1]byte
		var n int
		n, copyErr = io.ReadFull(body, extra[:])
		if n > 0 {
			copyErr = io.ErrUnexpectedEOF
		}
		if errors.Is(copyErr, io.EOF) {
			copyErr = nil
		}
	}
	return copyErr
}

// documentView renders one document with its links. The object key is deliberately absent:
// it is where the bytes are, and only the server-side authenticated route opens them.
func documentView(doc application.Document) kapsorav1.Document {
	object := doc.Object
	out := kapsorav1.Document{
		Id:     object.ID,
		Bucket: kapsorav1.DocumentBucket(object.Bucket),

		Classification:   kapsorav1.DocumentClassification(object.Classification),
		OriginalFilename: object.OriginalFilename,
		ContentType:      object.ContentType,
		ByteSize:         object.ByteSize,
		ScanStatus:       kapsorav1.DocumentScanStatus(object.ScanStatus),
		Downloadable:     doc.Downloadable(),

		OwnerOrganizationId:   object.OwnerOrganizationID,
		DuplicateOfDocumentId: object.DuplicateOfObjectID,
		UploadedBy:            object.UploadedBy,
		UploadedAt:            object.UploadedAt.UTC(),
		PurgedAt:              utcPtr(object.PurgedAt),
		Links:                 make([]kapsorav1.DocumentLink, 0, len(doc.Links)),
		CreatedAt:             object.CreatedAt.UTC(),
		RowVersion:            object.RowVersion,
	}
	if len(object.SHA256) > 0 {
		digest := hex.EncodeToString(object.SHA256)
		out.Sha256 = &digest
	}
	for _, link := range doc.Links {
		out.Links = append(out.Links, linkView(link))
	}
	return out
}

func memberReceiptPerson(rc identity.RequestContext, person *uuid.UUID) *uuid.UUID {
	if rc.App != identity.AppMember {
		return nil
	}
	return person
}
