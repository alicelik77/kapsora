package policyhttp

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

func (h *Handler) monthlyCountRoutes(r chi.Router) {
	r.Get("/activation", h.getMonthlyCountActivation)
	r.Post("/activation/preview", h.previewMonthlyCountActivation)
	r.Post("/activation", h.activateMonthlyCount)
	r.Post("/preview", h.previewMonthlyCount)
}

type monthlyCountActivationRequest struct {
	ExpectedEligibilityPublicationID string `json:"expectedEligibilityPublicationId"`
	ReviewFingerprint                string `json:"reviewFingerprint"`
	AcknowledgementCode              string `json:"acknowledgementCode"`
	ReasonCode                       string `json:"reasonCode"`
}

func monthlyPublication(w http.ResponseWriter, r *http.Request, raw string) (uuid.UUID, bool) {
	v, e := uuid.Parse(raw)
	if e != nil || v == uuid.Nil {
		fail(w, r, application.ErrInvalid)
		return uuid.Nil, false
	}
	return v, true
}
func (h *Handler) getMonthlyCountActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	v, e := h.Service.GetMonthlyCountActivation(r.Context(), rc)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, map[string]any{"active": v != nil, "activation": v})
}
func (h *Handler) previewMonthlyCountActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body monthlyCountActivationRequest
	if !decode(w, r, 8192, &body, "expectedEligibilityPublicationId") {
		return
	}
	pub, ok := monthlyPublication(w, r, body.ExpectedEligibilityPublicationID)
	if !ok {
		return
	}
	v, e := h.Service.PreviewMonthlyCountActivation(r.Context(), rc, pub)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, map[string]any{"ready": v.Ready, "active": v.Active, "blockers": v.Blockers,
		"checkedCountScheduleId": id(v.CheckedCountScheduleID), "checkedCountActivationId": id(v.CheckedCountActivationID),
		"checkedEligibilityPublicationId": v.CheckedEligibilityPublicationID.String(), "checkedEligibilityActivationId": id(v.CheckedEligibilityActivationID),
		"capturedZone": v.CapturedZone, "exceptionRuleCount": v.ExceptionRuleCount, "reviewFingerprint": v.ReviewFingerprint, "validatorVersion": v.ValidatorVersion})
}
func (h *Handler) activateMonthlyCount(w http.ResponseWriter, r *http.Request) {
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
	var body monthlyCountActivationRequest
	if !decode(w, r, 8192, &body, "expectedEligibilityPublicationId", "reviewFingerprint", "acknowledgementCode", "reasonCode") {
		return
	}
	pub, ok := monthlyPublication(w, r, body.ExpectedEligibilityPublicationID)
	if !ok {
		return
	}
	if expected != pub {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, e := h.Service.ActivateMonthlyCount(r.Context(), rc, application.ActivateMonthlyCount{ExpectedEligibilityPublicationID: pub,
		ReviewFingerprint: body.ReviewFingerprint, AcknowledgementCode: body.AcknowledgementCode, ReasonCode: body.ReasonCode, Key: key})
	if e != nil {
		fail(w, r, e)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"activationId": out.ActivationID.String(), "eligibilityPublicationId": out.EligibilityPublicationID.String()})
}

func (h *Handler) previewMonthlyCount(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body struct {
		BatchID string `json:"batchId"`
	}
	if !decode(w, r, 8192, &body, "batchId") {
		return
	}
	batchID, ok := monthlyPublication(w, r, body.BatchID)
	if !ok {
		return
	}
	v, e := h.Service.PreviewMonthlyCount(r.Context(), rc, batchID)
	if e != nil {
		fail(w, r, e)
		return
	}
	var sourceFrom, sourceTo, population, definition, basis, cohort, grouping any
	statuses := []string{}
	if v.SourceFrom != "" {
		sourceFrom = v.SourceFrom
		sourceTo = v.SourceTo
	}
	if v.PopulationKnown {
		population = v.PopulationCount
	}
	if v.Definition != nil {
		definition = v.Definition.DefinitionVersion
		basis = v.Definition.DateBasis
		cohort = v.Definition.Cohort
		grouping = v.Definition.PopulationGrouping
		statuses = v.Definition.Statuses
	}
	respond(w, 200, map[string]any{"applied": v.Applied, "reason": v.Reason, "sourceFrom": sourceFrom, "sourceTo": sourceTo,
		"originalMinimum": v.OriginalMinimum, "originalMaximum": v.OriginalMaximum, "effectiveMinimum": v.EffectiveMinimum,
		"effectiveMaximum": v.EffectiveMaximum, "populationCount": population, "definitionVersion": definition, "dateBasis": basis,
		"cohort": cohort, "populationGrouping": grouping, "statusSet": statuses, "tenantLocalCoverage": true})
}
