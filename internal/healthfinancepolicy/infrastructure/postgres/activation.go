package postgres

import (
	"context"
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

var _ application.ActivationRepository = (*PublicationRepository)(nil)

func (r *PublicationRepository) ListInvoiceActivations(ctx context.Context, rc identity.RequestContext) ([]application.ActivationRecord, error) {
	out := []application.ActivationRecord{}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := sqlcgen.New(tx).HealthFinancePolicyListInvoiceActivations(ctx, rc.TenantID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, application.ActivationRecord{ActivationID: row.ID, FieldKey: domain.Key(row.FieldKey), CurrencySelector: row.CurrencySelector, CheckedScheduleRevisionID: row.CheckedScheduleID, CreatedAt: row.CreatedAt})
		}
		return nil
	})
	return out, err
}

func activationRows(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]application.ActivationBillingRow, error) {
	keys := []string{
		string(domain.AllocationTolerance), string(domain.InvoiceRequiresImage), string(domain.BatchMinInvoices),
		string(domain.BatchMaxInvoices), string(domain.BatchDecisionThreshold),
		string(domain.SettlementCheckerThreshold), string(domain.ReimbursementDuplicateWindowDays),
	}
	rows, err := sqlcgen.New(tx).HealthFinancePolicyActivationLegacyRows(ctx, sqlcgen.HealthFinancePolicyActivationLegacyRowsParams{TenantID: tenant, SettingKeys: keys})
	if err != nil {
		return nil, err
	}
	out := []application.ActivationBillingRow{}
	for _, row := range rows {
		item := application.ActivationBillingRow{RawSetting: application.RawSetting{TenantID: row.TenantID, Key: row.SettingKey, ValueJSON: []byte(row.RawValueJson), IsSensitive: row.IsSensitive, RowVersion: row.RowVersion, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}}
		isNull, ok := row.ScalarIsNull.(bool)
		if !ok {
			return nil, domain.ErrConfiguration
		}
		if !isNull {
			item.Scalar = &row.ScalarValue
		}
		out = append(out, item)
	}
	return out, nil
}

func (r *PublicationRepository) previewActivationTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, in application.ActivationPreviewInput) (application.ActivationPreview, error) {
	current, _, err := head(ctx, tx, rc.TenantID)
	if err != nil {
		return application.ActivationPreview{}, err
	}
	if current != in.ExpectedHeadID {
		return application.ActivationPreview{}, application.ErrStale
	}
	if current == uuid.Nil {
		return application.ActivationPreview{}, application.ErrNotFound
	}
	view, _, err := loadSchedule(ctx, tx, rc.TenantID, current)
	if err != nil {
		return application.ActivationPreview{}, err
	}
	if !view.Published {
		return application.ActivationPreview{}, domain.ErrConfiguration
	}
	for _, rec := range view.Schedule.Records {
		if rec.Scope == domain.Payer {
			if err = payerCurrent(ctx, tx, rc.TenantID, rec.PayerID); err != nil {
				if !errors.Is(err, application.ErrInvalid) {
					return application.ActivationPreview{}, err
				}
				return application.ActivationPreview{ActivationTuple: in.ActivationTuple, CheckedScheduleRevisionID: current, Blockers: []string{"payer_invalid"}}, nil
			}
		}
	}
	rows, err := activationRows(ctx, tx, rc.TenantID)
	if err != nil {
		return application.ActivationPreview{}, err
	}
	return application.ProveInvoiceActivation(rc.TenantID, in, view.Schedule, rows)
}

func (r *PublicationRepository) PreviewInvoiceActivation(ctx context.Context, rc identity.RequestContext, in application.ActivationPreviewInput) (application.ActivationPreview, error) {
	var out application.ActivationPreview
	if !in.Valid() || in.ExpectedHeadID == uuid.Nil {
		return out, application.ErrInvalid
	}
	err := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		out, e = r.previewActivationTx(ctx, tx, rc, in)
		return e
	})
	return out, err
}

