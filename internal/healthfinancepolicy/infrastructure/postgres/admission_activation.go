package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

var _ application.AdmissionActivationRepository = (*PublicationRepository)(nil)

func (r *PublicationRepository) GetAdmissionActivation(ctx context.Context, rc identity.RequestContext) (*application.AdmissionActivationRecord, error) {
	var out *application.AdmissionActivationRecord
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		row, e := sqlcgen.New(tx).HealthFinancePolicyGetAdmissionActivation(ctx, rc.TenantID)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		out = &application.AdmissionActivationRecord{ActivationID: row.ID, CheckedScheduleRevisionID: row.CheckedScheduleID, TenantZone: row.TenantZone, DateBasis: row.DateBasis, DateTransitionAck: row.DateTransitionAck, CreatedAt: row.CreatedAt}
		return nil
	})
	return out, err
}

func (r *PublicationRepository) previewAdmissionActivationTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, in application.AdmissionActivationPreviewInput) (application.AdmissionActivationPreview, error) {
	snapshot, err := sqlcgen.New(tx).HealthFinancePolicyAdmissionActivationSnapshot(ctx, rc.TenantID)
	if err != nil {
		return application.AdmissionActivationPreview{}, err
	}
	if snapshot.ScheduleID != in.ExpectedHeadID.String() {
		return application.AdmissionActivationPreview{}, application.ErrStale
	}
	view, _, err := loadSchedule(ctx, tx, rc.TenantID, in.ExpectedHeadID)
	if err != nil {
		return application.AdmissionActivationPreview{}, err
	}
	if !view.Published {
		return application.AdmissionActivationPreview{}, domain.ErrConfiguration
	}
	for _, rec := range view.Schedule.Records {
		if application.IsPayerAdmissionRecord(rec) {
			return application.AdmissionActivationPreview{CheckedScheduleRevisionID: in.ExpectedHeadID,
				Blockers:        []string{"payer_admission_requires_separate_activation"},
				LegacyDateBasis: application.AdmissionLegacyDateBasis, DateBasis: application.AdmissionDateBasis,
				TenantZone: snapshot.TenantZone}, nil
		}
		if rec.Scope == domain.Payer {
			if err = payerCurrent(ctx, tx, rc.TenantID, rec.PayerID); err != nil {
				if !errors.Is(err, application.ErrInvalid) {
					return application.AdmissionActivationPreview{}, err
				}
				zone := snapshot.TenantZone
				if !application.AdmissionZoneSupported(zone) {
					zone = ""
				}
				return application.AdmissionActivationPreview{CheckedScheduleRevisionID: in.ExpectedHeadID, Blockers: []string{"payer_invalid"}, LegacyDateBasis: application.AdmissionLegacyDateBasis, DateBasis: application.AdmissionDateBasis, TenantZone: zone}, nil
			}
		}
	}
	var rows []struct {
		admissionSetting
		Scalar *string `json:"scalar"`
	}
	if err = json.Unmarshal([]byte(snapshot.LegacySettings), &rows); err != nil {
		return application.AdmissionActivationPreview{}, domain.ErrConfiguration
	}
	raw := make([]application.AdmissionActivationRow, 0, len(rows))
	for _, row := range rows {
		raw = append(raw, application.AdmissionActivationRow{RawSetting: application.RawSetting{TenantID: rc.TenantID, Key: row.Key, ValueJSON: row.Raw, IsSensitive: row.Sensitive, RowVersion: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, Scalar: row.Scalar})
	}
	return application.ProveAdmissionActivation(rc.TenantID, in, snapshot.TenantZone, view.Schedule, raw)
}

func (r *PublicationRepository) PreviewAdmissionActivation(ctx context.Context, rc identity.RequestContext, in application.AdmissionActivationPreviewInput) (application.AdmissionActivationPreview, error) {
	var out application.AdmissionActivationPreview
	if in.ExpectedHeadID == uuid.Nil {
		return out, application.ErrInvalid
	}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		out, e = r.previewAdmissionActivationTx(ctx, tx, rc, in)
		return e
	})
	return out, err
}

