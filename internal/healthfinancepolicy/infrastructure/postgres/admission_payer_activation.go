package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

var _ application.AdmissionPayerActivationRepository = (*PublicationRepository)(nil)

func (r *PublicationRepository) GetAdmissionPayerActivation(ctx context.Context, rc identity.RequestContext) (*application.AdmissionPayerActivationRecord, error) {
	var out *application.AdmissionPayerActivationRecord
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		row, e := sqlcgen.New(tx).HealthFinancePolicyGetAdmissionPayerActivation(ctx, rc.TenantID)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		out = &application.AdmissionPayerActivationRecord{ActivationID: row.ID, BaseActivationID: row.BaseActivationID, CheckedScheduleRevisionID: row.CheckedScheduleID, TenantZone: row.TenantZone, ContextVersion: row.ContextVersion, CreatedAt: row.CreatedAt}
		return nil
	})
	return out, err
}

func (r *PublicationRepository) previewAdmissionPayerActivationTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, in application.AdmissionPayerActivationPreviewInput) (application.AdmissionPayerActivationPreview, error) {
	current, _, err := head(ctx, tx, rc.TenantID)
	if err != nil {
		return application.AdmissionPayerActivationPreview{}, err
	}
	if current != in.ExpectedHeadID {
		return application.AdmissionPayerActivationPreview{}, application.ErrStale
	}
	view, _, err := loadSchedule(ctx, tx, rc.TenantID, current)
	if err != nil {
		return application.AdmissionPayerActivationPreview{}, err
	}
	if !view.Published {
		return application.AdmissionPayerActivationPreview{}, domain.ErrConfiguration
	}
	base, e := sqlcgen.New(tx).HealthFinancePolicyGetAdmissionActivation(ctx, rc.TenantID)
	if errors.Is(e, pgx.ErrNoRows) {
		return application.AdmissionPayerActivationPreview{CheckedScheduleRevisionID: current, ContextVersion: application.AdmissionPayerContextVersion, Blockers: []string{"base_admission_inactive"}}, nil
	}
	if e != nil {
		return application.AdmissionPayerActivationPreview{}, e
	}
	preview, e := application.ProveAdmissionPayerActivation(rc.TenantID, in, application.AdmissionActivationRecord{ActivationID: base.ID, CheckedScheduleRevisionID: base.CheckedScheduleID, TenantZone: base.TenantZone, DateBasis: base.DateBasis, DateTransitionAck: base.DateTransitionAck, CreatedAt: base.CreatedAt}, view.Schedule)
	if e != nil {
		return preview, e
	}
	if base.DateBasis != application.AdmissionDateBasis || base.DateTransitionAck != application.AdmissionDateTransitionAck {
		preview.Blockers = append(preview.Blockers, "base_admission_invalid")
		preview.Ready = false
		preview.ReviewFingerprint = ""
	}
	zone, e := sqlcgen.New(tx).HealthFinancePolicyAdmissionRuntimeSnapshot(ctx, rc.TenantID)
	if e != nil {
		return preview, e
	}
	if zone.TenantZone != base.TenantZone {
		preview.Blockers = append(preview.Blockers, "zone_changed")
		preview.Ready = false
		preview.ReviewFingerprint = ""
	}
	for _, rec := range view.Schedule.Records {
		if rec.Scope == domain.Payer {
			if e = payerCurrent(ctx, tx, rc.TenantID, rec.PayerID); e != nil {
				if !errors.Is(e, application.ErrInvalid) {
					return preview, e
				}
				preview.Blockers = append(preview.Blockers, "payer_invalid")
				preview.Ready = false
				preview.ReviewFingerprint = ""
				break
			}
		}
	}
	if zone.PayerActivationID != "" {
		preview.Blockers = append(preview.Blockers, "already_active")
		preview.Ready = false
		preview.ReviewFingerprint = ""
	}
	return preview, nil
}

func (r *PublicationRepository) PreviewAdmissionPayerActivation(ctx context.Context, rc identity.RequestContext, in application.AdmissionPayerActivationPreviewInput) (application.AdmissionPayerActivationPreview, error) {
	var out application.AdmissionPayerActivationPreview
	if in.ExpectedHeadID == uuid.Nil {
		return out, application.ErrInvalid
	}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		out, e = r.previewAdmissionPayerActivationTx(ctx, tx, rc, in)
		return e
	})
	return out, err
}

