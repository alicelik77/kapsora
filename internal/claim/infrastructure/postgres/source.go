package claimpg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// ListCaseSources implements the scoped financial candidate list.
func (Repository) ListCaseSources(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, q application.CaseSourceQuery) ([]application.CaseSourceSummary, error) {
	params := sqlcgen.ListClaimSourcesParams{TenantID: tenant, ScopeIds: q.Scope.OrganizationIDs, Now: q.Now, PageSize: pageSize(q.PageSize)}
	if q.After != nil {
		params.AfterID = uuid.NullUUID{UUID: q.After.ID, Valid: true}
		params.AfterTime = &q.After.CreatedAt
	}
	rows, err := sqlcgen.New(tx).ListClaimSources(ctx, params)
	if err != nil {
		return nil, err
	}
	out := make([]application.CaseSourceSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, application.CaseSourceSummary{ID: r.ID, OpenedAt: r.OpenedAt, RowVersion: r.RowVersion, ServiceDate: r.ServiceDate.Time, RequestReference: r.RequestReference, PersonDisplayName: r.PersonDisplayName})
	}
	return out, nil
}

func sourceIDs(value any) ([]uuid.UUID, error) {
	// sqlc infers JSON aggregate expressions as interface{}; pgx decodes JSON values.
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if bytes, ok := value.([]byte); ok {
		raw = bytes
	}
	var ids []uuid.UUID
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil, fmt.Errorf("claim: decode source references: %w", err)
	}
	return ids, nil
}

