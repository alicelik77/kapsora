package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

var _ application.BatchEligibilityProofRecorder = (*PublicationRepository)(nil)

// Only the financial decision/member identifiers and allocated claim/version
// identifiers enter this hash. Case identity, type, source and versions are
// deliberately excluded: hashing low-entropy clinical labels would leak them.
func batchEligibilitySafeHash(p application.BatchEligibilityProof) (string, error) {
	type safeSource struct {
		ClaimID   uuid.UUID
		VersionNo int
	}
	type safeMember struct {
		InvoiceID         uuid.UUID
		InvoiceRowVersion int64
		InvoiceDate       string
		ExceptionID       *uuid.UUID
		Claims            []safeSource
	}
	members := make([]safeMember, 0, len(p.Members))
	for _, m := range p.Members {
		v := safeMember{m.InvoiceID, m.InvoiceRowVersion, m.InvoiceDate.Format("2006-01-02"), m.ExceptionID, make([]safeSource, 0, len(m.Sources))}
		for _, s := range m.Sources {
			v.Claims = append(v.Claims, safeSource{s.ClaimID, s.ClaimVersionNo})
		}
		sort.Slice(v.Claims, func(i, j int) bool {
			if v.Claims[i].ClaimID == v.Claims[j].ClaimID {
				return v.Claims[i].VersionNo < v.Claims[j].VersionNo
			}
			return v.Claims[i].ClaimID.String() < v.Claims[j].ClaimID.String()
		})
		members = append(members, v)
	}
	sort.Slice(members, func(i, j int) bool { return members[i].InvoiceID.String() < members[j].InvoiceID.String() })
	body, e := json.Marshal(struct {
		TenantID, BatchID                               uuid.UUID
		Consumer                                        string
		BatchRowVersion                                 int64
		ActivationID, PublicationID, ScheduleID, RuleID uuid.UUID
		PeriodFrom, PeriodTo, Origin, Grouping          string
		Members                                         []safeMember
	}{p.TenantID, p.BatchID, p.Consumer, p.BatchRowVersion, p.Decision.ActivationID, p.Decision.PublicationID, p.Decision.ScheduleID, p.Decision.RuleID, p.PeriodFrom.Format("2006-01-02"), p.PeriodTo.Format("2006-01-02"), p.Decision.Origin, p.Decision.Grouping, members})
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func (r *PublicationRepository) RecordBatchEligibility(ctx context.Context, tx pgx.Tx, p application.BatchEligibilityProof) (application.BatchEligibilityProofResult, error) {
	var out application.BatchEligibilityProofResult
	if tx == nil || !p.Decision.Active || p.TenantID == uuid.Nil || p.BatchID == uuid.Nil || p.Decision.ActivationID == uuid.Nil || p.Decision.PublicationID == uuid.Nil || p.Decision.ScheduleID == uuid.Nil || p.BatchRowVersion < 1 || len(p.Members) > 5000 || p.PeriodFrom.Format("2006-01-02") > p.PeriodTo.Format("2006-01-02") {
		return out, application.ErrInvalid
	}
	if p.Consumer != "membership.put" && p.Consumer != "batch.submit" {
		return out, application.ErrInvalid
	}
	if !application.BatchCivilDate(p.PeriodFrom.Format("2006-01-02")) || !application.BatchCivilDate(p.PeriodTo.Format("2006-01-02")) {
		return out, application.ErrInvalid
	}
	sources := 0
	for _, m := range p.Members {
		if len(m.Sources) > 100000-sources {
			return out, application.ErrInvalid
		}
		sources += len(m.Sources)
	}
	memberCount, ok := policyBoundedInt32(len(p.Members), 0, 5000)
	if !ok {
		return out, application.ErrInvalid
	}
	sourceCount, ok := policyBoundedInt32(sources, 0, 100000)
	if !ok {
		return out, application.ErrInvalid
	}
	hash, e := batchEligibilitySafeHash(p)
	if e != nil {
		return out, e
	}
	id, e := uuid.NewV7()
	if e != nil {
		return out, e
	}
	q := sqlcgen.New(tx)
	e = q.HealthFinancePolicyBatchEligibilityInsertDecision(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertDecisionParams{
		ID: id, TenantID: p.TenantID, BatchID: p.BatchID, Consumer: p.Consumer, BatchRowVersion: p.BatchRowVersion,
		ActivationID: p.Decision.ActivationID, PublicationID: p.Decision.PublicationID, ScheduleID: p.Decision.ScheduleID, RuleID: nullID(p.Decision.RuleID),
		PeriodFrom: pgtype.Date{Time: p.PeriodFrom, Valid: true}, PeriodTo: pgtype.Date{Time: p.PeriodTo, Valid: true},
		Origin: p.Decision.Origin, Grouping: p.Decision.Grouping, MemberCount: memberCount, SourceCount: sourceCount, ProofHash: hash,
	})
	if e != nil {
		return out, e
	}
	for _, m := range p.Members {
		if m.InvoiceID == uuid.Nil || m.InvoiceRowVersion < 1 || !application.BatchCivilDate(m.InvoiceDate.Format("2006-01-02")) {
			return out, application.ErrInvalid
		}
		var exception uuid.NullUUID
		if m.ExceptionID != nil {
			exception = nullID(*m.ExceptionID)
		}
		e = q.HealthFinancePolicyBatchEligibilityInsertMember(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertMemberParams{
			TenantID: p.TenantID, DecisionID: id, InvoiceID: m.InvoiceID, InvoiceRowVersion: m.InvoiceRowVersion,
			InvoiceDate: pgtype.Date{Time: m.InvoiceDate, Valid: true}, ExceptionID: exception,
		})
		if e != nil {
			return out, e
		}
		for _, s := range m.Sources {
			if s.ClaimVersionNo < 1 || s.ClaimVersionNo > math.MaxInt32 {
				return out, application.ErrInvalid
			}
			e = q.HealthFinancePolicyBatchEligibilityInsertSource(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityInsertSourceParams{
				TenantID: p.TenantID, DecisionID: id, InvoiceID: m.InvoiceID, ClaimID: s.ClaimID, ClaimVersionNo: int32(s.ClaimVersionNo),
				ClaimRowVersion: s.ClaimRowVersion, CaseID: s.CaseID, CaseRowVersion: s.CaseRowVersion, CaseType: s.CaseType,
				SourceID: s.SourceID, SourceType: s.SourceType, SourceRowVersion: s.SourceRowVersion,
			})
			if e != nil {
				return out, e
			}
		}
	}
	e = q.HealthFinancePolicyBatchEligibilitySealDecision(ctx, sqlcgen.HealthFinancePolicyBatchEligibilitySealDecisionParams{TenantID: p.TenantID, ID: id})
	if e != nil {
		return out, e
	}
	return application.BatchEligibilityProofResult{DecisionID: id, ProofHash: hash}, nil
}
