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

var _ application.FinanceActivationRepository = (*PublicationRepository)(nil)

func (r *PublicationRepository) ListFinanceActivations(ctx context.Context, rc identity.RequestContext) ([]application.FinanceActivationRecord, error) {
	out := []application.FinanceActivationRecord{}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := sqlcgen.New(tx).HealthFinancePolicyListFinanceActivations(ctx, rc.TenantID)
		if e != nil {
			return e
		}
		for _, row := range rows {
			out = append(out, application.FinanceActivationRecord{ActivationID: row.ID, FieldKey: domain.Key(row.FieldKey), CurrencySelector: row.CurrencySelector, CheckedScheduleRevisionID: row.CheckedScheduleID, CreatedAt: row.CreatedAt})
		}
		return nil
	})
	return out, err
}

func (r *PublicationRepository) previewFinanceActivationTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, in application.FinanceActivationPreviewInput) (application.FinanceActivationPreview, error) {
	_, activationErr := sqlcgen.New(tx).HealthFinancePolicyGetFinanceActivation(ctx, sqlcgen.HealthFinancePolicyGetFinanceActivationParams{TenantID: rc.TenantID, FieldKey: string(in.FieldKey), CurrencySelector: in.CurrencySelector})
	if activationErr != nil && !errors.Is(activationErr, pgx.ErrNoRows) {
		return application.FinanceActivationPreview{}, activationErr
	}
	active := activationErr == nil
	snapshot, err := sqlcgen.New(tx).HealthFinancePolicyFinanceActivationSnapshot(ctx, rc.TenantID)
	if err != nil {
		return application.FinanceActivationPreview{}, err
	}
	if snapshot.ScheduleID != in.ExpectedHeadID.String() {
		return application.FinanceActivationPreview{}, application.ErrStale
	}
	view, _, err := loadSchedule(ctx, tx, rc.TenantID, in.ExpectedHeadID)
	if err != nil {
		return application.FinanceActivationPreview{}, err
	}
	if !view.Published {
		return application.FinanceActivationPreview{}, domain.ErrConfiguration
	}
	for _, rec := range view.Schedule.Records {
		if rec.Scope == domain.Payer {
			if e := payerCurrent(ctx, tx, rc.TenantID, rec.PayerID); e != nil {
				if !errors.Is(e, application.ErrInvalid) {
					return application.FinanceActivationPreview{}, e
				}
				return application.FinanceActivationPreview{FinanceActivationTuple: in.FinanceActivationTuple, CheckedScheduleRevisionID: in.ExpectedHeadID, Active: active, Blockers: []string{"payer_invalid"}, ValidatorVersion: application.FinanceActivationValidatorVersion}, nil
			}
		}
	}
	var rows []struct {
		admissionSetting
		Scalar *string `json:"scalar"`
	}
	if err := json.Unmarshal([]byte(snapshot.LegacySettings), &rows); err != nil {
		return application.FinanceActivationPreview{}, domain.ErrConfiguration
	}
	projected := make([]application.ActivationBillingRow, 0, len(rows))
	for _, row := range rows {
		projected = append(projected, application.ActivationBillingRow{RawSetting: application.RawSetting{
			TenantID: rc.TenantID, Key: row.Key, ValueJSON: row.Raw, IsSensitive: row.Sensitive,
			RowVersion: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}, Scalar: row.Scalar})
	}
	out, err := application.ProveFinanceActivation(rc.TenantID, in, view.Schedule, projected)
	out.Active = active
	return out, err
}

func (r *PublicationRepository) PreviewFinanceActivation(ctx context.Context, rc identity.RequestContext, in application.FinanceActivationPreviewInput) (application.FinanceActivationPreview, error) {
	var out application.FinanceActivationPreview
	if !in.Valid() || in.ExpectedHeadID == uuid.Nil {
		return out, application.ErrInvalid
	}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		out, e = r.previewFinanceActivationTx(ctx, tx, rc, in)
		return e
	})
	return out, err
}

func (r *PublicationRepository) ActivateFinanceField(ctx context.Context, rc identity.RequestContext, in application.ActivateFinanceFieldCommand) (application.CommandResult, error) {
	var out application.CommandResult
	if !in.Valid() || in.ExpectedHeadID == uuid.Nil || !common(in.Key, in.ReasonCode) || len(in.ReviewFingerprint) != 64 {
		return out, application.ErrInvalid
	}
	type intent struct {
		FieldKey                      domain.Key
		CurrencySelector              string
		ExpectedHeadID                uuid.UUID
		ReviewFingerprint, ReasonCode string
	}
	kh, rh, err := hashCommand("finance_field.activate", in.Key, intent{in.FieldKey, in.CurrencySelector, in.ExpectedHeadID, in.ReviewFingerprint, in.ReasonCode})
	if err != nil {
		return out, err
	}
	err = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		if e := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		prior, e := receipt(ctx, tx, rc, "finance_field.activate", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		_, e = sqlcgen.New(tx).HealthFinancePolicyGetFinanceActivation(ctx, sqlcgen.HealthFinancePolicyGetFinanceActivationParams{TenantID: rc.TenantID, FieldKey: string(in.FieldKey), CurrencySelector: in.CurrencySelector})
		if e == nil {
			return application.ErrFinanceAlreadyActive
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		preview, e := r.previewFinanceActivationTx(ctx, tx, rc, in.FinanceActivationPreviewInput)
		if e != nil {
			return e
		}
		if !preview.Ready {
			return application.ErrFinanceActivationBlocked
		}
		if preview.ReviewFingerprint != in.ReviewFingerprint {
			return application.ErrFinanceReviewStale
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
		version, created, updated := sourceIdentity(preview.LegacySource)
		datePartitions, ok := policyBoundedInt32(preview.CoverageDatePartitions, 1, 2001)
		if !ok {
			return application.ErrFinanceActivationBlocked
		}
		payerContexts, ok := policyBoundedInt32(preview.CoveragePayerContexts, 1, 1001)
		if !ok {
			return application.ErrFinanceActivationBlocked
		}
		e = sqlcgen.New(tx).HealthFinancePolicyInsertFinanceActivation(ctx, sqlcgen.HealthFinancePolicyInsertFinanceActivationParams{
			ID: id, TenantID: rc.TenantID, FieldKey: string(in.FieldKey), CurrencySelector: in.CurrencySelector, CheckedScheduleID: in.ExpectedHeadID,
			ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, ReasonCode: in.ReasonCode, ValidatorVersion: application.FinanceActivationValidatorVersion,
			LegacySourceStatus: string(preview.LegacySource.Status), LegacyNormalizedValue: preview.LegacyValue, LegacyRowVersion: version, LegacyCreatedAt: created, LegacyUpdatedAt: updated,
			CoverageDatePartitions: datePartitions, CoveragePayerContexts: payerContexts, ReviewFingerprint: preview.ReviewFingerprint,
		})
		if e != nil {
			return e
		}
		out.ActivationID, out.HeadRevisionID = id, in.ExpectedHeadID
		if e = r.audit(ctx, tx, rc, "health_finance_policy.finance_field.activate", "health_finance_policy.finance_activation", in.ReasonCode, id, map[string]any{
			"activation_id": id.String(), "field_key": string(in.FieldKey), "currency_selector": in.CurrencySelector, "checked_schedule_id": in.ExpectedHeadID.String(),
			"validator_version": application.FinanceActivationValidatorVersion, "source_status": string(preview.LegacySource.Status),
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
		return putReceipt(ctx, tx, rc, "finance_field.activate", kh, rh, out)
	})
	return out, err
}