func (r *PublicationRepository) ActivateAdmission(ctx context.Context, rc identity.RequestContext, in application.ActivateAdmissionCommand) (application.CommandResult, error) {
	var out application.CommandResult
	if in.ExpectedHeadID == uuid.Nil || !common(in.Key, in.ReasonCode) || len(in.ReviewFingerprint) != 64 || in.TenantZone == "" || in.DateBasis != application.AdmissionDateBasis || in.DateTransitionAck != application.AdmissionDateTransitionAck {
		return out, application.ErrInvalid
	}
	type intent struct {
		ExpectedHeadID                                                          uuid.UUID
		ReviewFingerprint, TenantZone, DateBasis, DateTransitionAck, ReasonCode string
	}
	kh, rh, err := hashCommand("admission.activate", in.Key, intent{in.ExpectedHeadID, in.ReviewFingerprint, in.TenantZone, in.DateBasis, in.DateTransitionAck, in.ReasonCode})
	if err != nil {
		return out, err
	}
	err = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		if e := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		prior, e := receipt(ctx, tx, rc, "admission.activate", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		_, e = sqlcgen.New(tx).HealthFinancePolicyGetAdmissionActivation(ctx, rc.TenantID)
		if e == nil {
			return application.ErrAdmissionAlreadyActive
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		preview, e := r.previewAdmissionActivationTx(ctx, tx, rc, in.AdmissionActivationPreviewInput)
		if e != nil {
			return e
		}
		if !preview.Ready {
			return application.ErrAdmissionActivationBlocked
		}
		if preview.ReviewFingerprint != in.ReviewFingerprint || preview.TenantZone != in.TenantZone {
			return application.ErrAdmissionReviewStale
		}
		if preview.LegacyBackdateDays == nil || preview.LegacyFutureDays == nil {
			return application.ErrAdmissionActivationBlocked
		}
		backdate, ok := policyBoundedInt32(*preview.LegacyBackdateDays, 0, 3650)
		if !ok {
			return application.ErrAdmissionActivationBlocked
		}
		future, ok := policyBoundedInt32(*preview.LegacyFutureDays, 0, 3650)
		if !ok {
			return application.ErrAdmissionActivationBlocked
		}
		partitions, ok := policyBoundedInt32(preview.CoverageDatePartitions, 1, 2001)
		if !ok {
			return application.ErrAdmissionActivationBlocked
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
		bv, bc, bu := sourceIdentity(preview.BackdateSource)
		fv, fc, fu := sourceIdentity(preview.FutureSource)
		e = sqlcgen.New(tx).HealthFinancePolicyInsertAdmissionActivation(ctx, sqlcgen.HealthFinancePolicyInsertAdmissionActivationParams{
			ID: id, TenantID: rc.TenantID, CheckedScheduleID: in.ExpectedHeadID, TenantZone: in.TenantZone, DateBasis: in.DateBasis, DateTransitionAck: in.DateTransitionAck,
			ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, ReasonCode: in.ReasonCode, ValidatorVersion: application.AdmissionActivationValidatorVersion,
			BackdateSourceStatus: string(preview.BackdateSource.Status), BackdateNormalizedValue: backdate, BackdateRowVersion: bv, BackdateCreatedAt: bc, BackdateUpdatedAt: bu,
			FutureSourceStatus: string(preview.FutureSource.Status), FutureNormalizedValue: future, FutureRowVersion: fv, FutureCreatedAt: fc, FutureUpdatedAt: fu,
			CoverageDatePartitions: partitions, ReviewFingerprint: preview.ReviewFingerprint,
		})
		if e != nil {
			return e
		}
		out.ActivationID = id
		out.HeadRevisionID = in.ExpectedHeadID
		if e = r.audit(ctx, tx, rc, "health_finance_policy.admission.activate", "health_finance_policy.admission_activation", in.ReasonCode, id, map[string]any{"activation_id": id.String(), "checked_schedule_id": in.ExpectedHeadID.String(), "tenant_zone": in.TenantZone, "date_basis": in.DateBasis, "date_transition_ack": in.DateTransitionAck, "validator_version": application.AdmissionActivationValidatorVersion, "coverage_date_partitions": preview.CoverageDatePartitions}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyPublish); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		return putReceipt(ctx, tx, rc, "admission.activate", kh, rh, out)
	})
	return out, err
}

func sourceIdentity(s application.ActivationSource) (*int64, *time.Time, *time.Time) {
	if s.Status != application.ValidLegacy {
		return nil, nil, nil
	}
	return &s.RowVersion, &s.CreatedAt, &s.UpdatedAt
}