func (r *PublicationRepository) ActivateInvoiceField(ctx context.Context, rc identity.RequestContext, in application.ActivateInvoiceFieldCommand) (application.CommandResult, error) {
	var out application.CommandResult
	if !in.Valid() || in.ExpectedHeadID == uuid.Nil || !common(in.Key, in.ReasonCode) || len(in.ReviewFingerprint) != 64 {
		return out, application.ErrInvalid
	}
	type intent struct {
		FieldKey                           domain.Key
		CurrencySelector, CheckingCurrency string
		ExpectedHeadID                     uuid.UUID
		ReviewFingerprint, ReasonCode      string
	}
	kh, rh, err := hashCommand("invoice.activate", in.Key, intent{in.FieldKey, in.CurrencySelector, in.CheckingCurrency, in.ExpectedHeadID, in.ReviewFingerprint, in.ReasonCode})
	if err != nil {
		return out, err
	}
	err = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		if err := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); err != nil {
			return err
		}
		prior, err := receipt(ctx, tx, rc, "invoice.activate", kh, rh)
		if err != nil {
			return err
		}
		if prior != nil {
			out = *prior
			return nil
		}
		_, err = sqlcgen.New(tx).HealthFinancePolicyGetInvoiceActivation(ctx, sqlcgen.HealthFinancePolicyGetInvoiceActivationParams{TenantID: rc.TenantID, FieldKey: string(in.FieldKey), CurrencySelector: in.CurrencySelector})
		if err == nil {
			return application.ErrAlreadyActive
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		preview, err := r.previewActivationTx(ctx, tx, rc, in.ActivationPreviewInput)
		if err != nil {
			return err
		}
		if !preview.Ready {
			return application.ErrActivationBlocked
		}
		if preview.ReviewFingerprint != in.ReviewFingerprint {
			return application.ErrReviewStale
		}
		// The immutable activation schema permits at most 2002 civil partitions
		// and 1001 payer contexts; check before narrowing Go ints to SQL ints.
		if preview.CoverageDatePartitions < 1 || preview.CoverageDatePartitions > 2002 ||
			preview.CoveragePayerContexts < 1 || preview.CoveragePayerContexts > 1001 {
			return application.ErrActivationBlocked
		}
		view, authors, err := loadSchedule(ctx, tx, rc.TenantID, in.ExpectedHeadID)
		if err != nil {
			return err
		}
		if view.AuthorID == rc.Principal.ActorID {
			return application.ErrMakerCheckerSame
		}
		for _, author := range authors {
			if author == rc.Principal.ActorID {
				return application.ErrMakerCheckerSame
			}
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		var version *int64
		var created, updated *time.Time
		if preview.LegacySource.Status == application.ValidLegacy {
			version = &preview.LegacySource.RowVersion
			created = &preview.LegacySource.CreatedAt
			updated = &preview.LegacySource.UpdatedAt
		}
		err = sqlcgen.New(tx).HealthFinancePolicyInsertInvoiceActivation(ctx, sqlcgen.HealthFinancePolicyInsertInvoiceActivationParams{
			ID: id, TenantID: rc.TenantID, FieldKey: string(in.FieldKey), CurrencySelector: in.CurrencySelector, CheckedScheduleID: in.ExpectedHeadID,
			ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, ReasonCode: in.ReasonCode,
			ValidatorVersion: application.ActivationValidatorVersion, LegacySourceStatus: string(preview.LegacySource.Status),
			LegacyNormalizedValue: preview.LegacyValue, LegacyRowVersion: version, LegacyCreatedAt: created, LegacyUpdatedAt: updated,
			CoverageDatePartitions: int32(preview.CoverageDatePartitions), CoveragePayerContexts: int32(preview.CoveragePayerContexts),
			ReviewFingerprint: preview.ReviewFingerprint,
		})
		if err != nil {
			return err
		}
		out.ActivationID = id
		out.HeadRevisionID = in.ExpectedHeadID
		if err = r.audit(ctx, tx, rc, "health_finance_policy.invoice.activate", "health_finance_policy.invoice_activation", in.ReasonCode, id, map[string]any{
			"activation_id": id.String(), "field_key": string(in.FieldKey), "currency_selector": in.CurrencySelector,
			"checked_schedule_id": in.ExpectedHeadID.String(), "validator_version": application.ActivationValidatorVersion,
			"source_status": string(preview.LegacySource.Status), "coverage_date_partitions": preview.CoverageDatePartitions,
			"coverage_payer_contexts": preview.CoveragePayerContexts,
		}); err != nil {
			return err
		}
		if err = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyPublish); err != nil {
			return err
		}
		if err = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); err != nil {
			return err
		}
		return putReceipt(ctx, tx, rc, "invoice.activate", kh, rh, out)
	})
	return out, err
}
