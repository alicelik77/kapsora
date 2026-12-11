package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

var _ application.MonthlyCountAdministration = (*PublicationRepository)(nil)

func (r *PublicationRepository) GetMonthlyCountActivation(ctx context.Context, rc identity.RequestContext) (*application.MonthlyCountActivation, error) {
	var out *application.MonthlyCountActivation
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		row, err := sqlcgen.New(tx).HealthFinancePolicyMonthlyCountActivation(ctx, rc.TenantID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out = &application.MonthlyCountActivation{ID: row.ID, CheckedCountScheduleID: row.CheckedCountScheduleID,
			CheckedCountActivationID: row.CheckedCountActivationID, CheckedEligibilityPublicationID: row.CheckedEligibilityPublicationID,
			CheckedEligibilityActivationID: row.CheckedEligibilityActivationID, CapturedZone: row.CapturedZone, CreatedAt: row.CreatedAt}
		return nil
	})
	return out, e
}

func monthlyCountActivationPreviewTx(ctx context.Context, tx pgx.Tx, tenant, expected uuid.UUID) (application.MonthlyCountActivationPreview, error) {
	out := application.MonthlyCountActivationPreview{CheckedEligibilityPublicationID: expected, ValidatorVersion: application.MonthlyCountDefinitionVersion, Blockers: []string{}}
	epoch, err := sqlcgen.New(tx).HealthFinancePolicyMonthlyCountCoupledEpoch(ctx, sqlcgen.HealthFinancePolicyMonthlyCountCoupledEpochParams{TenantID: tenant, PayerID: uuid.Nil})
	if err != nil {
		return out, err
	}
	out.Active = epoch.MonthlyActivationID.Valid
	out.CapturedZone = epoch.TenantZone
	if epoch.CountActivationID.Valid {
		out.CheckedCountActivationID = epoch.CountActivationID.UUID
	} else {
		out.Blockers = append(out.Blockers, "batch_count_inactive")
	}
	if epoch.CountScheduleID.Valid {
		out.CheckedCountScheduleID = epoch.CountScheduleID.UUID
	} else {
		out.Blockers = append(out.Blockers, "batch_count_unpublished")
	}
	if epoch.EligibilityActivationID.Valid {
		out.CheckedEligibilityActivationID = epoch.EligibilityActivationID.UUID
	} else {
		out.Blockers = append(out.Blockers, "batch_eligibility_inactive")
	}
	if !epoch.EligibilityPublicationID.Valid || epoch.EligibilityPublicationID.UUID != expected {
		return out, application.ErrStale
	}
	if !epoch.EligibilityScheduleID.Valid {
		out.Blockers = append(out.Blockers, "batch_eligibility_unpublished")
	}
	if !application.AdmissionZoneSupported(epoch.TenantZone) {
		out.Blockers = append(out.Blockers, "tenant_zone_invalid")
	}
	var rules []application.BatchEligibilityRule
	if epoch.EligibilityScheduleID.Valid {
		var version int32
		err = tx.QueryRow(ctx, `SELECT schema_version FROM platform.health_finance_policy_batch_eligibility_schedule WHERE tenant_id=$1 AND id=$2`, tenant, epoch.EligibilityScheduleID.UUID).Scan(&version)
		if err != nil {
			return out, err
		}
		if version != 2 {
			out.Blockers = append(out.Blockers, "schema_version_2_required")
		}
		rules, err = loadBatchEligibilityRules(ctx, tx, tenant, epoch.EligibilityScheduleID.UUID)
		if err != nil {
			return out, err
		}
		for _, rule := range rules {
			if rule.MonthlyCountException != nil {
				out.ExceptionRuleCount++
			}
		}
		if out.ExceptionRuleCount == 0 {
			out.Blockers = append(out.Blockers, "exception_definition_required")
		}
	}
	out.Ready = len(out.Blockers) == 0 && !out.Active
	body, err := json.Marshal(struct {
		Tenant, CountHead, CountActivation, EligibilityHead, EligibilityActivation uuid.UUID
		Zone                                                                       string
		Rules                                                                      []application.BatchEligibilityRule
		Version                                                                    string
	}{
		tenant, out.CheckedCountScheduleID, out.CheckedCountActivationID, expected, out.CheckedEligibilityActivationID, out.CapturedZone, rules, out.ValidatorVersion})
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(body)
	out.ReviewFingerprint = hex.EncodeToString(sum[:])
	return out, nil
}

