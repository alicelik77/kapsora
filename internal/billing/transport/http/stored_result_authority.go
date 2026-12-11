package billinghttp

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/api/generated/kapsorav1"
	"github.com/celikbros/kapsora/internal/billing/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// StoredCreateBatchResultGate runs after the session and batch.create permission have
// been refreshed. Idempotency restores the captured body before invoking this gate.
func (h *Handler) StoredCreateBatchResultGate(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || h.svc == nil {
		httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
			Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
		return true
	}
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.writeError(w, r, identity.ErrUnauthenticated)
		return true
	}
	var body kapsorav1.CreateBatch
	if !decodeJSON(w, r, &body) {
		return true
	}
	if err := h.svc.CheckCreateBatchStoredResultAccess(rc, body.ProviderOrganizationId); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}

// StoredInvoiceDocumentResponseGate checks the logical source named in the
// original successful response. Patch receipts must match the requested invoice
// ID, while clinical receipt metadata binds both kinds to the saved projection.
func (h *Handler) StoredInvoiceDocumentResponseGate(command string) func(http.ResponseWriter, *http.Request, idempotency.StoredResult) bool {
	return func(w http.ResponseWriter, r *http.Request, stored idempotency.StoredResult) bool {
		if h == nil || h.svc == nil {
			httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
				Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
			return true
		}
		rc, ok := identity.FromContext(r.Context())
		if !ok {
			h.writeError(w, r, identity.ErrUnauthenticated)
			return true
		}
		expectedStatus := http.StatusCreated
		if command == "invoice.update" {
			expectedStatus = http.StatusOK
		} else if command != "invoice.create" {
			h.writeError(w, r, application.ErrDocumentUnusable)
			return true
		}
		var body struct {
			ID                     uuid.UUID  `json:"id"`
			ProviderOrganizationID uuid.UUID  `json:"providerOrganizationId"`
			DocumentID             *uuid.UUID `json:"documentId"`
			Projection             string     `json:"projection"`
		}
		meta := stored.Clinical
		if stored.Status != expectedStatus || json.Unmarshal(stored.Body, &body) != nil ||
			body.ID == uuid.Nil || body.ProviderOrganizationID == uuid.Nil ||
			(body.Projection != "FINANCIAL" && body.Projection != "CLINICAL") {
			h.writeError(w, r, application.ErrDocumentUnusable)
			return true
		}
		if meta == nil {
			// Financial receipts from before clinical metadata was recorded
			// remain replayable when their saved response is well formed.
			if body.Projection != "FINANCIAL" {
				h.writeError(w, r, application.ErrDocumentUnusable)
				return true
			}
		} else if meta.Version != 1 || meta.Kind != "INVOICE" ||
			meta.ResourceID != body.ID || meta.ProviderOrganizationID == nil ||
			*meta.ProviderOrganizationID != body.ProviderOrganizationID ||
			meta.Projection != body.Projection {
			h.writeError(w, r, application.ErrDocumentUnusable)
			return true
		}
		if command == "invoice.create" {
			if stored.ResourceType != "invoices" || stored.ResourceID != body.ID {
				h.writeError(w, r, application.ErrDocumentUnusable)
				return true
			}
			if r.GetBody == nil {
				h.writeError(w, r, application.ErrDocumentUnusable)
				return true
			}
			originalBody, err := r.GetBody()
			if err != nil {
				h.writeError(w, r, err)
				return true
			}
			var original struct {
				ProviderOrganizationID uuid.UUID  `json:"providerOrganizationId"`
				DocumentID             *uuid.UUID `json:"documentId"`
			}
			requestBytes, readErr := io.ReadAll(originalBody)
			_ = originalBody.Close()
			if readErr != nil || json.Unmarshal(requestBytes, &original) != nil ||
				original.ProviderOrganizationID != body.ProviderOrganizationID ||
				(original.DocumentID == nil) != (body.DocumentID == nil) ||
				(original.DocumentID != nil && *original.DocumentID != *body.DocumentID) {
				h.writeError(w, r, application.ErrDocumentUnusable)
				return true
			}
		}
		if command == "invoice.update" {
			id, ok := h.invoiceID(w, r)
			if !ok {
				return true
			}
			if id != body.ID {
				h.writeError(w, r, application.ErrDocumentUnusable)
				return true
			}
			if err := h.svc.CheckInvoiceStoredResultProvider(r.Context(), rc, id, body.ProviderOrganizationID); err != nil {
				h.writeError(w, r, err)
				return true
			}
		}
		if err := h.svc.CheckInvoiceDocumentStoredResultAccess(r.Context(), rc, body.DocumentID); err != nil {
			h.writeError(w, r, err)
			return true
		}
		return false
	}
}

