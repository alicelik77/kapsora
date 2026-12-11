package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

const AdmissionPayerActivationValidatorVersion = "admission-payer-activation-v1"

var (
	ErrAdmissionPayerAlreadyActive     = errors.New("healthfinancepolicy: admission payer context already active")
	ErrAdmissionPayerActivationBlocked = errors.New("healthfinancepolicy: admission payer activation blocked")
	ErrAdmissionPayerReviewStale       = errors.New("healthfinancepolicy: admission payer review stale")
)

type AdmissionPayerActivationPreviewInput struct{ ExpectedHeadID uuid.UUID }
type ActivateAdmissionPayerCommand struct {
	AdmissionPayerActivationPreviewInput
	ReviewFingerprint string
	TenantZone        string
	ContextVersion    string
	Key               string
	ReasonCode        string
}
type AdmissionPayerActivationPreview struct {
	CheckedScheduleRevisionID uuid.UUID
	BaseActivationID          uuid.UUID
	Ready                     bool
	Blockers                  []string
	TenantZone                string
	ContextVersion            string
	OutcomeParityProven       bool
	CoverageDatePartitions    int
	CoveragePayerContexts     int
	ReviewFingerprint         string
}
type AdmissionPayerActivationRecord struct {
	ActivationID              uuid.UUID
	BaseActivationID          uuid.UUID
	CheckedScheduleRevisionID uuid.UUID
	TenantZone                string
	ContextVersion            string
	CreatedAt                 time.Time
}
type AdmissionPayerActivationRepository interface {
	GetAdmissionPayerActivation(context.Context, identity.RequestContext) (*AdmissionPayerActivationRecord, error)
	PreviewAdmissionPayerActivation(context.Context, identity.RequestContext, AdmissionPayerActivationPreviewInput) (AdmissionPayerActivationPreview, error)
	ActivateAdmissionPayer(context.Context, identity.RequestContext, ActivateAdmissionPayerCommand) (CommandResult, error)
}

func (s *Service) payerActivationRepository() (AdmissionPayerActivationRepository, error) {
	r, ok := s.Repository.(AdmissionPayerActivationRepository)
	if !ok {
		return nil, ErrInvalid
	}
	return r, nil
}
func (s *Service) GetAdmissionPayerActivation(ctx context.Context, rc identity.RequestContext) (*AdmissionPayerActivationRecord, error) {
	r, e := s.payerActivationRepository()
	if e != nil {
		return nil, e
	}
	return r.GetAdmissionPayerActivation(ctx, rc)
}
func (s *Service) PreviewAdmissionPayerActivation(ctx context.Context, rc identity.RequestContext, in AdmissionPayerActivationPreviewInput) (AdmissionPayerActivationPreview, error) {
	if in.ExpectedHeadID == uuid.Nil {
		return AdmissionPayerActivationPreview{}, ErrInvalid
	}
	r, e := s.payerActivationRepository()
	if e != nil {
		return AdmissionPayerActivationPreview{}, e
	}
	return r.PreviewAdmissionPayerActivation(ctx, rc, in)
}
func (s *Service) ActivateAdmissionPayer(ctx context.Context, rc identity.RequestContext, in ActivateAdmissionPayerCommand) (CommandResult, error) {
	if in.ExpectedHeadID == uuid.Nil || !activationFingerprint.MatchString(in.ReviewFingerprint) || in.TenantZone == "" || in.ContextVersion != AdmissionPayerContextVersion || !validCommon(in.Key, in.ReasonCode) {
		return CommandResult{}, ErrInvalid
	}
	r, e := s.payerActivationRepository()
	if e != nil {
		return CommandResult{}, e
	}
	return r.ActivateAdmissionPayer(ctx, rc, in)
}

// ProveAdmissionPayerActivation checks supported content and each admission
// boundary for the tenant and every named payer. This is readiness, not outcome
// parity with the legacy UTC gate or the tenant-only active branch.
func ProveAdmissionPayerActivation(tenant uuid.UUID, in AdmissionPayerActivationPreviewInput, base AdmissionActivationRecord, head domain.Schedule) (AdmissionPayerActivationPreview, error) {
	out := AdmissionPayerActivationPreview{CheckedScheduleRevisionID: in.ExpectedHeadID, BaseActivationID: base.ActivationID, TenantZone: base.TenantZone, ContextVersion: AdmissionPayerContextVersion, Blockers: []string{}}
	if tenant == uuid.Nil || in.ExpectedHeadID == uuid.Nil || head.TenantID != tenant || head.RevisionID != in.ExpectedHeadID {
		return out, ErrInvalid
	}
	if base.ActivationID == uuid.Nil {
		out.Blockers = append(out.Blockers, "base_admission_inactive")
	}
	if !AdmissionZoneSupported(base.TenantZone) {
		out.Blockers = append(out.Blockers, "zone_invalid")
	}
	validated, e := domain.ValidateSchedule(head)
	if e != nil {
		out.Blockers = append(out.Blockers, "schedule_invalid")
		return out, nil
	}
	days := map[string]bool{"0001-01-01": true}
	payers := map[uuid.UUID]bool{uuid.Nil: true}
	for _, rec := range head.Records {
		if rec.Key != domain.BackdateDays && rec.Key != domain.FutureDays {
			continue
		}
		days[rec.From] = true
		if rec.To != "" {
			days[rec.To] = true
		}
		if rec.Scope == domain.Payer {
			payers[rec.PayerID] = true
		}
	}
	out.CoverageDatePartitions = len(days)
	out.CoveragePayerContexts = len(payers)
	if len(days) > 2001 || len(payers) > 1001 || len(days)*len(payers) > maxActivationProofCases {
		out.Blockers = append(out.Blockers, "coverage_too_complex")
		return out, nil
	}
	ordered := make([]string, 0, len(days))
	for day := range days {
		ordered = append(ordered, day)
	}
	sort.Strings(ordered)
	for _, day := range ordered {
		for payer := range payers {
			d, e := validated.Resolve(domain.Context{TenantID: tenant, PayerID: payer, BusinessDate: day}, domain.BackdateDays, domain.FutureDays)
			if e != nil || len(d) != 2 {
				out.Blockers = append(out.Blockers, "schedule_invalid")
				return out, nil
			}
		}
	}
	if len(out.Blockers) == 0 {
		out.Ready = true
		raw, _ := json.Marshal(struct {
			Tenant, Head, Base       uuid.UUID
			Zone, Version, Validator string
			Days, Payers             int
		}{tenant, in.ExpectedHeadID, base.ActivationID, base.TenantZone, AdmissionPayerContextVersion, AdmissionPayerActivationValidatorVersion, len(days), len(payers)})
		sum := sha256.Sum256(raw)
		out.ReviewFingerprint = hex.EncodeToString(sum[:])
	}
	return out, nil
}
