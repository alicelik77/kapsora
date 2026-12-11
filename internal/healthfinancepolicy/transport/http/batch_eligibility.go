package policyhttp

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

func (h *Handler) batchEligibilityRoutes(r chi.Router) {
	r.Get("/head", h.batchEligibilityHead)
	r.Get("/schedules", h.batchEligibilitySchedules)
	r.Post("/schedules", h.createBatchEligibilitySchedule)
	r.Get("/schedules/{scheduleId}", h.batchEligibilitySchedule)
	r.Post("/schedules/{scheduleId}/publish", h.publishBatchEligibilitySchedule)
	r.Post("/preview", h.previewBatchEligibility)
	r.Get("/activation", h.batchEligibilityActivation)
	r.Post("/activation/preview", h.previewBatchEligibilityActivation)
	r.Post("/activation", h.activateBatchEligibility)
}
func parseOptionalID(s *string) (uuid.UUID, error) {
	if s == nil {
		return uuid.Nil, nil
	}
	v, e := uuid.Parse(*s)
	if e != nil || v == uuid.Nil {
		return uuid.Nil, application.ErrInvalid
	}
	return v, nil
}
func (h *Handler) batchEligibilityHead(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	v, e := h.Service.GetBatchEligibilityHead(r.Context(), rc)
	if e != nil {
		fail(w, r, e)
		return
	}
	if v.PublicationID == uuid.Nil {
		w.Header().Set("ETag", `"none"`)
	} else {
		w.Header().Set("ETag", `"`+v.PublicationID.String()+`"`)
	}
	respond(w, 200, map[string]any{"publicationId": id(v.PublicationID), "scheduleId": id(v.ScheduleID), "active": v.Active})
}
func (h *Handler) batchEligibilitySchedules(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	before, limit, e := pagination(r)
	if e != nil {
		fail(w, r, e)
		return
	}
	v, e := h.Service.ListBatchEligibilitySchedules(r.Context(), rc, before, limit)
	if e != nil {
		fail(w, r, e)
		return
	}
	items := make([]map[string]any, 0, len(v.Items))
	for _, s := range v.Items {
		items = append(items, map[string]any{"id": s.ID.String(), "basePublicationId": id(s.BasePublicationID), "authorId": s.AuthorID.String(), "ruleCount": s.RuleCount, "createdAt": s.CreatedAt, "published": s.Published})
	}
	respond(w, 200, map[string]any{"items": items, "nextCursor": id(v.NextCursor)})
}
func batchEligibilityScheduleBody(s application.BatchEligibilitySchedule) map[string]any {
	rules := make([]map[string]any, 0, len(s.Rules))
	for _, rule := range s.Rules {
		var payer any
		if rule.PayerID != nil {
			payer = rule.PayerID.String()
		}
		exceptions := make([]map[string]any, 0, len(rule.CarryOvers))
		for _, x := range rule.CarryOvers {
			exceptions = append(exceptions, map[string]any{"exceptionId": x.ExceptionID.String(), "sourceFrom": x.SourceFrom, "sourceTo": x.SourceTo, "targetFrom": x.TargetFrom, "targetTo": x.TargetTo})
		}
		rules = append(rules, map[string]any{"ruleId": rule.RuleID.String(), "payerId": payer, "effectiveFrom": rule.EffectiveFrom, "effectiveTo": rule.EffectiveTo, "grouping": rule.Grouping, "carryOvers": exceptions, "monthlyCountException": rule.MonthlyCountException})
	}
	return map[string]any{"id": s.ID.String(), "basePublicationId": id(s.BasePublicationID), "authorId": s.AuthorID.String(), "reasonCode": s.ReasonCode, "createdAt": s.CreatedAt, "published": s.Published, "schemaVersion": s.SchemaVersion, "rules": rules, "sourceEvidence": s.SourceEvidence, "sourceCoverage": s.SourceCoverage}
}
func (h *Handler) batchEligibilitySchedule(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	sid, e := pathID(r, "scheduleId")
	if e != nil {
		fail(w, r, e)
		return
	}
	v, e := h.Service.ReadBatchEligibilitySchedule(r.Context(), rc, sid)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, batchEligibilityScheduleBody(v))
}

type batchEligibilityRuleRequest struct {
	RuleID                *string                            `json:"ruleId"`
	PayerID               *string                            `json:"payerId"`
	EffectiveFrom         string                             `json:"effectiveFrom"`
	EffectiveTo           *string                            `json:"effectiveTo"`
	Grouping              string                             `json:"grouping"`
	MonthlyCountException *application.MonthlyCountException `json:"monthlyCountException"`
	CarryOvers            []struct {
		SourceFrom string `json:"sourceFrom"`
		SourceTo   string `json:"sourceTo"`
		TargetFrom string `json:"targetFrom"`
		TargetTo   string `json:"targetTo"`
	} `json:"carryOvers"`
}
type batchEligibilityCreateRequest struct {
	ExpectedHeadID                                  *string                       `json:"expectedHeadId"`
	ReasonCode                                      string                        `json:"reasonCode"`
	Rules                                           []batchEligibilityRuleRequest `json:"rules"`
	SourceEvidence                                  []application.SourceEvidence  `json:"sourceEvidence"`
	SupportedSourceEvidenceVersion                  *int                          `json:"supportedSourceEvidenceVersion"`
	SupportedSchemaVersion                          *int                          `json:"supportedSchemaVersion"`
	SupportedMonthlyCountExceptionDefinitionVersion *string                       `json:"supportedMonthlyCountExceptionDefinitionVersion"`
}

