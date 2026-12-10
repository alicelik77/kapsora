package policyhttp

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

type admissionPayerActivationRequest struct {
	ExpectedHeadRevisionID *string `json:"expectedHeadRevisionId"`
	ReviewFingerprint      *string `json:"reviewFingerprint"`
	TenantZone             *string `json:"tenantZone"`
	ContextVersion         *string `json:"contextVersion"`
	ReasonCode             *string `json:"reasonCode"`
}

func (in admissionPayerActivationRequest) previewInput() (application.AdmissionPayerActivationPreviewInput, error) {
	if in.ExpectedHeadRevisionID == nil {
		return application.AdmissionPayerActivationPreviewInput{}, application.ErrInvalid
	}
	id, e := uuid.Parse(*in.ExpectedHeadRevisionID)
	if e != nil || id == uuid.Nil {
		return application.AdmissionPayerActivationPreviewInput{}, application.ErrInvalid
	}
	return application.AdmissionPayerActivationPreviewInput{ExpectedHeadID: id}, nil
}
func (h *Handler) getAdmissionPayerActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	item, e := h.Service.GetAdmissionPayerActivation(r.Context(), rc)
	if e != nil {
		fail(w, r, e)
		return
	}
	if item == nil {
		respond(w, 200, map[string]any{"active": false, "activation": nil})
		return
	}
	respond(w, 200, map[string]any{"active": true, "activation": map[string]any{"activationId": item.ActivationID.String(), "baseActivationId": item.BaseActivationID.String(), "checkedScheduleRevisionId": item.CheckedScheduleRevisionID.String(), "tenantZone": item.TenantZone, "contextVersion": item.ContextVersion, "createdAt": item.CreatedAt}})
}
func admissionPayerPreviewBody(out application.AdmissionPayerActivationPreview) map[string]any {
	var fingerprint, zone any
	if out.ReviewFingerprint != "" {
		fingerprint = out.ReviewFingerprint
	}
	if out.TenantZone != "" {
		zone = out.TenantZone
	}
	return map[string]any{"ready": out.Ready, "blockers": out.Blockers, "checkedScheduleRevisionId": id(out.CheckedScheduleRevisionID), "baseActivationId": id(out.BaseActivationID), "tenantZone": zone, "contextVersion": out.ContextVersion, "lineageValidation": "per_case_at_command", "errorOrderChange": "payer_context_before_window_decision", "outcomeParityProven": false, "coverageDatePartitions": out.CoverageDatePartitions, "coveragePayerContexts": out.CoveragePayerContexts, "reviewFingerprint": fingerprint}
}
func (h *Handler) previewAdmissionPayerActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body admissionPayerActivationRequest
	if !decode(w, r, 8192, &body, "expectedHeadRevisionId") {
		return
	}
	in, e := body.previewInput()
	if e != nil {
		fail(w, r, e)
		return
	}
	out, e := h.Service.PreviewAdmissionPayerActivation(r.Context(), rc, in)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, admissionPayerPreviewBody(out))
}
func (h *Handler) activateAdmissionPayer(w http.ResponseWriter, r *http.Request) {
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
	var body admissionPayerActivationRequest
	if !decode(w, r, 8192, &body, "expectedHeadRevisionId", "reviewFingerprint", "tenantZone", "contextVersion", "reasonCode") {
		return
	}
	in, e := body.previewInput()
	if e != nil || expected != in.ExpectedHeadID || body.ReviewFingerprint == nil || body.TenantZone == nil || body.ContextVersion == nil || body.ReasonCode == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, e := h.Service.ActivateAdmissionPayer(r.Context(), rc, application.ActivateAdmissionPayerCommand{AdmissionPayerActivationPreviewInput: in, ReviewFingerprint: *body.ReviewFingerprint, TenantZone: *body.TenantZone, ContextVersion: *body.ContextVersion, Key: key, ReasonCode: *body.ReasonCode})
	if e != nil {
		fail(w, r, e)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"activationId": out.ActivationID.String(), "headRevisionId": out.HeadRevisionID.String()})
}
