package billinghttp

import (
	"bytes"
	"fmt"
	"net/http"
)

func sendSummaryPDF(w http.ResponseWriter, body []byte, reference string) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="kapsora-ozet-%s.pdf"`, reference))
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	_, _ = bytes.NewReader(body).WriteTo(w)
}
func (h *Handler) PrintInvoiceSummary(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionRead)
	if !ok {
		return
	}
	id, ok := h.invoiceID(w, r)
	if !ok {
		return
	}
	body, ref, err := h.svc.PrintInvoiceSummary(r.Context(), rc, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	sendSummaryPDF(w, body, ref)
}
func (h *Handler) PrintBatchSummary(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionRead)
	if !ok {
		return
	}
	id, ok := h.batchID(w, r)
	if !ok {
		return
	}
	body, ref, err := h.svc.PrintBatchSummary(r.Context(), rc, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	sendSummaryPDF(w, body, ref)
}