func (h *Handler) createBatchEligibilitySchedule(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, true, false)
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
	var body batchEligibilityCreateRequest
	if !decode(w, r, 256*1024, &body, "reasonCode", "rules") {
		return
	}
	head, e := parseOptionalID(body.ExpectedHeadID)
	if e != nil || head != expected {
		fail(w, r, application.ErrInvalid)
		return
	}
	rules := make([]application.BatchEligibilityRule, 0, len(body.Rules))
	for _, v := range body.Rules {
		rule := application.BatchEligibilityRule{EffectiveFrom: v.EffectiveFrom, EffectiveTo: v.EffectiveTo, Grouping: v.Grouping, CarryOvers: []application.BatchCarryOver{}, MonthlyCountException: v.MonthlyCountException}
		if v.RuleID != nil {
			parsed, err := uuid.Parse(*v.RuleID)
			if err != nil || parsed == uuid.Nil {
				fail(w, r, application.ErrInvalid)
				return
			}
			rule.RuleID = parsed
		}
		if v.PayerID != nil {
			payer, e := uuid.Parse(*v.PayerID)
			if e != nil || payer == uuid.Nil {
				fail(w, r, application.ErrInvalid)
				return
			}
			rule.PayerID = &payer
		}
		for _, x := range v.CarryOvers {
			rule.CarryOvers = append(rule.CarryOvers, application.BatchCarryOver{SourceFrom: x.SourceFrom, SourceTo: x.SourceTo, TargetFrom: x.TargetFrom, TargetTo: x.TargetTo})
		}
		rules = append(rules, rule)
	}
	out, e := h.Service.CreateBatchEligibilitySchedule(r.Context(), rc, application.CreateBatchEligibilitySchedule{ExpectedHeadID: head, ReasonCode: body.ReasonCode, Key: key, Rules: rules, SourceEvidence: body.SourceEvidence, SupportedSourceEvidenceVersion: body.SupportedSourceEvidenceVersion,
		SupportedSchemaVersion: body.SupportedSchemaVersion, SupportedMonthlyCountExceptionDefinitionVersion: body.SupportedMonthlyCountExceptionDefinitionVersion})
	if e != nil {
		fail(w, r, e)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"scheduleId": out.ScheduleID.String()})
}

type batchEligibilityPublishRequest struct {
	ExpectedHeadID                                  *string `json:"expectedHeadId"`
	ReasonCode                                      string  `json:"reasonCode"`
	SupportedSourceEvidenceVersion                  *int    `json:"supportedSourceEvidenceVersion"`
	SupportedSchemaVersion                          *int    `json:"supportedSchemaVersion"`
	SupportedMonthlyCountExceptionDefinitionVersion *string `json:"supportedMonthlyCountExceptionDefinitionVersion"`
}

func (h *Handler) publishBatchEligibilitySchedule(w http.ResponseWriter, r *http.Request) {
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
	sid, e := pathID(r, "scheduleId")
	if e != nil {
		fail(w, r, e)
		return
	}
	var body batchEligibilityPublishRequest
	if !decode(w, r, 8192, &body, "reasonCode") {
		return
	}
	head, e := parseOptionalID(body.ExpectedHeadID)
	if e != nil || head != expected {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, e := h.Service.PublishBatchEligibilitySchedule(r.Context(), rc, application.PublishBatchEligibilitySchedule{ScheduleID: sid, ExpectedHeadID: head, ReasonCode: body.ReasonCode, Key: key, SupportedSourceEvidenceVersion: body.SupportedSourceEvidenceVersion,
		SupportedSchemaVersion: body.SupportedSchemaVersion, SupportedMonthlyCountExceptionDefinitionVersion: body.SupportedMonthlyCountExceptionDefinitionVersion})
	if e != nil {
		fail(w, r, e)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"scheduleId": out.ScheduleID.String(), "publicationId": out.PublicationID.String()})
}

type batchEligibilityPreviewRequest struct {
	ScheduleID      string  `json:"scheduleId"`
	PayerID         *string `json:"payerId"`
	BatchPeriodFrom string  `json:"batchPeriodFrom"`
	BatchPeriodTo   string  `json:"batchPeriodTo"`
	DomainCode      string  `json:"domainCode"`
	Invoices        []struct {
		InvoiceDate         string `json:"invoiceDate"`
		Class               string `json:"class"`
		ClassificationKnown bool   `json:"classificationKnown"`
	} `json:"invoices"`
}