func (r *PublicationRepository) ActivateAdmissionPayer(ctx context.Context, rc identity.RequestContext, in application.ActivateAdmissionPayerCommand) (application.CommandResult, error) {
	var out application.CommandResult
	if in.ExpectedHeadID == uuid.Nil || !common(in.Key, in.ReasonCode) || len(in.ReviewFingerprint) != 64 || in.TenantZone == "" || in.ContextVersion != application.AdmissionPayerContextVersion {
		return out, application.ErrInvalid
	}
	type intent struct {
		ExpectedHeadID                                            uuid.UUID
		ReviewFingerprint, TenantZone, ContextVersion, ReasonCode string
	}
	kh, rh, e := hashCommand("admission_payer.activate", in.Key, intent{in.ExpectedHeadID, in.ReviewFingerprint, in.TenantZone, in.ContextVersion, in.ReasonCode})
	if e != nil {
		return out, e
	}
	e = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		if e := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		prior, e := receipt(ctx, tx, rc, "admission_payer.activate", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		_, e = sqlcgen.New(tx).HealthFinancePolicyGetAdmissionPayerActivation(ctx, rc.TenantID)
		if e == nil {
			return application.ErrAdmissionPayerAlreadyActive
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		preview, e := r.previewAdmissionPayerActivationTx(ctx, tx, rc, in.AdmissionPayerActivationPreviewInput)
		if e != nil {
			return e
		}
		if !preview.Ready {
			return application.ErrAdmissionPayerActivationBlocked
		}
		if preview.ReviewFingerprint != in.ReviewFingerprint || preview.TenantZone != in.TenantZone {
			return application.ErrAdmissionPayerReviewStale
		}
		view, authors, e := loadSchedule(ctx, tx, rc.TenantID, in.ExpectedHeadID)
		if e != nil {
			return e
		}
		if view.AuthorID == rc.Principal.ActorID {
			return application.ErrMakerCheckerSame
		}
		for _, author := range authors {
			if author == rc.Principal.ActorID {
				return application.ErrMakerCheckerSame
			}
		}
		id, e := uuid.NewV7()
		if e != nil {
			return e
		}
		days, ok := policyBoundedInt32(preview.CoverageDatePartitions, 1, 2001)
		if !ok {
			return application.ErrAdmissionPayerActivationBlocked
		}
		payers, ok := policyBoundedInt32(preview.CoveragePayerContexts, 1, 1001)
		if !ok {
			return application.ErrAdmissionPayerActivationBlocked
		}
		e = sqlcgen.New(tx).HealthFinancePolicyInsertAdmissionPayerActivation(ctx, sqlcgen.HealthFinancePolicyInsertAdmissionPayerActivationParams{ID: id, TenantID: rc.TenantID, BaseActivationID: preview.BaseActivationID, CheckedScheduleID: in.ExpectedHeadID, TenantZone: in.TenantZone, ContextVersion: in.ContextVersion, ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, ReasonCode: in.ReasonCode, ValidatorVersion: application.AdmissionPayerActivationValidatorVersion, CoverageDatePartitions: days, CoveragePayerContexts: payers, ReviewFingerprint: preview.ReviewFingerprint})
		if e != nil {
			return e
		}
		out.ActivationID = id
		out.HeadRevisionID = in.ExpectedHeadID
		if e = r.audit(ctx, tx, rc, "health_finance_policy.admission_payer.activate", "health_finance_policy.admission_payer_activation", in.ReasonCode, id, map[string]any{"activation_id": id.String(), "base_activation_id": preview.BaseActivationID.String(), "checked_schedule_id": in.ExpectedHeadID.String(), "tenant_zone": in.TenantZone, "context_version": in.ContextVersion, "coverage_date_partitions": days, "coverage_payer_contexts": payers}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyPublish); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		return putReceipt(ctx, tx, rc, "admission_payer.activate", kh, rh, out)
	})
	return out, e
}
