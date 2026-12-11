package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

var _ application.BatchCountActivationRepository = (*PublicationRepository)(nil)

func (r *PublicationRepository) GetBatchCountActivation(ctx context.Context, rc identity.RequestContext) (*application.BatchCountActivationRecord, error) {
	var out *application.BatchCountActivationRecord
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		row, e := sqlcgen.New(tx).HealthFinancePolicyGetBatchCountActivation(ctx, rc.TenantID)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		out = &application.BatchCountActivationRecord{ActivationID: row.ID, CheckedScheduleRevisionID: row.CheckedScheduleID, CreatedAt: row.CreatedAt}
		return nil
	})
	return out, err
}

func (r *PublicationRepository) previewBatchCountActivationTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, in application.BatchCountActivationPreviewInput) (application.BatchCountActivationPreview, error) {
	_, activationErr := sqlcgen.New(tx).HealthFinancePolicyGetBatchCountActivation(ctx, rc.TenantID)
	if activationErr != nil && !errors.Is(activationErr, pgx.ErrNoRows) {
		return application.BatchCountActivationPreview{}, activationErr
	}
	active := activationErr == nil
	snapshot, err := sqlcgen.New(tx).HealthFinancePolicyBatchCountActivationSnapshot(ctx, rc.TenantID)
	if err != nil {
		return application.BatchCountActivationPreview{}, err
	}
	if snapshot.ScheduleID != in.ExpectedHeadID.String() {
		return application.BatchCountActivationPreview{}, application.ErrStale
	}
	view, _, err := loadSchedule(ctx, tx, rc.TenantID, in.ExpectedHeadID)
	if err != nil {
		return application.BatchCountActivationPreview{}, err
	}
	if !view.Published {
		return application.BatchCountActivationPreview{}, domain.ErrConfiguration
	}
	for _, rec := range view.Schedule.Records {
		if rec.Scope == domain.Payer {
			if err := payerCurrent(ctx, tx, rc.TenantID, rec.PayerID); err != nil {
				if !errors.Is(err, application.ErrInvalid) {
					return application.BatchCountActivationPreview{}, err
				}
				return application.BatchCountActivationPreview{CheckedScheduleRevisionID: in.ExpectedHeadID, Active: active, Blockers: []string{"payer_invalid"}, ValidatorVersion: application.BatchCountActivationValidatorVersion}, nil
			}
		}
	}
	var rows []struct {
		admissionSetting
		Scalar *string `json:"scalar"`
	}
	if err := json.Unmarshal([]byte(snapshot.LegacySettings), &rows); err != nil {
		return application.BatchCountActivationPreview{}, domain.ErrConfiguration
	}
	projected := make([]application.ActivationBillingRow, 0, len(rows))
	for _, row := range rows {
		projected = append(projected, application.ActivationBillingRow{RawSetting: application.RawSetting{
			TenantID: rc.TenantID, Key: row.Key, ValueJSON: row.Raw, IsSensitive: row.Sensitive,
			RowVersion: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}, Scalar: row.Scalar})
	}
	out, err := application.ProveBatchCountActivation(rc.TenantID, in, view.Schedule, projected)
	out.Active = active
	return out, err
}

func (r *PublicationRepository) PreviewBatchCountActivation(ctx context.Context, rc identity.RequestContext, in application.BatchCountActivationPreviewInput) (application.BatchCountActivationPreview, error) {
	var out application.BatchCountActivationPreview
	if in.ExpectedHeadID == uuid.Nil {
		return out, application.ErrInvalid
	}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		out, e = r.previewBatchCountActivationTx(ctx, tx, rc, in)
		return e
	})
	return out, err
}

