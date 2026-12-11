package policyhttp

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

type activationRequest struct {
	FieldKey               *domain.Key `json:"fieldKey"`
	CurrencySelector       *string     `json:"currencySelector"`
	CheckingCurrency       *string     `json:"checkingCurrency"`
	ExpectedHeadRevisionID *string     `json:"expectedHeadRevisionId"`
	ReviewFingerprint      *string     `json:"reviewFingerprint"`
	ReasonCode             *string     `json:"reasonCode"`
}

func (in activationRequest) previewInput() (application.ActivationPreviewInput, error) {
	if in.FieldKey == nil || in.CheckingCurrency == nil || in.ExpectedHeadRevisionID == nil {
		return application.ActivationPreviewInput{}, application.ErrInvalid
	}
	id, err := uuid.Parse(*in.ExpectedHeadRevisionID)
	if err != nil || id == uuid.Nil {
		return application.ActivationPreviewInput{}, application.ErrInvalid
	}
	tuple := application.ActivationTuple{FieldKey: *in.FieldKey, CheckingCurrency: *in.CheckingCurrency}
	if in.CurrencySelector != nil {
		tuple.CurrencySelector = *in.CurrencySelector
	}
	if !tuple.Valid() {
		return application.ActivationPreviewInput{}, application.ErrInvalid
	}
	return application.ActivationPreviewInput{ActivationTuple: tuple, ExpectedHeadID: id}, nil
}

func (h *Handler) invoiceActivations(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	items, err := h.Service.ListInvoiceActivations(r.Context(), rc)
	if err != nil {
		fail(w, r, err)
		return
	}
	body := make([]any, 0, len(items))
	for _, item := range items {
		body = append(body, map[string]any{"activationId": item.ActivationID.String(), "fieldKey": item.FieldKey,
			"currencySelector": nullable(item.CurrencySelector), "checkedScheduleRevisionId": item.CheckedScheduleRevisionID.String(), "createdAt": item.CreatedAt})
	}
	respond(w, 200, map[string]any{"items": body, "supportedFields": []any{
		map[string]any{"fieldKey": domain.AllocationTolerance, "currencySelectorRequired": true, "checkingCurrencyRequired": true},
		map[string]any{"fieldKey": domain.InvoiceRequiresImage, "currencySelectorRequired": false, "checkingCurrencyRequired": true},
	}})
}

func activationPreviewBody(out application.ActivationPreview) map[string]any {
	var value any
	if out.LegacyValue != "" {
		value = out.LegacyValue
	}
	var fingerprint any
	if out.ReviewFingerprint != "" {
		fingerprint = out.ReviewFingerprint
	}
	var version any
	var createdAt, updatedAt any
	if out.LegacySource.Status == application.ValidLegacy {
		version = out.LegacySource.RowVersion
		createdAt = out.LegacySource.CreatedAt
		updatedAt = out.LegacySource.UpdatedAt
	}
	var sourceStatus any
	if out.LegacySource.Status != "" {
		sourceStatus = out.LegacySource.Status
	}
	return map[string]any{"ready": out.Ready, "blockers": out.Blockers, "fieldKey": out.FieldKey,
		"currencySelector": nullable(out.CurrencySelector), "checkingCurrency": out.CheckingCurrency,
		"checkedScheduleRevisionId": id(out.CheckedScheduleRevisionID), "legacyValue": value,
		"legacySourceStatus": sourceStatus, "legacyRowVersion": version,
		"legacyCreatedAt": createdAt, "legacyUpdatedAt": updatedAt,
		"coverageDatePartitions": out.CoverageDatePartitions, "coveragePayerContexts": out.CoveragePayerContexts,
		"reviewFingerprint": fingerprint}
}

func (h *Handler) previewInvoiceActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body activationRequest
	if !decode(w, r, 8192, &body, "fieldKey", "currencySelector", "checkingCurrency", "expectedHeadRevisionId") {
		return
	}
	in, err := body.previewInput()
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.PreviewInvoiceActivation(r.Context(), rc, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	respond(w, 200, activationPreviewBody(out))
}

func (h *Handler) activateInvoiceField(w http.ResponseWriter, r *http.Request) {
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
	var body activationRequest
	if !decode(w, r, 8192, &body, "fieldKey", "currencySelector", "checkingCurrency", "expectedHeadRevisionId", "reviewFingerprint", "reasonCode") {
		return
	}
	in, err := body.previewInput()
	if err != nil || expected != in.ExpectedHeadID || body.ReviewFingerprint == nil || body.ReasonCode == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, err := h.Service.ActivateInvoiceField(r.Context(), rc, application.ActivateInvoiceFieldCommand{
		ActivationPreviewInput: in, ReviewFingerprint: *body.ReviewFingerprint, Key: key, ReasonCode: *body.ReasonCode})
	if err != nil {
		fail(w, r, err)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"activationId": out.ActivationID.String(), "headRevisionId": out.HeadRevisionID.String()})
}