// LockCaseSource locks the source before duplicate detection and creation.
func (Repository) LockCaseSource(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, scope application.Scope, now time.Time) (application.CaseSource, error) {
	r, err := sqlcgen.New(tx).LockClaimSource(ctx, sqlcgen.LockClaimSourceParams{TenantID: tenant, ID: id, ScopeIds: scope.OrganizationIDs, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return application.CaseSource{}, application.ErrSourceNotFound
	}
	if err != nil {
		return application.CaseSource{}, err
	}
	r.AlreadyRaised, err = sqlcgen.New(tx).ClaimSourceAlreadyRaised(ctx, sqlcgen.ClaimSourceAlreadyRaisedParams{TenantID: tenant, CaseID: uuid.NullUUID{UUID: id, Valid: true}})
	if err != nil {
		return application.CaseSource{}, err
	}
	auth, err := sourceIDs(r.AuthorizationIds)
	if err != nil {
		return application.CaseSource{}, err
	}
	diagnoses, err := sourceIDs(r.DiagnosisIds)
	if err != nil {
		return application.CaseSource{}, err
	}
	return application.CaseSource{CaseSourceSummary: application.CaseSourceSummary{ID: r.ID, OpenedAt: r.OpenedAt, RowVersion: r.RowVersion, ServiceDate: r.ServiceDate.Time, RequestReference: r.RequestReference, PersonDisplayName: r.PersonDisplayName},
		CheckedAt: now,
		StayID:    sourceStayID(r.StayID), DischargeAt: r.DischargeAt,
		PersonID: r.PersonID, ProgramID: r.ProgramID, EnrollmentID: r.EnrollmentID, ProviderID: r.ProviderOrganizationID.UUID,
		AuthorizationIDs: auth, DiagnosisIDs: diagnoses, Ongoing: r.Ongoing == nil || *r.Ongoing, AlreadyRaised: r.AlreadyRaised}, nil
}

// CaseSourceLines keeps clinical associations inside the repository/application boundary.
func (Repository) CaseSourceLines(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, source application.CaseSource) ([]application.CaseSourceLine, error) {
	if source.StayID != nil {
		return inpatientSourceLines(ctx, tx, tenant, source)
	}
	rows, err := sqlcgen.New(tx).ClaimSourceLines(ctx, sqlcgen.ClaimSourceLinesParams{TenantID: tenant, CaseID: uuid.NullUUID{UUID: source.ID, Valid: true}, PersonID: source.PersonID, ProviderID: uuid.NullUUID{UUID: source.ProviderID, Valid: true}, ServiceDate: dateParam(source.ServiceDate), AuthorizationID: source.AuthorizationIDs[0]})
	if err != nil {
		return nil, err
	}
	out := make([]application.CaseSourceLine, 0, len(rows))
	for _, r := range rows {
		reports, err := sourceIDs(r.ReportIds)
		if err != nil {
			return nil, err
		}
		out = append(out, application.CaseSourceLine{ServiceID: r.ServiceDefinitionID, Code: r.ServiceCode, Name: r.ServiceName, UnitType: r.UnitType, Quantity: r.Quantity, ReportIDs: reports, HasReportCandidate: r.HasReportCandidate,
			HeldAmount: r.HeldAmount, CurrencyCode: r.CurrencyCode})
	}
	return out, nil
}

func sourceStayID(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	return &id.UUID
}

func inpatientSourceLines(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, source application.CaseSource) ([]application.CaseSourceLine, error) {
	configured, err := configuredInpatientSourceLines(ctx, tx, tenant, source)
	if err != nil {
		return nil, err
	}
	if len(configured) > 0 {
		return configured, nil
	}
	rows, err := sqlcgen.New(tx).ClaimInpatientSourceLines(ctx, sqlcgen.ClaimInpatientSourceLinesParams{
		TenantID: tenant, CaseID: uuid.NullUUID{UUID: source.ID, Valid: true}, PersonID: source.PersonID,
		ProviderID: uuid.NullUUID{UUID: source.ProviderID, Valid: true}, ServiceDate: dateParam(source.ServiceDate), StayID: *source.StayID,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, application.ErrSourceNotFound
	}
	out := make([]application.CaseSourceLine, 0, len(rows))
	for _, r := range rows {
		reports, err := sourceIDs(r.ReportIds)
		if err != nil {
			return nil, err
		}
		out = append(out, application.CaseSourceLine{ServiceID: r.ServiceDefinitionID, Code: r.ServiceCode, Name: r.ServiceName,
			UnitType: r.UnitType, Quantity: r.Quantity, ReportIDs: reports, HasReportCandidate: r.HasReportCandidate})
	}
	return out, nil
}

func configuredInpatientSourceLines(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, source application.CaseSource) ([]application.CaseSourceLine, error) {
	rows, err := tx.Query(ctx, `SELECT b.id,b.service_definition_id,sd.code,sd.name,b.unit_type,
  b.billing_quantity::text,b.entitlement_quantity::text,b.profile_id,b.profile_version_no,
  b.basis,b.tenant_zone,b.start_date,b.end_date,b.authorization_id,b.source_revision,b.source_hash,
  COALESCE((SELECT jsonb_agg(m.id) FROM health.medical_report m
   JOIN health.medical_report_service ms ON ms.tenant_id=m.tenant_id AND ms.report_id=m.id
   WHERE m.tenant_id=b.tenant_id AND m.case_id=$3 AND m.person_id=$4
    AND m.issuing_provider_organization_id=$5 AND m.status='APPROVED'
    AND m.valid_from<=COALESCE(b.start_date,$6::date) AND m.valid_to>=COALESCE(b.start_date,$6::date)
    AND ms.service_definition_id=b.service_definition_id),'[]'::jsonb),
  EXISTS(SELECT 1 FROM health.medical_report m
   JOIN health.medical_report_service ms ON ms.tenant_id=m.tenant_id AND ms.report_id=m.id
   WHERE m.tenant_id=b.tenant_id AND m.case_id=$3 AND m.person_id=$4
    AND m.issuing_provider_organization_id=$5
    AND ms.service_definition_id=b.service_definition_id),
  sd.active,
  (b.authorization_id=$7 OR EXISTS(SELECT 1 FROM service.authorization a
    JOIN service.service_request r ON r.tenant_id=a.tenant_id AND r.id=a.request_id
    JOIN service.authorization_item ai ON ai.tenant_id=a.tenant_id AND ai.authorization_id=a.id
    JOIN health.health_case c ON c.tenant_id=b.tenant_id AND c.id=$3
    WHERE a.tenant_id=b.tenant_id AND a.id=b.authorization_id
     AND a.status IN ('ACTIVE','PARTIALLY_USED') AND a.valid_to>$8
     AND r.status IN ('APPROVED','PARTIALLY_APPROVED')
     AND r.person_id=c.person_id AND r.enrollment_id=c.enrollment_id AND r.program_id=c.program_id
     AND r.provider_tenant_organization_id=$5
     AND ai.service_definition_id=b.service_definition_id
     AND ai.approved_quantity-ai.consumed_quantity>=b.entitlement_quantity))
 FROM health.stay_billable_service b
 JOIN catalog.service_definition sd ON sd.tenant_id=b.tenant_id AND sd.id=b.service_definition_id
 WHERE b.tenant_id=$1 AND b.stay_id=$2 AND b.state='FROZEN'
 ORDER BY b.service_definition_id`, tenant, *source.StayID, source.ID, source.PersonID, source.ProviderID, source.ServiceDate,
		source.AuthorizationIDs[0], source.CheckedAt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []application.CaseSourceLine{}
	for rows.Next() {
		var e application.StayBillingEvidence
		var l application.CaseSourceLine
		var raw any
		var active, usable bool
		err = rows.Scan(&e.StayBillableServiceID, &l.ServiceID, &l.Code, &l.Name, &l.UnitType,
			&l.Quantity, &e.EntitlementQuantity, &e.ProfileID, &e.ProfileVersionNo, &e.Basis, &e.TenantZone,
			&e.StartDate, &e.EndDate, &e.AuthorizationID, &e.SourceRevision, &e.SourceHash, &raw, &l.HasReportCandidate,
			&active, &usable)
		if err != nil {
			return nil, err
		}
		if !active || !usable {
			return nil, application.ErrSourceNotReady
		}
		e.BillingQuantity = l.Quantity
		l.ReportIDs, err = sourceIDs(raw)
		if err != nil {
			return nil, err
		}
		l.StayBillingEvidence = &e
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	// The primary admission is obligatory and ancillary lines cannot borrow its hold.
	primaryCount := 0
	for _, l := range out {
		if l.StayBillingEvidence.AuthorizationID == source.AuthorizationIDs[0] {
			primaryCount++
		}
	}
	if primaryCount != 1 {
		return nil, application.ErrSourceNotReady
	}
	return out, nil
}