func (r *PublicationRepository) ActivateBatchCounts(ctx context.Context, rc identity.RequestContext, in application.ActivateBatchCountsCommand) (application.CommandResult, error) {
	var out application.CommandResult
	if in.ExpectedHeadID == uuid.Nil || !common(in.Key, in.ReasonCode) || len(in.ReviewFingerprint) != 64 {
		return out, application.ErrInvalid
	}
	type intent struct {
		ExpectedHeadID                uuid.UUID
		ReviewFingerprint, ReasonCode string
	}
	kh, rh, err := hashCommand("batch_count.activate", in.Key, intent{in.ExpectedHeadID, in.ReviewFingerprint, in.ReasonCode})
	if err != nil {
		return out, err
	}
	err = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		if e := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		prior, e := receipt(ctx, tx, rc, "batch_count.activate", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		_, e = sqlcgen.New(tx).HealthFinancePolicyGetBatchCountActivation(ctx, rc.TenantID)
		if e == nil {
			return application.ErrBatchCountsAlreadyActive
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		preview, e := r.previewBatchCountActivationTx(ctx, tx, rc, in.BatchCountActivationPreviewInput)
		if e != nil {
			return e
		}
		if !preview.Ready {
			return application.ErrBatchCountActivationBlocked
		}
		if preview.ReviewFingerprint != in.ReviewFingerprint {
			return application.ErrBatchCountReviewStale
		}
		if preview.LegacyMinimum == nil || preview.LegacyMaximum == nil {
			return application.ErrBatchCountActivationBlocked
		}
		minimum, ok := policyBoundedInt32(*preview.LegacyMinimum, 1, 5000)
		if !ok {
			return application.ErrBatchCountActivationBlocked
		}
		maximum, ok := policyBoundedInt32(*preview.LegacyMaximum, 1, 5000)
		if !ok {
			return application.ErrBatchCountActivationBlocked
		}
		partitions, ok := policyBoundedInt32(preview.CoverageDatePartitions, 1, 2001)
		if !ok {
			return application.ErrBatchCountActivationBlocked
		}
		contexts, ok := policyBoundedInt32(preview.CoveragePayerContexts, 1, 1001)
		if !ok {
			return application.ErrBatchCountActivationBlocked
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
		mv, mc, mu := sourceIdentity(preview.MinimumSource)
		xv, xc, xu := sourceIdentity(preview.MaximumSource)
		e = sqlcgen.New(tx).HealthFinancePolicyInsertBatchCountActivation(ctx, sqlcgen.HealthFinancePolicyInsertBatchCountActivationParams{
			ID: id, TenantID: rc.TenantID, CheckedScheduleID: in.ExpectedHeadID, ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID,
			ReasonCode: in.ReasonCode, ValidatorVersion: application.BatchCountActivationValidatorVersion,
			MinimumSourceStatus: string(preview.MinimumSource.Status), MinimumNormalizedValue: minimum, MinimumRowVersion: mv, MinimumCreatedAt: mc, MinimumUpdatedAt: mu,
			MaximumSourceStatus: string(preview.MaximumSource.Status), MaximumNormalizedValue: maximum, MaximumRowVersion: xv, MaximumCreatedAt: xc, MaximumUpdatedAt: xu,
			CoverageDatePartitions: partitions, CoveragePayerContexts: contexts, ReviewFingerprint: preview.ReviewFingerprint,
		})
		if e != nil {
			return e
		}
		out.ActivationID, out.HeadRevisionID = id, in.ExpectedHeadID
		if e = r.audit(ctx, tx, rc, "health_finance_policy.batch_count.activate", "health_finance_policy.batch_count_activation", in.ReasonCode, id, map[string]any{
			"activation_id": id.String(), "checked_schedule_id": in.ExpectedHeadID.String(), "validator_version": application.BatchCountActivationValidatorVersion,
			"minimum_source_status": string(preview.MinimumSource.Status), "maximum_source_status": string(preview.MaximumSource.Status),
			"coverage_date_partitions": preview.CoverageDatePartitions, "coverage_payer_contexts": preview.CoveragePayerContexts,
		}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyPublish); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		return putReceipt(ctx, tx, rc, "batch_count.activate", kh, rh, out)
	})
	return out, err
}