func (h *Handler) previewBatchEligibility(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body batchEligibilityPreviewRequest
	if !decode(w, r, 128*1024, &body, "scheduleId", "batchPeriodFrom", "batchPeriodTo", "domainCode", "invoices") {
		return
	}
	sid, e := uuid.Parse(body.ScheduleID)
	if e != nil || sid == uuid.Nil || !application.BatchCivilDate(body.BatchPeriodFrom) || !application.BatchCivilDate(body.BatchPeriodTo) || body.BatchPeriodFrom > body.BatchPeriodTo || !application.ValidBatchEligibilityDomain(body.DomainCode) || len(body.Invoices) > 100 {
		fail(w, r, application.ErrInvalid)
		return
	}
	payer, e := parseOptionalID(body.PayerID)
	if e != nil {
		fail(w, r, e)
		return
	}
	d, e := h.Service.PreviewBatchEligibilitySchedule(r.Context(), rc, sid, payer, body.BatchPeriodFrom, body.DomainCode)
	if e != nil {
		fail(w, r, e)
		return
	}
	results := make([]map[string]any, 0, len(body.Invoices))
	for _, v := range body.Invoices {
		x := application.EvaluateBatchEligibility(d, body.BatchPeriodFrom, body.BatchPeriodTo, v.InvoiceDate, v.Class, v.ClassificationKnown)
		results = append(results, map[string]any{"eligible": x.Eligible, "code": nullable(x.Code), "matchedExceptionId": id(x.MatchedExceptionID)})
	}
	respond(w, 200, map[string]any{"origin": d.Origin, "grouping": d.Grouping, "results": results})
}
func (h *Handler) batchEligibilityActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	v, e := h.Service.GetBatchEligibilityActivation(r.Context(), rc)
	if e != nil {
		fail(w, r, e)
		return
	}
	if v == nil {
		respond(w, 200, map[string]any{"active": false, "activation": nil})
		return
	}
	respond(w, 200, map[string]any{"active": true, "activation": map[string]any{"activationId": v.ActivationID.String(), "checkedPublicationId": v.PublicationID.String()}})
}

type batchEligibilityActivationRequest struct {
	ExpectedPublicationID string `json:"expectedPublicationId"`
	ReviewFingerprint     string `json:"reviewFingerprint"`
	AcknowledgementCode   string `json:"acknowledgementCode"`
	ReasonCode            string `json:"reasonCode"`
}

func activationPublication(w http.ResponseWriter, r *http.Request, body batchEligibilityActivationRequest) (uuid.UUID, bool) {
	id, e := uuid.Parse(body.ExpectedPublicationID)
	if e != nil || id == uuid.Nil {
		fail(w, r, application.ErrInvalid)
		return uuid.Nil, false
	}
	return id, true
}
func (h *Handler) previewBatchEligibilityActivation(w http.ResponseWriter, r *http.Request) {
	rc, ok := h.auth(w, r, false, false)
	if !ok {
		return
	}
	var body batchEligibilityActivationRequest
	if !decode(w, r, 8192, &body, "expectedPublicationId") {
		return
	}
	pub, ok := activationPublication(w, r, body)
	if !ok {
		return
	}
	v, e := h.Service.PreviewBatchEligibilityActivation(r.Context(), rc, pub)
	if e != nil {
		fail(w, r, e)
		return
	}
	respond(w, 200, map[string]any{"ready": v.Ready, "active": v.Active, "blockers": v.Blockers, "checkedPublicationId": v.CheckedPublicationID.String(), "reviewFingerprint": v.ReviewFingerprint, "validatorVersion": v.ValidatorVersion, "ruleCount": v.RuleCount, "groupingEnabledCount": v.GroupingEnabledCount, "newGateAcknowledgementCode": application.BatchEligibilityAcknowledgement})
}
func (h *Handler) activateBatchEligibility(w http.ResponseWriter, r *http.Request) {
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
	var body batchEligibilityActivationRequest
	if !decode(w, r, 8192, &body, "expectedPublicationId", "reviewFingerprint", "acknowledgementCode", "reasonCode") {
		return
	}
	pub, ok := activationPublication(w, r, body)
	if !ok {
		return
	}
	if expected != pub {
		fail(w, r, application.ErrInvalid)
		return
	}
	out, e := h.Service.ActivateBatchEligibility(r.Context(), rc, application.ActivateBatchEligibility{ExpectedPublicationID: pub, ReviewFingerprint: body.ReviewFingerprint, AcknowledgementCode: body.AcknowledgementCode, ReasonCode: body.ReasonCode, Key: key})
	if e != nil {
		fail(w, r, e)
		return
	}
	if out.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	respond(w, 201, map[string]any{"activationId": out.ActivationID.String(), "publicationId": out.PublicationID.String()})
}