func (r *PublicationRepository) PreviewMonthlyCountActivation(ctx context.Context, rc identity.RequestContext, expected uuid.UUID) (application.MonthlyCountActivationPreview, error) {
	var out application.MonthlyCountActivationPreview
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = monthlyCountActivationPreviewTx(ctx, tx, rc.TenantID, expected)
		return err
	})
	return out, e
}

func (r *PublicationRepository) ActivateMonthlyCount(ctx context.Context, rc identity.RequestContext, in application.ActivateMonthlyCount) (application.MonthlyCountActivationResult, error) {
	var out application.MonthlyCountActivationResult
	kh, rh, err := hashCommand("monthly_count.activate", in.Key, struct {
		Publication              uuid.UUID
		Fingerprint, Ack, Reason string
	}{in.ExpectedEligibilityPublicationID, in.ReviewFingerprint, in.AcknowledgementCode, in.ReasonCode})
	if err != nil {
		return out, err
	}
	err = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		if e := r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		q := sqlcgen.New(tx)
		prior, e := q.HealthFinancePolicyMonthlyCountGetReceipt(ctx, sqlcgen.HealthFinancePolicyMonthlyCountGetReceiptParams{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID, KeyHash: kh[:]})
		if e == nil {
			if !bytes.Equal(prior.RequestHash, rh[:]) {
				return application.ErrKeyReused
			}
			if e = json.Unmarshal(prior.ResultBody, &out); e != nil {
				return e
			}
			out.Replayed = true
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		preview, e := monthlyCountActivationPreviewTx(ctx, tx, rc.TenantID, in.ExpectedEligibilityPublicationID)
		if e != nil {
			return e
		}
		if preview.Active {
			return application.ErrMonthlyCountAlreadyActive
		}
		if !preview.Ready {
			return application.ErrMonthlyCountActivationBlocked
		}
		if preview.ReviewFingerprint != in.ReviewFingerprint {
			return application.ErrMonthlyCountReviewStale
		}
		author, e := q.HealthFinancePolicyBatchEligibilityGetPublicationAuthor(ctx, sqlcgen.HealthFinancePolicyBatchEligibilityGetPublicationAuthorParams{TenantID: rc.TenantID, ID: in.ExpectedEligibilityPublicationID})
		if e != nil {
			return e
		}
		if author == rc.Principal.ActorID {
			return application.ErrMakerCheckerSame
		}
		id, e := uuid.NewV7()
		if e != nil {
			return e
		}
		e = q.HealthFinancePolicyMonthlyCountInsertActivation(ctx, sqlcgen.HealthFinancePolicyMonthlyCountInsertActivationParams{
			ID: id, TenantID: rc.TenantID, CheckedCountScheduleID: preview.CheckedCountScheduleID,
			CheckedCountActivationID: preview.CheckedCountActivationID, CheckedEligibilityPublicationID: in.ExpectedEligibilityPublicationID,
			CheckedEligibilityActivationID: preview.CheckedEligibilityActivationID, ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID,
			CapturedZone: preview.CapturedZone, AcknowledgementCode: in.AcknowledgementCode, ReviewFingerprint: in.ReviewFingerprint, ReasonCode: in.ReasonCode})
		if e != nil {
			return e
		}
		out = application.MonthlyCountActivationResult{ActivationID: id, EligibilityPublicationID: in.ExpectedEligibilityPublicationID}
		if e = r.audit(ctx, tx, rc, "health_finance_policy.monthly_count.activate", "health_finance_policy_monthly_count_activation", in.ReasonCode, id, map[string]any{"activation_id": id.String(), "eligibility_publication_id": in.ExpectedEligibilityPublicationID.String(), "acknowledgement_code": in.AcknowledgementCode}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyPublish); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyRead); e != nil {
			return e
		}
		body, e := json.Marshal(out)
		if e != nil {
			return e
		}
		return q.HealthFinancePolicyMonthlyCountInsertReceipt(ctx, sqlcgen.HealthFinancePolicyMonthlyCountInsertReceiptParams{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, KeyHash: kh[:], RequestHash: rh[:], ResultBody: body})
	})
	return out, err
}
