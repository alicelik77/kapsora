package claimhttp

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	kapsorav1 "github.com/celikbros/kapsora/api/generated/kapsorav1"
	"github.com/celikbros/kapsora/internal/claim/application"
)

func sourceSummary(s application.CaseSourceSummary) kapsorav1.ClaimCaseSource {
	return kapsorav1.ClaimCaseSource{CaseId: s.ID, OpenedAt: s.OpenedAt, ServiceDate: dateOf(s.ServiceDate), RowVersion: s.RowVersion, RequestReference: s.RequestReference, PersonDisplayName: s.PersonDisplayName}
}

// ListCaseSources exposes only the financial identity of scoped candidates.
func (h *Handler) ListCaseSources(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionCreate)
	if !ok {
		return
	}
	rows, next, err := h.svc.ListCaseSources(r.Context(), rc, r.URL.Query().Get("cursor"), queryLimit(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := kapsorav1.ClaimCaseSourcePage{Items: make([]kapsorav1.ClaimCaseSource, 0, len(rows))}
	for _, row := range rows {
		out.Items = append(out.Items, sourceSummary(row))
	}
	if next != "" {
		out.NextCursor = &next
	}
	writeJSON(w, http.StatusOK, out)
}

// GetCaseSource uses an allowlist: internal diagnosis/report/authorization IDs cannot leak.
func (h *Handler) GetCaseSource(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionCreate)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "caseId"))
	if err != nil {
		h.writeError(w, r, application.ErrSourceNotFound)
		return
	}
	source, err := h.svc.GetCaseSource(r.Context(), rc, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := kapsorav1.ClaimCaseSourceDetail{Source: sourceSummary(source.CaseSourceSummary), Lines: make([]kapsorav1.ClaimCaseSourceLine, 0, len(source.Lines))}
	for _, line := range source.Lines {
		wire := kapsorav1.ClaimCaseSourceLine{ServiceDefinitionId: line.ServiceID, ServiceCode: line.Code, ServiceName: line.Name, UnitType: line.UnitType, Quantity: line.Quantity}
		if line.HeldAmount != "" && line.CurrencyCode != "" {
			wire.HeldAmount, wire.CurrencyCode = &line.HeldAmount, &line.CurrencyCode
		}
		if e := line.StayBillingEvidence; e != nil {
			wire.StayBillingEvidence = &kapsorav1.StayBillingEvidence{
				StayBillableServiceId: e.StayBillableServiceID, ProfileId: e.ProfileID,
				ProfileVersionNo: e.ProfileVersionNo, Basis: kapsorav1.StayBillingEvidenceBasis(e.Basis),
				TenantZone: e.TenantZone, BillingQuantity: e.BillingQuantity,
				EntitlementQuantity: e.EntitlementQuantity, AuthorizationId: e.AuthorizationID,
				SourceRevision: int(e.SourceRevision), SourceHash: e.SourceHash,
			}
			if e.StartDate != nil {
				d := dateOf(*e.StartDate)
				wire.StayBillingEvidence.StartDate = &d
			}
			if e.EndDate != nil {
				d := dateOf(*e.EndDate)
				wire.StayBillingEvidence.EndDate = &d
			}
		}
		out.Lines = append(out.Lines, wire)
	}
	w.Header().Set("ETag", etag(source.RowVersion))
	writeJSON(w, http.StatusOK, out)
}

// CreateFromCase accepts charges, never clinical or other-person reference IDs.
func (h *Handler) CreateFromCase(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.require(w, r, PermissionCreate)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "caseId"))
	if err != nil {
		h.writeError(w, r, application.ErrSourceNotFound)
		return
	}
	expected, ok := requireIfMatch(w, r)
	if !ok {
		return
	}
	var body kapsorav1.CreateClaimFromCase
	if !decodeJSON(w, r, &body) {
		return
	}
	charges := make([]application.CaseCharge, 0, len(body.Lines))
	for _, line := range body.Lines {
		charges = append(charges, application.CaseCharge{ServiceID: line.ServiceDefinitionId, Quantity: line.Quantity, LineAmount: line.LineAmount, MedicalReportID: line.MedicalReportId})
	}
	out, err := h.svc.CreateFromCase(r.Context(), rc, id, expected, charges)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(out.Claim.RowVersion))
	writeJSON(w, http.StatusCreated, claimView(out))
}
