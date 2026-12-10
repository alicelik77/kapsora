package api

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// reportStayReceiptBaseGate runs after the idempotency claim wait. It binds a
// stored success to the original response and to its current tenant resource,
// then requires today's operation-specific provider authority for both.
func (d routerDeps) reportStayReceiptBaseGate(w http.ResponseWriter, r *http.Request,
	rc identity.RequestContext, stored idempotency.StoredResult, command string,
	sessions *identityhttp.Middleware,
) bool {
	kind, permission, create := reportStayReceiptCommand(command)
	deny := func() bool { return d.denyReportStayReceipt(w, r, sessions, permission) }
	if kind == "" {
		return deny()
	}
	var body struct {
		ID                            uuid.UUID  `json:"id"`
		PersonID                      uuid.UUID  `json:"personId"`
		CaseID                        uuid.UUID  `json:"caseId"`
		IssuingProviderOrganizationID *uuid.UUID `json:"issuingProviderOrganizationId"`
		ProviderOrganizationID        uuid.UUID  `json:"providerOrganizationId"`
		Projection                    string     `json:"projection"`
	}
	if err := json.Unmarshal(stored.Body, &body); err != nil || body.ID == uuid.Nil || body.PersonID == uuid.Nil {
		return deny()
	}
	if !create {
		key := "reportId"
		if kind == "STAY" {
			key = "stayId"
		}
		if caseReceiptPathID(r, key) != body.ID {
			return deny()
		}
	}
	meta := stored.Clinical
	var originalProvider *uuid.UUID
	if kind == "REPORT" {
		// A report's current provider can differ from the original response.
		// Successful legacy rows without server-owned original provenance cannot
		// establish who was allowed to receive those bytes at issuance.
		if meta == nil || meta.Version != 1 || meta.Kind != kind || meta.ResourceID != body.ID ||
			meta.PersonID != body.PersonID ||
			!sameReceiptProvider(meta.ProviderOrganizationID, body.IssuingProviderOrganizationID) {
			return deny()
		}
		originalProvider = meta.ProviderOrganizationID
	} else {
		if body.CaseID == uuid.Nil || body.ProviderOrganizationID == uuid.Nil {
			return deny()
		}
		if meta != nil && (meta.Version != 1 || meta.Kind != kind || meta.ResourceID != body.ID ||
			meta.PersonID != body.PersonID ||
			!sameReceiptProvider(meta.ProviderOrganizationID, &body.ProviderOrganizationID)) {
			return deny()
		}
		if meta == nil && body.Projection != "FINANCIAL" {
			return deny()
		}
	}
	resource, err := d.health.StoredReportStayReceiptAccess(r.Context(), rc, kind, body.ID,
		permission, originalProvider, kind == "REPORT")
	if err != nil || resource.ID != body.ID || resource.PersonID != body.PersonID {
		return deny()
	}
	if kind == "STAY" && (resource.CaseID != body.CaseID ||
		!sameReceiptProvider(resource.ProviderOrganizationID, &body.ProviderOrganizationID)) {
		return deny()
	}
	return false
}

func reportStayReceiptCommand(command string) (kind, permission string, create bool) {
	switch command {
	case "medical_report.create":
		return "REPORT", healthapp.PermissionReportManage, true
	case "medical_report.update", "medical_report.services.put", "medical_report.submit", "medical_report.cancel":
		return "REPORT", healthapp.PermissionReportManage, false
	case "medical_report.start_review", "medical_report.decide":
		return "REPORT", healthapp.PermissionReportReview, false
	case "inpatient_stay.create":
		return "STAY", healthapp.PermissionCaseManage, true
	case "inpatient_stay.extend", "inpatient_stay.segments.put", "inpatient_stay.discharge", "inpatient_stay.cancel":
		return "STAY", healthapp.PermissionCaseManage, false
	default:
		return "", healthapp.PermissionCaseManage, false
	}
}

func (d routerDeps) denyReportStayReceipt(w http.ResponseWriter, r *http.Request,
	sessions *identityhttp.Middleware, permission string,
) bool {
	if sessions != nil {
		sessions.Deny(w, r, identity.ErrPermissionDenied, permission)
	} else {
		identityhttp.WriteAuthError(w, r, identity.ErrPermissionDenied, d.logger)
	}
	return true
}