func (h *Handler) StoredCreateInvoiceResultGate(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || h.svc == nil {
		httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
			Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
		return true
	}
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.writeError(w, r, identity.ErrUnauthenticated)
		return true
	}
	var body kapsorav1.CreateInvoice
	if !decodeJSON(w, r, &body) {
		return true
	}
	if err := h.svc.CheckCreateInvoiceStoredResultAccess(rc, body.ProviderOrganizationId); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}

// StoredInvoiceManageResultGate is shared by edit, allocation, submit and cancel
// receipts; each route requires invoice.manage for its original command.
func (h *Handler) StoredInvoiceManageResultGate(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || h.svc == nil {
		httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
			Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
		return true
	}
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.writeError(w, r, identity.ErrUnauthenticated)
		return true
	}
	id, ok := h.invoiceID(w, r)
	if !ok {
		return true
	}
	if err := h.svc.CheckPatchInvoiceStoredResultAccess(r.Context(), rc, id); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}

// StoredBatchResultGate binds a stored command receipt to its own current
// permission and the batch's stored provider. The caller has refreshed both.
func (h *Handler) StoredBatchResultGate(permission string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		return h.storedBatchResultGate(w, r, permission)
	}
}

func (h *Handler) storedBatchResultGate(w http.ResponseWriter, r *http.Request, permission string) bool {
	if h == nil || h.svc == nil {
		httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
			Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
		return true
	}
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.writeError(w, r, identity.ErrUnauthenticated)
		return true
	}
	id, ok := h.batchID(w, r)
	if !ok {
		return true
	}
	if err := h.svc.CheckBatchStoredResultAccess(r.Context(), rc, id, permission); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}

// StoredSettlementResultGate binds a receipt to the settlement's current
// provider authority. Payment's two permission alternatives are checked together.
func (h *Handler) StoredSettlementResultGate(permissions ...string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if h == nil || h.svc == nil {
			httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
				Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
			return true
		}
		rc, ok := identity.FromContext(r.Context())
		if !ok {
			h.writeError(w, r, identity.ErrUnauthenticated)
			return true
		}
		id, ok := h.settlementID(w, r)
		if !ok {
			return true
		}
		if err := h.svc.CheckSettlementStoredResultAccess(r.Context(), rc, id, permissions...); err != nil {
			h.writeError(w, r, err)
			return true
		}
		return false
	}
}

func (h *Handler) StoredCreateReimbursementResultGate(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || h.svc == nil {
		httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
			Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
		return true
	}
	rc, ok := identity.FromContext(r.Context())
	if !ok {
		h.writeError(w, r, identity.ErrUnauthenticated)
		return true
	}
	var body kapsorav1.CreateReimbursement
	if !decodeJSON(w, r, &body) {
		return true
	}
	if err := h.svc.CheckCreateReimbursementStoredResultAccess(r.Context(), rc, body.ServiceRequestId); err != nil {
		h.writeError(w, r, err)
		return true
	}
	return false
}

func (h *Handler) StoredReimbursementResultGate(permissions ...string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if h == nil || h.svc == nil {
			httpx.WriteProblem(w, r, httpx.Problem{Status: http.StatusInternalServerError,
				Code: "INTERNAL_ERROR", Title: "Beklenmeyen hata", Type: httpx.ProblemTypeBase + "generic/internal-error"})
			return true
		}
		rc, ok := identity.FromContext(r.Context())
		if !ok {
			h.writeError(w, r, identity.ErrUnauthenticated)
			return true
		}
		id, ok := h.reimbursementID(w, r)
		if !ok {
			return true
		}
		if err := h.svc.CheckReimbursementStoredResultAccess(r.Context(), rc, id, permissions...); err != nil {
			h.writeError(w, r, err)
			return true
		}
		return false
	}
}
