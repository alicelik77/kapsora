package policyhttp

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

type admissionActivationRequest struct {
	ExpectedHeadRevisionID *string `json:"expectedHeadRevisionId"`
	ReviewFingerprint      *string `json:"reviewFingerprint"`
	TenantZone             *string `json:"tenantZone"`
	DateBasis              *string `json:"dateBasis"`
	DateTransitionAck      *string `json:"dateTransitionAck"`
	ReasonCode             *string `json:"reasonCode"`
}

func (in admissionActivationRequest) previewInput() (application.AdmissionActivationPreviewInput, error) {
	if in.ExpectedHeadRevisionID == nil {
		return application.AdmissionActivationPreviewInput{}, application.ErrInvalid
	}
	id, e := uuid.Parse(*in.ExpectedHeadRevisionID)
	if e != nil || id == uuid.Nil {
		return application.AdmissionActivationPreviewInput{}, application.ErrInvalid
	}
	return application.AdmissionActivationPreviewInput{ExpectedHeadID: id}, nil
}

func (h *Handler) getAdmissionActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	item, e := h.Service.GetAdmissionActivation(r.Context(), rc)
	if e != nil {
		fail(w, r, e)
		return
	}
	if item == nil {
		respond(w, 200, map[string]any{"active": false, "activation": nil})
		return
	}
	respond(w, 200, map[string]any{"active": true, "activation": map[string]any{
		"activationId": item.ActivationID.String(), "checkedScheduleRevisionId": item.CheckedScheduleRevisionID.String(),
		"tenantZone": item.TenantZone, "dateBasis": item.DateBasis, "dateTransitionAck": item.DateTransitionAck, "createdAt": item.CreatedAt,
	}})
}

func admissionSourceBody(s application.ActivationSource) map[string]any {
	var value, version, created, updated any
	var status any
	if s.Status != "" {
		status = s.Status
	}
	if s.Status == application.ValidLegacy {
		value = s.NormalizedValue
		version = s.RowVersion
		created = s.CreatedAt
		updated = s.UpdatedAt
	}
	if s.Status == application.Absent {
		value = s.NormalizedValue
	}
	return map[string]any{"status": status, "normalizedValue": value, "rowVersion": version, "createdAt": created, "updatedAt": updated}
}

func admissionPreviewBody(out application.AdmissionActivationPreview) map[string]any {
	var backdate, future, fingerprint, zone any
	if out.LegacyBackdateDays != nil {
		backdate = *out.LegacyBackdateDays
	}
	if out.LegacyFutureDays != nil {
		future = *out.LegacyFutureDays
	}
	if out.ReviewFingerprint != "" {
		fingerprint = out.ReviewFingerprint
	}
	if out.TenantZone != "" {
		zone = out.TenantZone
	}
	return map[string]any{"ready": out.Ready, "blockers": out.Blockers, "checkedScheduleRevisionId": id(out.CheckedScheduleRevisionID),
		"legacyDateBasis": out.LegacyDateBasis, "dateBasis": out.DateBasis, "tenantZone": zone, "outcomeParityProven": false,
		"numericParityProven": out.NumericParityProven, "backdateSource": admissionSourceBody(out.BackdateSource), "futureSource": admissionSourceBody(out.FutureSource),
		"legacyBackdateDays": backdate, "legacyFutureDays": future, "coverageDatePartitions": out.CoverageDatePartitions, "reviewFingerprint": fingerprint}
}

func (h *Handler) previewAdmissionActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body admissionActivationRequest
	if !decode(w, r, 8192, &body, "expectedHeadRevisionId") {
		return
	}
	in, e := body.previewInput()
	if e != nil {
		fail(w, r, e)
		return
	}
	out, e := h.Service.PreviewAdmissionActivation(r.Context(), rc, in)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, admissionPreviewBody(out))
}

func (h *Handler) activateAdmission(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, true, true)
	if !ok {
		return
	}
	expected, ok := ifMatch(w, r)
	if !ok {
		return
	}
	key, ok := commandKey(w, r)
	if !ok {
		return
	}
	var body admissionActivationRequest
	if !decode(w, r, 8192, &body, "expectedHeadRevisionId", "reviewFingerprint", "tenantZone", "dateBasis", "dateTransitionAck", "reasonCode") {
		return
	}
	in, e := body.previewInput()
	if e != nil || expected != in.ExpectedHeadID || body.ReviewFingerprint == nil || body.TenantZone == nil || body.DateBasis == nil || body.DateTransitionAck == nil || body.ReasonCode == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, e := h.Service.ActivateAdmission(r.Context(), rc, application.ActivateAdmissionCommand{AdmissionActivationPreviewInput: in, ReviewFingerprint: *body.ReviewFingerprint, TenantZone: *body.TenantZone, DateBasis: *body.DateBasis, DateTransitionAck: *body.DateTransitionAck, Key: key, ReasonCode: *body.ReasonCode})
	if e != nil {
		fail(w, r, e)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"activationId": out.ActivationID.String(), "headRevisionId": out.HeadRevisionID.String()})
}
