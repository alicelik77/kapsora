package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	healthdomain "github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// AdmissionPolicyResolver evaluates the admission window in the caller's
// tenant-bound command transaction. An active configuration error fails closed.
type AdmissionPolicyResolver struct{}

var _ application.AdmissionPolicyResolver = AdmissionPolicyResolver{}

func (AdmissionPolicyResolver) ResolveAdmission(ctx context.Context, in application.AdmissionDecisionRequest) (application.AdmissionDecision, error) {
	if in.Tx == nil || in.TenantID == uuid.Nil || in.AdmissionAt.IsZero() || in.Now.IsZero() {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	if err := ctx.Err(); err != nil {
		return application.AdmissionDecision{}, err
	}
	snapshot, err := sqlcgen.New(in.Tx).HealthFinancePolicyAdmissionRuntimeSnapshot(ctx, in.TenantID)
	if err != nil {
		return application.AdmissionDecision{}, fmt.Errorf("admission policy snapshot: %w", err)
	}
	if snapshot.ActivationID == "" {
		if snapshot.PayerActivationID != "" {
			return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
		}
		return application.AdmissionDecision{}, nil
	}
	activation, err := uuid.Parse(snapshot.ActivationID)
	if err != nil || activation == uuid.Nil {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	checked, err := uuid.Parse(snapshot.CheckedScheduleID)
	if err != nil || checked == uuid.Nil {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	if snapshot.DateBasis != application.AdmissionDateBasis || snapshot.DateTransitionAck != application.AdmissionDateTransitionAck ||
		snapshot.TenantZone != snapshot.ActivationTenantZone || !application.AdmissionZoneSupported(snapshot.TenantZone) {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	revision, err := uuid.Parse(snapshot.ScheduleID)
	if err != nil || revision == uuid.Nil {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	admissionDay, ok := application.AdmissionCivilDay(in.AdmissionAt, snapshot.TenantZone)
	if !ok {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	commandDay, ok := application.AdmissionCivilDay(in.Now, snapshot.TenantZone)
	if !ok || in.AdmissionAt.UTC().Year() < 1 || in.AdmissionAt.UTC().Year() > 9999 ||
		in.Now.UTC().Year() < 1 || in.Now.UTC().Year() > 9999 {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	var payerActivation uuid.UUID
	var payerContext *application.AdmissionPayerContext
	if snapshot.PayerActivationID != "" {
		payerActivation, err = uuid.Parse(snapshot.PayerActivationID)
		if err != nil || payerActivation == uuid.Nil || snapshot.PayerBaseActivationID != snapshot.ActivationID ||
			snapshot.PayerTenantZone != snapshot.TenantZone ||
			snapshot.PayerContextVersion != application.AdmissionPayerContextVersion || in.LoadPayerContext == nil {
			return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
		}
		loaded, e := in.LoadPayerContext(ctx, in.Tx, in.TenantID, commandDay)
		if e != nil {
			return application.AdmissionDecision{}, e
		}
		if loaded.PayerID == uuid.Nil || loaded.ContextVersion != application.AdmissionPayerContextVersion ||
			loaded.CaseID == uuid.Nil || loaded.EnrollmentID == uuid.Nil || loaded.MembershipID == uuid.Nil ||
			loaded.PersonID == uuid.Nil || loaded.PlanID == uuid.Nil || loaded.ProgramID == uuid.Nil ||
			loaded.CaseRowVersion < 1 || loaded.EnrollmentRowVersion < 1 || loaded.MembershipRowVersion < 1 ||
			loaded.PlanRowVersion < 1 || loaded.ProgramRowVersion < 1 || loaded.PayerRowVersion < 1 {
			return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
		}
		payerContext = &loaded
	}
	view, err := loadObservedSchedule(ctx, in.Tx, in.TenantID, revision)
	if err != nil {
		if errors.Is(err, application.ErrNotFound) || errors.Is(err, domain.ErrConfiguration) {
			return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
		}
		return application.AdmissionDecision{}, fmt.Errorf("admission policy schedule: %w", err)
	}
	if !view.Published {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	if payerActivation == uuid.Nil && containsPayerAdmission(view.Schedule) {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	resolutionContext := domain.Context{
		TenantID: in.TenantID, BusinessDate: admissionDay,
	}
	if payerContext != nil {
		resolutionContext.PayerID = payerContext.PayerID
	}
	resolved, err := application.Preview(view.Schedule, resolutionContext,
		domain.BackdateDays, domain.FutureDays)
	if err != nil || len(resolved) != 2 || resolved[0].Key != domain.BackdateDays ||
		resolved[1].Key != domain.FutureDays || resolved[0].Value.Kind != domain.Integer ||
		resolved[1].Value.Kind != domain.Integer {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	backdate, future := resolved[0].Value.Integer, resolved[1].Value.Integer
	if backdate < 0 || backdate > healthdomain.MaxWindowDays || future < 0 || future > healthdomain.MaxWindowDays {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	// The shared civil helper uses the date components from the selected zone.
	// Parsing these validated civil strings avoids DST duration arithmetic.
	locAdmission, err := time.Parse("2006-01-02", admissionDay)
	if err != nil {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	locCommand, err := time.Parse("2006-01-02", commandDay)
	if err != nil {
		return application.AdmissionDecision{}, application.ErrAdmissionConfiguration
	}
	return application.AdmissionDecision{
		Active: true, Accepted: healthdomain.AdmissionInCivilWindow(locAdmission, locCommand, backdate, future),
		BackdateDays: backdate, FutureDays: future, ActivationID: activation,
		PayerActivationID: payerActivation, PayerContext: payerContext,
		RevisionID: revision, TenantZone: snapshot.TenantZone,
		AdmissionDay: admissionDay, CommandDay: commandDay,
		Backdate: resolved[0], Future: resolved[1],
	}, nil
}
