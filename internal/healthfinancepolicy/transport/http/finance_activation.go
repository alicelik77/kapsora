package policyhttp

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

type financeActivationRequest struct {
	FieldKey               *domain.Key `json:"fieldKey"`
	CurrencySelector       *string     `json:"currencySelector"`
	ExpectedHeadRevisionID *string     `json:"expectedHeadRevisionId"`
	ReviewFingerprint      *string     `json:"reviewFingerprint"`
	ReasonCode             *string     `json:"reasonCode"`
}

func (in financeActivationRequest) previewInput() (application.FinanceActivationPreviewInput, error) {
	if in.FieldKey == nil || in.ExpectedHeadRevisionID == nil {
		return application.FinanceActivationPreviewInput{}, application.ErrInvalid
	}
	id, e := uuid.Parse(*in.ExpectedHeadRevisionID)
	if e != nil || id == uuid.Nil {
		return application.FinanceActivationPreviewInput{}, application.ErrInvalid
	}
	tuple := application.FinanceActivationTuple{FieldKey: *in.FieldKey}
	if in.CurrencySelector != nil {
		tuple.CurrencySelector = *in.CurrencySelector
	}
	if !tuple.Valid() {
		return application.FinanceActivationPreviewInput{}, application.ErrInvalid
	}
	return application.FinanceActivationPreviewInput{FinanceActivationTuple: tuple, ExpectedHeadID: id}, nil
}

func (h *Handler) financeActivations(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	items, e := h.Service.ListFinanceActivations(r.Context(), rc)
	if e != nil {
		fail(w, r, e)
		return
	}
	body := make([]any, 0, len(items))
	for _, item := range items {
		body = append(body, map[string]any{"activationId": item.ActivationID.String(), "fieldKey": item.FieldKey,
			"currencySelector": nullable(item.CurrencySelector), "checkedScheduleRevisionId": item.CheckedScheduleRevisionID.String(), "createdAt": item.CreatedAt})
	}
	respond(w, 200, map[string]any{"items": body, "supportedFields": []any{
		map[string]any{"fieldKey": domain.BatchDecisionThreshold, "currencySelectorRequired": true},
		map[string]any{"fieldKey": domain.SettlementCheckerThreshold, "currencySelectorRequired": true},
		map[string]any{"fieldKey": domain.ReimbursementDuplicateWindowDays, "currencySelectorRequired": false},
	}})
}

func financePreviewBody(out application.FinanceActivationPreview) map[string]any {
	var value, fingerprint any
	if out.LegacyValue != "" {
		value = out.LegacyValue
	}
	if out.ReviewFingerprint != "" {
		fingerprint = out.ReviewFingerprint
	}
	return map[string]any{"fieldKey": out.FieldKey, "currencySelector": nullable(out.CurrencySelector),
		"checkedScheduleRevisionId": id(out.CheckedScheduleRevisionID), "active": out.Active, "ready": out.Ready, "blockers": out.Blockers,
		"legacyValue": value, "legacySource": admissionSourceBody(out.LegacySource), "coverageDatePartitions": out.CoverageDatePartitions,
		"coveragePayerContexts": out.CoveragePayerContexts, "validatorVersion": out.ValidatorVersion, "reviewFingerprint": fingerprint}
}

func (h *Handler) previewFinanceActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body financeActivationRequest
	if !decode(w, r, 8192, &body, "fieldKey", "currencySelector", "expectedHeadRevisionId") {
		return
	}
	in, e := body.previewInput()
	if e != nil {
		fail(w, r, e)
		return
	}
	out, e := h.Service.PreviewFinanceActivation(r.Context(), rc, in)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, financePreviewBody(out))
}

func (h *Handler) activateFinanceField(w http.ResponseWriter, r *http.Request) {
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
	var body financeActivationRequest
	if !decode(w, r, 8192, &body, "fieldKey", "currencySelector", "expectedHeadRevisionId", "reviewFingerprint", "reasonCode") {
		return
	}
	in, e := body.previewInput()
	if e != nil || expected != in.ExpectedHeadID || body.ReviewFingerprint == nil || body.ReasonCode == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, e := h.Service.ActivateFinanceField(r.Context(), rc, application.ActivateFinanceFieldCommand{
		FinanceActivationPreviewInput: in, ReviewFingerprint: *body.ReviewFingerprint, Key: key, ReasonCode: *body.ReasonCode,
	})
	if e != nil {
		fail(w, r, e)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"activationId": out.ActivationID.String(), "headRevisionId": out.HeadRevisionID.String()})
}
