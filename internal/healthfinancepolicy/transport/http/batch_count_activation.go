package policyhttp

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

type batchCountActivationRequest struct {
	ExpectedHeadRevisionID *string `json:"expectedHeadRevisionId"`
	ReviewFingerprint      *string `json:"reviewFingerprint"`
	ReasonCode             *string `json:"reasonCode"`
}

func (in batchCountActivationRequest) previewInput() (application.BatchCountActivationPreviewInput, error) {
	if in.ExpectedHeadRevisionID == nil {
		return application.BatchCountActivationPreviewInput{}, application.ErrInvalid
	}
	id, e := uuid.Parse(*in.ExpectedHeadRevisionID)
	if e != nil || id == uuid.Nil {
		return application.BatchCountActivationPreviewInput{}, application.ErrInvalid
	}
	return application.BatchCountActivationPreviewInput{ExpectedHeadID: id}, nil
}

func (h *Handler) getBatchCountActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	item, e := h.Service.GetBatchCountActivation(r.Context(), rc)
	if e != nil {
		fail(w, r, e)
		return
	}
	if item == nil {
		respond(w, 200, map[string]any{"active": false, "activation": nil})
		return
	}
	respond(w, 200, map[string]any{"active": true, "activation": map[string]any{
		"activationId": item.ActivationID.String(), "checkedScheduleRevisionId": item.CheckedScheduleRevisionID.String(), "createdAt": item.CreatedAt,
	}})
}

func batchCountPreviewBody(out application.BatchCountActivationPreview) map[string]any {
	var minimum, maximum, fingerprint any
	if out.LegacyMinimum != nil {
		minimum = *out.LegacyMinimum
	}
	if out.LegacyMaximum != nil {
		maximum = *out.LegacyMaximum
	}
	if out.ReviewFingerprint != "" {
		fingerprint = out.ReviewFingerprint
	}
	return map[string]any{
		"checkedScheduleRevisionId": id(out.CheckedScheduleRevisionID), "active": out.Active, "ready": out.Ready, "blockers": out.Blockers,
		"countPredicateParityProven": out.CountPredicateParityProven,
		"minimumSource":              admissionSourceBody(out.MinimumSource), "maximumSource": admissionSourceBody(out.MaximumSource),
		"legacyMinimum": minimum, "legacyMaximum": maximum, "coverageDatePartitions": out.CoverageDatePartitions,
		"coveragePayerContexts": out.CoveragePayerContexts, "validatorVersion": out.ValidatorVersion, "reviewFingerprint": fingerprint,
	}
}

func (h *Handler) previewBatchCountActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body batchCountActivationRequest
	if !decode(w, r, 8192, &body, "expectedHeadRevisionId") {
		return
	}
	in, e := body.previewInput()
	if e != nil {
		fail(w, r, e)
		return
	}
	out, e := h.Service.PreviewBatchCountActivation(r.Context(), rc, in)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, batchCountPreviewBody(out))
}

func (h *Handler) activateBatchCounts(w http.ResponseWriter, r *http.Request) {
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
	var body batchCountActivationRequest
	if !decode(w, r, 8192, &body, "expectedHeadRevisionId", "reviewFingerprint", "reasonCode") {
		return
	}
	in, e := body.previewInput()
	if e != nil || expected != in.ExpectedHeadID || body.ReviewFingerprint == nil || body.ReasonCode == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, e := h.Service.ActivateBatchCounts(r.Context(), rc, application.ActivateBatchCountsCommand{BatchCountActivationPreviewInput: in, ReviewFingerprint: *body.ReviewFingerprint, Key: key, ReasonCode: *body.ReasonCode})
	if e != nil {
		fail(w, r, e)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"activationId": out.ActivationID.String(), "headRevisionId": out.HeadRevisionID.String()})
}
