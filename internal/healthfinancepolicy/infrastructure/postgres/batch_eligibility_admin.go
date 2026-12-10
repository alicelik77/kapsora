package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

var _ application.BatchEligibilityAdministration = (*PublicationRepository)(nil)

func batchDate(raw string) pgtype.Date {
	d, _ := time.Parse("2006-01-02", raw)
	return pgtype.Date{Time: d, Valid: true}
}
func batchOptionalDate(raw *string) pgtype.Date {
	if raw == nil {
		return pgtype.Date{}
	}
	return batchDate(*raw)
}

func batchEligibilityHead(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (application.BatchEligibilityHead, error) {
	var h application.BatchEligibilityHead
	row, err := sqlcgen.New(tx).HealthFinancePolicyBatchEligibilityHead(ctx, tenant)
	if err != nil {
		return h, err
	}
	if row.PublicationID.Valid {
		h.PublicationID = row.PublicationID.UUID
	}
	if row.ScheduleID.Valid {
		h.ScheduleID = row.ScheduleID.UUID
	}
	h.Active = row.Active
	return h, nil
}
func (r *PublicationRepository) GetBatchEligibilityHead(ctx context.Context, rc identity.RequestContext) (application.BatchEligibilityHead, error) {
	var out application.BatchEligibilityHead
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = batchEligibilityHead(ctx, tx, rc.TenantID)
		return err
	})
	return out, e
}
func readBatchEligibilitySchedule(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (application.BatchEligibilitySchedule, error) {
	var out application.BatchEligibilitySchedule
	row, e := sqlcgen.New(tx).HealthFinancePolicyBatchEligibilityScheduleDetail(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityScheduleDetailParams{TenantID: tenant, ID: id})
	if errors.Is(e, pgx.ErrNoRows) {
		return out, application.ErrNotFound
	}
	if e != nil {
		return out, e
	}
	if !row.Sealed {
		return out, application.ErrBatchEligibilityConfiguration
	}
	out.ID = row.ID
	out.SchemaVersion = int(row.SchemaVersion)
	out.AuthorID = row.AuthorID
	out.ReasonCode = row.ReasonCode
	out.CreatedAt = row.CreatedAt
	out.Published = row.Published
	if e = json.Unmarshal(row.SourceEvidence, &out.SourceEvidence); e != nil {
		return out, application.ErrBatchEligibilityConfiguration
	}
	ruleIDs := make(map[uuid.UUID]struct{}, int(row.RuleCount))
	if row.BasePublicationID.Valid {
		out.BasePublicationID = row.BasePublicationID.UUID
	}
	out.Rules, e = loadBatchEligibilityRules(ctx, tx, tenant, id)
	if e != nil {
		return out, e
	}
	if len(out.Rules) != int(row.RuleCount) {
		return out, application.ErrBatchEligibilityConfiguration
	}
	for _, rule := range out.Rules {
		ruleIDs[rule.RuleID] = struct{}{}
	}
	out.SourceEvidence, e = application.CanonicalSourceEvidence(out.SourceEvidence, ruleIDs)
	if e != nil {
		return out, application.ErrBatchEligibilityConfiguration
	}
	if out.SourceEvidence == nil {
		out.SourceEvidence = []application.SourceEvidence{}
	}
	out.SourceCoverage = application.SourceCoverage(out.SourceEvidence)
	return out, nil
}
func (r *PublicationRepository) ReadBatchEligibilitySchedule(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (application.BatchEligibilitySchedule, error) {
	var out application.BatchEligibilitySchedule
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = readBatchEligibilitySchedule(ctx, tx, rc.TenantID, id)
		return err
	})
	return out, e
}
func (r *PublicationRepository) PreviewBatchEligibilitySchedule(ctx context.Context, rc identity.RequestContext, id, payer uuid.UUID, day, domain string) (application.BatchEligibilityDecision, error) {
	var out application.BatchEligibilityDecision
	if id == uuid.Nil || !application.BatchCivilDate(day) || !application.ValidBatchEligibilityDomain(domain) {
		return out, application.ErrInvalid
	}
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		if payer != uuid.Nil {
			if err := payerCurrent(ctx, tx, rc.TenantID, payer); err != nil {
				if errors.Is(err, application.ErrInvalid) {
					return application.ErrNotFound
				}
				return err
			}
		}
		s, err := readBatchEligibilitySchedule(ctx, tx, rc.TenantID, id)
		if err != nil {
			return err
		}
		rule, origin, err := application.SelectBatchEligibilityRule(s.Rules, payer, day)
		if err != nil {
			return err
		}
		out = application.BatchEligibilityDecision{Active: true, ScheduleID: id, RuleID: rule.RuleID, BusinessDate: day, Origin: origin, Grouping: rule.Grouping, CarryOvers: rule.CarryOvers, MonthlyCountException: rule.MonthlyCountException}
		if domain != "HEALTH" && out.Grouping == application.BatchGroupingHealthCaseType {
			out.Grouping = application.BatchGroupingNone
		}
		return nil
	})
	return out, e
}
func (r *PublicationRepository) ListBatchEligibilitySchedules(ctx context.Context, rc identity.RequestContext, before uuid.UUID, limit int) (application.Page[application.BatchEligibilityScheduleSummary], error) {
	out := application.Page[application.BatchEligibilityScheduleSummary]{Items: []application.BatchEligibilityScheduleSummary{}}
	pageSize, e := policyPageSize(limit)
	if e != nil {
		return out, e
	}
	e = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := sqlcgen.New(tx).HealthFinancePolicyBatchEligibilityListSchedules(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityListSchedulesParams{TenantID: rc.TenantID, BeforeID: nullID(before), PageSize: pageSize})
		if e != nil {
			return e
		}
		for _, row := range rows {
			item := application.BatchEligibilityScheduleSummary{ID: row.ID, AuthorID: row.AuthorID, RuleCount: int(row.RuleCount), CreatedAt: row.CreatedAt, Published: row.Published}
			if row.BasePublicationID.Valid {
				item.BasePublicationID = row.BasePublicationID.UUID
			}
			out.Items = append(out.Items, item)
		}
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
			out.NextCursor = out.Items[len(out.Items)-1].ID
		}
		return nil
	})
	return out, e
}
func batchEligibilityReceipt(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, op string, kh, rh [32]byte) (*application.BatchEligibilityAdminResult, error) {
	row, e := sqlcgen.New(tx).HealthFinancePolicyBatchEligibilityGetReceipt(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityGetReceiptParams{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID, OperationCode: op, KeyHash: kh[:]})
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(row.RequestHash, rh[:]) {
		return nil, application.ErrKeyReused
	}
	var out application.BatchEligibilityAdminResult
	if e = json.Unmarshal(row.ResultBody, &out); e != nil {
		return nil, e
	}
	out.Replayed = true
	return &out, nil
}
func putBatchEligibilityReceipt(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, op string, kh, rh [32]byte, out application.BatchEligibilityAdminResult) error {
	b, e := json.Marshal(out)
	if e != nil {
		return e
	}
	return sqlcgen.New(tx).HealthFinancePolicyBatchEligibilityInsertReceipt(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertReceiptParams{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, OperationCode: op, KeyHash: kh[:], RequestHash: rh[:], ResultBody: b})
}
func requireBatchEligibilityWriter(ctx context.Context, tx pgx.Tx, tenant, headSchedule uuid.UUID, targetSchema int, supportedSchema *int, supportedDefinition *string) error {
	baseSchema := int32(1)
	if headSchedule != uuid.Nil {
		var err error
		baseSchema, err = sqlcgen.New(tx).HealthFinancePolicyBatchEligibilityScheduleSchemaVersion(ctx,
			sqlcgen.HealthFinancePolicyBatchEligibilityScheduleSchemaVersionParams{TenantID: tenant, ID: headSchedule})
		if err != nil {
			return err
		}
	}
	if baseSchema != 1 && baseSchema != 2 {
		return application.ErrBatchEligibilityConfiguration
	}
	if (baseSchema == 2 || targetSchema == 2) && !application.SupportsMonthlyBatchEligibility(supportedSchema, supportedDefinition) {
		return application.ErrBatchEligibilityWriterUnsupported
	}
	return nil
}
func (r *PublicationRepository) CreateBatchEligibilitySchedule(ctx context.Context, rc identity.RequestContext, in application.CreateBatchEligibilitySchedule) (application.BatchEligibilityAdminResult, error) {
	var out application.BatchEligibilityAdminResult
	if e := application.ValidateBatchEligibilityRules(in.Rules); e != nil {
		return out, e
	}
	if !application.ValidSourceEvidenceVersion(in.SupportedSourceEvidenceVersion) || len(in.SourceEvidence) > 0 && !application.SourceEvidenceAcknowledged(in.SupportedSourceEvidenceVersion) {
		return out, application.ErrInvalid
	}
	ruleIDs := make(map[uuid.UUID]struct{}, len(in.Rules))
	for _, rule := range in.Rules {
		if rule.RuleID == uuid.Nil {
			continue
		}
		if !application.SourceEvidenceAcknowledged(in.SupportedSourceEvidenceVersion) {
			return out, application.ErrInvalid
		}
		if _, exists := ruleIDs[rule.RuleID]; exists {
			return out, application.ErrInvalid
		}
		ruleIDs[rule.RuleID] = struct{}{}
	}
	var err error
	in.SourceEvidence, err = application.CanonicalSourceEvidence(in.SourceEvidence, ruleIDs)
	if err != nil {
		return out, err
	}
	for i := range in.Rules {
		if in.Rules[i].MonthlyCountException != nil {
			v := application.CanonicalMonthlyCountException(*in.Rules[i].MonthlyCountException)
			in.Rules[i].MonthlyCountException = &v
		}
	}
	ruleCount, ok := policyBoundedInt32(len(in.Rules), 0, 100)
	if !ok {
		return out, application.ErrInvalid
	}
	schemaVersion := int32(1)
	for _, rule := range in.Rules {
		if rule.MonthlyCountException != nil {
			schemaVersion = 2
			break
		}
	}
	kh, rh, e := hashCommand("batch_eligibility.schedule.create", in.Key, struct {
		Head                                            uuid.UUID
		Reason                                          string
		Rules                                           []application.BatchEligibilityRule
		SupportedSchemaVersion                          *int                         `json:"SupportedSchemaVersion,omitempty"`
		SupportedMonthlyCountExceptionDefinitionVersion *string                      `json:"SupportedMonthlyCountExceptionDefinitionVersion,omitempty"`
		SourceEvidence                                  []application.SourceEvidence `json:"SourceEvidence,omitempty"`
		SupportedSourceEvidenceVersion                  *int                         `json:"SupportedSourceEvidenceVersion,omitempty"`
	}{in.ExpectedHeadID, in.ReasonCode, in.Rules, in.SupportedSchemaVersion, in.SupportedMonthlyCountExceptionDefinitionVersion, in.SourceEvidence, in.SupportedSourceEvidenceVersion})
	if e != nil {
		return out, e
	}
	e = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyDraft, func(ctx context.Context, tx pgx.Tx) error {
		if e := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		prior, e := batchEligibilityReceipt(ctx, tx, rc, "schedule.create", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		h, e := batchEligibilityHead(ctx, tx, rc.TenantID)
		if e != nil {
			return e
		}
		if h.PublicationID != in.ExpectedHeadID {
			return application.ErrStale
		}
		if e = requireBatchEligibilityWriter(ctx, tx, rc.TenantID, h.ScheduleID, int(schemaVersion), in.SupportedSchemaVersion, in.SupportedMonthlyCountExceptionDefinitionVersion); e != nil {
			return e
		}
		if h.ScheduleID != uuid.Nil {
			hasEvidence, err := sqlcgen.New(tx).HealthFinancePolicyBatchEligibilityScheduleHasSourceEvidence(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityScheduleHasSourceEvidenceParams{TenantID: rc.TenantID, ID: h.ScheduleID})
			if err != nil {
				return err
			}
			if hasEvidence && !application.SourceEvidenceAcknowledged(in.SupportedSourceEvidenceVersion) {
				return application.ErrBatchEligibilityWriterUnsupported
			}
		}
		for _, rule := range in.Rules {
			if rule.PayerID != nil {
				if e = payerCurrent(ctx, tx, rc.TenantID, *rule.PayerID); e != nil {
					return e
				}
			}
		}
		id, e := uuid.NewV7()
		if e != nil {
			return e
		}
		q := sqlcgen.New(tx)
		// Supplied rule IDs are request-local links. Persist fresh IDs so a clone
		// cannot collide with a globally unique rule in another schedule.
		persistedRuleIDs := make([]uuid.UUID, len(in.Rules))
		requestedToPersisted := make(map[uuid.UUID]uuid.UUID, len(in.Rules))
		for i, rule := range in.Rules {
			persistedRuleIDs[i], e = uuid.NewV7()
			if e != nil {
				return e
			}
			if rule.RuleID != uuid.Nil {
				requestedToPersisted[rule.RuleID] = persistedRuleIDs[i]
			}
		}
		persistedEvidence := append([]application.SourceEvidence(nil), in.SourceEvidence...)
		for i := range persistedEvidence {
			id, ok := requestedToPersisted[*persistedEvidence[i].RuleID]
			if !ok {
				return application.ErrInvalid
			}
			persistedEvidence[i].RuleID = &id
		}
		evidence, err := json.Marshal(persistedEvidence)
		if err != nil {
			return err
		}
		if len(in.SourceEvidence) == 0 {
			evidence = []byte("[]")
		}
		e = q.HealthFinancePolicyBatchEligibilityInsertSchedule(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertScheduleParams{ID: id, TenantID: rc.TenantID, AuthorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, BasePublicationID: nullID(in.ExpectedHeadID), ReasonCode: in.ReasonCode, RuleCount: ruleCount, SchemaVersion: schemaVersion, SourceEvidence: evidence})
		if e != nil {
			return e
		}
		for i, rule := range in.Rules {
			ordinal, ok := policyBoundedInt32(i, 0, 99)
			if !ok {
				return application.ErrInvalid
			}
			exceptionCount, ok := policyBoundedInt32(len(rule.CarryOvers), 0, 100)
			if !ok {
				return application.ErrInvalid
			}
			ruleID := persistedRuleIDs[i]
			var payer uuid.NullUUID
			if rule.PayerID != nil {
				payer = nullID(*rule.PayerID)
			}
			e = q.HealthFinancePolicyBatchEligibilityInsertRule(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertRuleParams{ID: ruleID, TenantID: rc.TenantID, ScheduleID: id, Ordinal: ordinal, PayerID: payer, EffectiveFrom: batchDate(rule.EffectiveFrom), EffectiveTo: batchOptionalDate(rule.EffectiveTo), Grouping: rule.Grouping, ExceptionCount: exceptionCount})
			if e != nil {
				return e
			}
			for j, x := range rule.CarryOvers {
				exceptionOrdinal, ok := policyBoundedInt32(j, 0, 99)
				if !ok {
					return application.ErrInvalid
				}
				exceptionID, e := uuid.NewV7()
				if e != nil {
					return e
				}
				e = q.HealthFinancePolicyBatchEligibilityInsertException(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertExceptionParams{ID: exceptionID, TenantID: rc.TenantID, RuleID: ruleID, Ordinal: exceptionOrdinal, SourceFrom: batchDate(x.SourceFrom), SourceTo: batchDate(x.SourceTo), TargetFrom: batchDate(x.TargetFrom), TargetTo: batchDate(x.TargetTo)})
				if e != nil {
					return e
				}
			}
			if rule.MonthlyCountException != nil {
				v := application.CanonicalMonthlyCountException(*rule.MonthlyCountException)
				threshold, ok := policyBoundedInt32(v.ThresholdExclusive, 1, 5000)
				if !ok {
					return application.ErrBatchEligibilityConfiguration
				}
				e = q.HealthFinancePolicyMonthlyCountInsertException(ctx, sqlcgen.HealthFinancePolicyMonthlyCountInsertExceptionParams{
					TenantID: rc.TenantID, RuleID: ruleID, ScheduleID: id, DefinitionVersion: v.DefinitionVersion,
					DateBasis: v.DateBasis, Cohort: v.Cohort, PopulationGrouping: v.PopulationGrouping, Statuses: v.Statuses,
					CountMode: v.CountMode, PopulationTiming: v.PopulationTiming, SourceRelation: v.SourceRelation,
					MemberMode: v.MemberMode, ThresholdExclusive: threshold, Waive: v.Waive})
				if e != nil {
					return e
				}
			}
		}
		e = q.HealthFinancePolicyBatchEligibilitySealSchedule(ctx, sqlcgen.HealthFinancePolicyBatchEligibilitySealScheduleParams{TenantID: rc.TenantID, ID: id})
		if e != nil {
			return e
		}
		out.ScheduleID = id
		if e = r.audit(ctx, tx, rc, "health_finance_policy.batch_eligibility.schedule.create", "health_finance_policy.batch_eligibility_schedule", in.ReasonCode, id, map[string]any{"schedule_id": id.String(), "rule_count": len(in.Rules)}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyDraft); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		return putBatchEligibilityReceipt(ctx, tx, rc, "schedule.create", kh, rh, out)
	})
	return out, e
}
func (r *PublicationRepository) PublishBatchEligibilitySchedule(ctx context.Context, rc identity.RequestContext, in application.PublishBatchEligibilitySchedule) (application.BatchEligibilityAdminResult, error) {
	var out application.BatchEligibilityAdminResult
	if !application.ValidSourceEvidenceVersion(in.SupportedSourceEvidenceVersion) {
		return out, application.ErrInvalid
	}
	kh, rh, e := hashCommand("batch_eligibility.schedule.publish", in.Key, struct {
		ID, Head                                        uuid.UUID
		Reason                                          string
		SupportedSchemaVersion                          *int    `json:"SupportedSchemaVersion,omitempty"`
		SupportedMonthlyCountExceptionDefinitionVersion *string `json:"SupportedMonthlyCountExceptionDefinitionVersion,omitempty"`
		SupportedSourceEvidenceVersion                  *int    `json:"SupportedSourceEvidenceVersion,omitempty"`
	}{in.ScheduleID, in.ExpectedHeadID, in.ReasonCode, in.SupportedSchemaVersion, in.SupportedMonthlyCountExceptionDefinitionVersion, in.SupportedSourceEvidenceVersion})
	if e != nil {
		return out, e
	}
	e = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		if e := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		prior, e := batchEligibilityReceipt(ctx, tx, rc, "schedule.publish", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		h, e := batchEligibilityHead(ctx, tx, rc.TenantID)
		if e != nil {
			return e
		}
		if h.PublicationID != in.ExpectedHeadID {
			return application.ErrStale
		}
		s, e := readBatchEligibilitySchedule(ctx, tx, rc.TenantID, in.ScheduleID)
		if e != nil {
			return e
		}
		if s.Published {
			return application.ErrStale
		}
		if s.BasePublicationID != in.ExpectedHeadID {
			return application.ErrStale
		}
		if e = requireBatchEligibilityWriter(ctx, tx, rc.TenantID, h.ScheduleID, s.SchemaVersion, in.SupportedSchemaVersion, in.SupportedMonthlyCountExceptionDefinitionVersion); e != nil {
			return e
		}
		if len(s.SourceEvidence) > 0 && !application.SourceEvidenceAcknowledged(in.SupportedSourceEvidenceVersion) {
			return application.ErrBatchEligibilityWriterUnsupported
		}
		if s.AuthorID == rc.Principal.ActorID {
			return application.ErrMakerCheckerSame
		}
		for _, rule := range s.Rules {
			if rule.PayerID != nil {
				if e = payerCurrent(ctx, tx, rc.TenantID, *rule.PayerID); e != nil {
					return e
				}
			}
		}
		id, e := uuid.NewV7()
		if e != nil {
			return e
		}
		q := sqlcgen.New(tx)
		e = q.HealthFinancePolicyBatchEligibilityInsertPublication(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertPublicationParams{ID: id, TenantID: rc.TenantID, ScheduleID: s.ID, PreviousPublicationID: nullID(h.PublicationID), PublishedBy: rc.Principal.ActorID, MembershipID: rc.MembershipID, ReasonCode: in.ReasonCode})
		if e != nil {
			return e
		}
		e = q.HealthFinancePolicyBatchEligibilityUpsertHead(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityUpsertHeadParams{TenantID: rc.TenantID, PublicationID: id})
		if e != nil {
			return e
		}
		out.ScheduleID = s.ID
		out.PublicationID = id
		if e = r.audit(ctx, tx, rc, "health_finance_policy.batch_eligibility.schedule.publish", "health_finance_policy.batch_eligibility_publication", in.ReasonCode, id, map[string]any{"publication_id": id.String(), "schedule_id": s.ID.String(), "rule_count": len(s.Rules)}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyPublish); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		return putBatchEligibilityReceipt(ctx, tx, rc, "schedule.publish", kh, rh, out)
	})
	return out, e
}
func batchEligibilityPreviewTx(ctx context.Context, tx pgx.Tx, tenant, publication uuid.UUID) (application.BatchEligibilityActivationPreview, error) {
	var out application.BatchEligibilityActivationPreview
	h, e := batchEligibilityHead(ctx, tx, tenant)
	if e != nil {
		return out, e
	}
	out.CheckedPublicationID = publication
	out.Active = h.Active
	out.ValidatorVersion = application.BatchEligibilityValidatorVersion
	out.Blockers = []string{}
	if h.PublicationID != publication {
		return out, application.ErrStale
	}
	s, e := readBatchEligibilitySchedule(ctx, tx, tenant, h.ScheduleID)
	if e != nil {
		return out, e
	}
	if !s.Published {
		return out, application.ErrBatchEligibilityConfiguration
	}
	for _, rule := range s.Rules {
		if rule.PayerID != nil {
			if e = payerCurrent(ctx, tx, tenant, *rule.PayerID); e != nil {
				if errors.Is(e, application.ErrInvalid) {
					out.Blockers = append(out.Blockers, "payer_invalid")
					continue
				}
				return out, e
			}
		}
		if rule.Grouping == application.BatchGroupingHealthCaseType {
			out.GroupingEnabledCount++
		}
	}
	out.RuleCount = len(s.Rules)
	out.Ready = len(out.Blockers) == 0
	// Generated identifiers bind this review to the exact immutable publication;
	// the normalized content is included so a corrupt schedule cannot retain a
	// formerly valid fingerprint.
	body, e := json.Marshal(struct {
		TenantID, PublicationID uuid.UUID
		Rules                   []application.BatchEligibilityRule
		Version                 string
	}{tenant, publication, s.Rules, application.BatchEligibilityValidatorVersion})
	if e != nil {
		return out, e
	}
	sum := sha256.Sum256(body)
	out.ReviewFingerprint = hex.EncodeToString(sum[:])
	return out, nil
}
func (r *PublicationRepository) PreviewBatchEligibilityActivation(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (application.BatchEligibilityActivationPreview, error) {
	var out application.BatchEligibilityActivationPreview
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = batchEligibilityPreviewTx(ctx, tx, rc.TenantID, id)
		return err
	})
	return out, e
}
func (r *PublicationRepository) GetBatchEligibilityActivation(ctx context.Context, rc identity.RequestContext) (*application.BatchEligibilityAdminResult, error) {
	var out *application.BatchEligibilityAdminResult
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		row, err := sqlcgen.New(tx).HealthFinancePolicyBatchEligibilityGetActivation(ctx, rc.TenantID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out = &application.BatchEligibilityAdminResult{ActivationID: row.ID, PublicationID: row.CheckedPublicationID}
		return nil
	})
	return out, e
}
func (r *PublicationRepository) ActivateBatchEligibility(ctx context.Context, rc identity.RequestContext, in application.ActivateBatchEligibility) (application.BatchEligibilityAdminResult, error) {
	var out application.BatchEligibilityAdminResult
	kh, rh, e := hashCommand("batch_eligibility.activate", in.Key, struct {
		Pub                      uuid.UUID
		Fingerprint, Ack, Reason string
	}{in.ExpectedPublicationID, in.ReviewFingerprint, in.AcknowledgementCode, in.ReasonCode})
	if e != nil {
		return out, e
	}
	e = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		if e := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		prior, e := batchEligibilityReceipt(ctx, tx, rc, "eligibility.activate", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		p, e := batchEligibilityPreviewTx(ctx, tx, rc.TenantID, in.ExpectedPublicationID)
		if e != nil {
			return e
		}
		if p.Active {
			return application.ErrBatchEligibilityAlreadyActive
		}
		if !p.Ready {
			return application.ErrBatchEligibilityActivationBlocked
		}
		if p.ReviewFingerprint != in.ReviewFingerprint {
			return application.ErrBatchEligibilityReviewStale
		}
		q := sqlcgen.New(tx)
		author, err := q.HealthFinancePolicyBatchEligibilityGetPublicationAuthor(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityGetPublicationAuthorParams{TenantID: rc.TenantID, ID: in.ExpectedPublicationID})
		if err != nil {
			return err
		}
		if author == rc.Principal.ActorID {
			return application.ErrMakerCheckerSame
		}
		id, e := uuid.NewV7()
		if e != nil {
			return e
		}
		e = q.HealthFinancePolicyBatchEligibilityInsertActivation(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertActivationParams{ID: id, TenantID: rc.TenantID, CheckedPublicationID: in.ExpectedPublicationID, ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, AcknowledgementCode: in.AcknowledgementCode, ReviewFingerprint: in.ReviewFingerprint, ReasonCode: in.ReasonCode})
		if e != nil {
			return e
		}
		out.ActivationID = id
		out.PublicationID = in.ExpectedPublicationID
		if e = r.audit(ctx, tx, rc, "health_finance_policy.batch_eligibility.activate", "health_finance_policy.batch_eligibility_activation", in.ReasonCode, id, map[string]any{"activation_id": id.String(), "publication_id": in.ExpectedPublicationID.String(), "validator_version": application.BatchEligibilityValidatorVersion, "acknowledgement_code": in.AcknowledgementCode}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyPublish); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		return putBatchEligibilityReceipt(ctx, tx, rc, "eligibility.activate", kh, rh, out)
	})
	return out, e
}
