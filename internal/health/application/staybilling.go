package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/identity"
)

var ErrStayBillableServicesInvalid = errors.New("health: invalid stay billable services")

type StayBillableServiceInput struct {
	ServiceDefinitionID uuid.UUID
	StartDate, EndDate  *string
	ExplicitQuantity    *string
	AuthorizationID     *uuid.UUID
}

type StayBillableService struct {
	ID, ServiceDefinitionID, ProfileID uuid.UUID
	UnitType, Basis, TenantZone        string
	ProfileVersionNo                   int
	StartDate, EndDate                 *time.Time
	ExplicitQuantity                   *string
	BillingQuantity                    string
	EntitlementQuantity                *string
	AuthorizationID                    *uuid.UUID
	State                              string
	SourceRevision                     int64
	SourceHash                         string
	FrozenAt                           *time.Time
}

type StayBillableServicePage struct {
	Items          []StayBillableService
	StayRowVersion int64
}

type StayQuantityProfileChoice struct {
	ServiceDefinitionID, ProfileID                        uuid.UUID
	ServiceCode, ServiceName, UnitType, Basis, TenantZone string
	ProfileVersionNo                                      int
	EffectiveFrom                                         time.Time
	EffectiveTo                                           *time.Time
}

func (s *Service) StayQuantityProfileChoices(ctx context.Context, rc identity.RequestContext, id uuid.UUID,
	serviceDate *time.Time, req AccessRequest) ([]StayQuantityProfileChoice, error) {
	if !rc.Has(PermissionCaseRead) {
		return nil, identity.ErrPermissionDenied
	}
	var out []StayQuantityProfileChoice
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.validateAccess(ctx, tx, req); err != nil {
			return err
		}
		stay, err := s.stayRepo.GetStay(ctx, tx, rc.TenantID, id, healthPermissionScopeFor(rc, PermissionCaseRead))
		if err != nil {
			return err
		}
		if _, err = s.viewStay(ctx, tx, rc, stay, req, audit.AccessView, listRead); err != nil {
			return err
		}
		c, err := s.stayRepo.GetStayCase(ctx, tx, rc.TenantID, stay.CaseID, healthPermissionScopeFor(rc, PermissionCaseRead))
		if err != nil {
			return err
		}
		zone, err := s.stayRepo.TenantZone(ctx, tx, rc.TenantID)
		if err != nil {
			return err
		}
		admissionDay, err := domain.StayCivilDate(stay.AdmissionAt, zone)
		if err != nil {
			return err
		}
		asOf := admissionDay
		if serviceDate != nil {
			asOf = serviceDate.Format("2006-01-02")
		}
		ceiling := s.now()
		if stay.DischargeAt != nil {
			ceiling = *stay.DischargeAt
		}
		ceilingDay, err := domain.StayCivilDate(ceiling, zone)
		if err != nil {
			return err
		}
		if asOf < admissionDay || asOf > ceilingDay {
			return ErrStayBillableServicesInvalid
		}
		rows, err := tx.Query(ctx, `SELECT p.service_definition_id,p.id,d.code,d.name,d.default_unit_type,
   p.basis,p.tenant_zone,p.version_no,p.effective_from,p.effective_to
   FROM health.stay_quantity_profile p
   JOIN catalog.service_definition d ON d.tenant_id=p.tenant_id AND d.id=p.service_definition_id
   WHERE p.tenant_id=$1 AND p.program_id=$2 AND p.status='PUBLISHED' AND d.active
    AND p.effective_from<=$3::date AND (p.effective_to IS NULL OR p.effective_to>=$3::date)
    AND NOT EXISTS(SELECT 1 FROM health.stay_quantity_profile_supersession sp
     WHERE sp.tenant_id=p.tenant_id AND sp.old_profile_id=p.id AND sp.cutoff_date<=$3::date)
   ORDER BY d.name,p.service_definition_id LIMIT 100`, rc.TenantID, c.ProgramID, asOf)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v StayQuantityProfileChoice
			if err := rows.Scan(&v.ServiceDefinitionID, &v.ProfileID, &v.ServiceCode, &v.ServiceName,
				&v.UnitType, &v.Basis, &v.TenantZone, &v.ProfileVersionNo, &v.EffectiveFrom, &v.EffectiveTo); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ValidateStayBillableServiceReplay(ctx context.Context, rc identity.RequestContext, id uuid.UUID) error {
	if !rc.Has(PermissionCaseManage) {
		return identity.ErrPermissionDenied
	}
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		_, err := s.stayRepo.GetStay(ctx, tx, rc.TenantID, id, healthPermissionScopeFor(rc, PermissionCaseManage))
		return err
	})
}

func scanStayBillableService(row pgx.Row) (StayBillableService, error) {
	var v StayBillableService
	err := row.Scan(&v.ID, &v.ServiceDefinitionID, &v.ProfileID, &v.ProfileVersionNo,
		&v.UnitType, &v.Basis, &v.TenantZone, &v.StartDate, &v.EndDate, &v.ExplicitQuantity,
		&v.BillingQuantity, &v.EntitlementQuantity, &v.AuthorizationID, &v.State,
		&v.SourceRevision, &v.SourceHash, &v.FrozenAt)
	return v, err
}

const stayBillableColumns = `id,service_definition_id,profile_id,profile_version_no,unit_type,basis,
 tenant_zone,start_date,end_date,explicit_quantity::text,billing_quantity::text,
 entitlement_quantity::text,authorization_id,state,source_revision,source_hash,frozen_at`

func (s *Service) listStayBillableServicesTx(ctx context.Context, tx pgx.Tx, tenantID, stayID uuid.UUID) ([]StayBillableService, error) {
	rows, err := tx.Query(ctx, `SELECT `+stayBillableColumns+` FROM health.stay_billable_service
  WHERE tenant_id=$1 AND stay_id=$2 ORDER BY service_definition_id`, tenantID, stayID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StayBillableService{}
	for rows.Next() {
		v, err := scanStayBillableService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) GetStayBillableServices(ctx context.Context, rc identity.RequestContext, id uuid.UUID, req AccessRequest) (StayBillableServicePage, error) {
	if !rc.Has(PermissionCaseRead) {
		return StayBillableServicePage{}, identity.ErrPermissionDenied
	}
	var out StayBillableServicePage
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.validateAccess(ctx, tx, req); err != nil {
			return err
		}
		stay, err := s.stayRepo.GetStay(ctx, tx, rc.TenantID, id, healthPermissionScopeFor(rc, PermissionCaseRead))
		if err != nil {
			return err
		}
		// This projection contains service and quantity only, never clinical segments.
		if _, err = s.viewStay(ctx, tx, rc, stay, req, audit.AccessView, listRead); err != nil {
			return err
		}
		out.Items, err = s.listStayBillableServicesTx(ctx, tx, rc.TenantID, id)
		out.StayRowVersion = stay.RowVersion
		return err
	})
	return out, err
}

func (s *Service) PutStayBillableServices(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64, items []StayBillableServiceInput, req AccessRequest) (StayBillableServicePage, error) {
	if !rc.Has(PermissionCaseManage) {
		return StayBillableServicePage{}, identity.ErrPermissionDenied
	}
	if len(items) > 20 {
		return StayBillableServicePage{}, ErrStayBillableServicesInvalid
	}
	items = append([]StayBillableServiceInput(nil), items...)
	sort.Slice(items, func(i, j int) bool {
		return items[i].ServiceDefinitionID.String() < items[j].ServiceDefinitionID.String()
	})
	var out StayBillableServicePage
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.validateAccess(ctx, tx, req); err != nil {
			return err
		}
		stay, err := s.stayRepo.LockStay(ctx, tx, rc.TenantID, id, healthPermissionScopeFor(rc, PermissionCaseManage))
		if err != nil {
			return err
		}
		if stay.RowVersion != expected {
			return ErrVersionMismatch
		}
		if stay.Status != "ADMITTED" && stay.Status != "AUTHORIZED" {
			return ErrStayTransitionInvalid
		}
		if stay.AuthorizationID == nil {
			return ErrStayBillableServicesInvalid
		}
		c, err := s.stayRepo.GetStayCase(ctx, tx, rc.TenantID, stay.CaseID, healthPermissionScopeFor(rc, PermissionCaseManage))
		if err != nil {
			return err
		}
		tenantZone, err := s.stayRepo.TenantZone(ctx, tx, rc.TenantID)
		if err != nil {
			return err
		}
		var primaryService uuid.UUID
		err = tx.QueryRow(ctx, `SELECT ai.service_definition_id FROM service.authorization_item ai
   WHERE ai.tenant_id=$1 AND ai.authorization_id=$2`, rc.TenantID, stay.AuthorizationID).Scan(&primaryService)
		if err != nil {
			return ErrStayBillableServicesInvalid
		}
		// Preserve a single immutable final source. A draft claim cannot yet exist for an open stay.
		if _, err = tx.Exec(ctx, `DELETE FROM health.stay_billable_service WHERE tenant_id=$1 AND stay_id=$2 AND state='PROVISIONAL'`, rc.TenantID, id); err != nil {
			return err
		}
		seen := map[uuid.UUID]bool{}
		for _, item := range items {
			if item.ServiceDefinitionID == uuid.Nil || seen[item.ServiceDefinitionID] {
				return ErrStayBillableServicesInvalid
			}
			seen[item.ServiceDefinitionID] = true
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
				"stay-profile:"+rc.TenantID.String()+":"+c.ProgramID.String()+":"+item.ServiceDefinitionID.String()); err != nil {
				return err
			}
			var pID uuid.UUID
			var pVersion int
			var basis, zone, unit string
			startDay, err := domain.StayCivilDate(stay.AdmissionAt, tenantZone)
			if err != nil {
				return ErrStayBillableServicesInvalid
			}
			if item.StartDate != nil {
				parsed, parseErr := time.Parse("2006-01-02", *item.StartDate)
				if parseErr != nil || parsed.Format("2006-01-02") != *item.StartDate {
					return ErrStayBillableServicesInvalid
				}
				startDay = *item.StartDate
			}
			err = tx.QueryRow(ctx, `SELECT p.id,p.version_no,p.basis,p.tenant_zone,d.default_unit_type
    FROM health.stay_quantity_profile p
    JOIN catalog.service_definition d ON d.tenant_id=p.tenant_id AND d.id=p.service_definition_id
    WHERE p.tenant_id=$1 AND p.program_id=$2 AND p.service_definition_id=$3
     AND p.status='PUBLISHED' AND d.active
     AND p.effective_from<=$4::date AND (p.effective_to IS NULL OR p.effective_to>=$4::date)
     AND NOT EXISTS(SELECT 1 FROM health.stay_quantity_profile_supersession sp
      WHERE sp.tenant_id=p.tenant_id AND sp.old_profile_id=p.id AND sp.cutoff_date<=$4::date)`,
				rc.TenantID, c.ProgramID, item.ServiceDefinitionID, startDay).Scan(&pID, &pVersion, &basis, &zone, &unit)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrStayBillableServicesInvalid
			}
			if err != nil {
				return err
			}
			if zone != tenantZone {
				return ErrStayBillableServicesInvalid
			}
			var quantity benefitdomain.Quantity
			var start, end any
			if basis == "INCLUSIVE_CIVIL_DAYS" {
				if item.StartDate == nil || item.EndDate == nil || item.ExplicitQuantity != nil {
					return ErrStayBillableServicesInvalid
				}
				admittedDay, err := domain.StayCivilDate(stay.AdmissionAt, zone)
				if err != nil {
					return err
				}
				nowDay, err := domain.StayCivilDate(s.now(), zone)
				if err != nil {
					return err
				}
				n, err := domain.InclusiveCivilDays(*item.StartDate, *item.EndDate)
				if err != nil || *item.StartDate < admittedDay || *item.EndDate > nowDay {
					return ErrStayBillableServicesInvalid
				}
				quantity = benefitdomain.MustQuantity(fmt.Sprint(n))
				start, end = *item.StartDate, *item.EndDate
			} else {
				if item.ExplicitQuantity == nil || item.StartDate != nil || item.EndDate != nil {
					return ErrStayBillableServicesInvalid
				}
				quantity, err = benefitdomain.ParseQuantity(*item.ExplicitQuantity)
				if err != nil || !quantity.IsPositive() {
					return ErrStayBillableServicesInvalid
				}
			}
			var authID *uuid.UUID
			if item.ServiceDefinitionID == primaryService {
				if item.AuthorizationID != nil && *item.AuthorizationID != *stay.AuthorizationID {
					return ErrStayBillableServicesInvalid
				}
				authID = stay.AuthorizationID
			} else {
				if item.AuthorizationID == nil || *item.AuthorizationID == uuid.Nil {
					return ErrStayBillableServicesInvalid
				}
				var usable bool
				err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM service.authorization a
      JOIN service.service_request r ON r.tenant_id=a.tenant_id AND r.id=a.request_id
      JOIN service.authorization_item ai ON ai.tenant_id=a.tenant_id AND ai.authorization_id=a.id
      WHERE a.tenant_id=$1 AND a.id=$2 AND ai.service_definition_id=$3
       AND r.person_id=$4 AND r.enrollment_id=$5 AND r.program_id=$6
       AND r.provider_tenant_organization_id=$7
       AND r.status IN ('APPROVED','PARTIALLY_APPROVED')
       AND a.status IN ('ACTIVE','PARTIALLY_USED') AND a.valid_to>$8
       AND ai.approved_quantity-ai.consumed_quantity>=$9::numeric)`,
					rc.TenantID, *item.AuthorizationID, item.ServiceDefinitionID, stay.PersonID, c.EnrollmentID, c.ProgramID,
					stay.ProviderOrganizationID, s.now(), quantity.String()).Scan(&usable)
				if err != nil {
					return err
				}
				if !usable {
					return ErrStayBillableServicesInvalid
				}
				authID = item.AuthorizationID
			}
			var provisionalDebit *string
			if item.ServiceDefinitionID != primaryService {
				q := quantity.String()
				provisionalDebit = &q
			}
			proof := stayBillingHash(id, item.ServiceDefinitionID, pID, pVersion, basis, zone, start, end,
				quantity.String(), provisionalDebit, authID, expected+1, false)
			_, err = tx.Exec(ctx, `INSERT INTO health.stay_billable_service
    (tenant_id,stay_id,service_definition_id,profile_id,profile_version_no,unit_type,basis,tenant_zone,
     start_date,end_date,explicit_quantity,billing_quantity,entitlement_quantity,authorization_id,source_revision,source_hash,state,accepted_by)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::numeric,$13::numeric,$14,$15,$16,'PROVISIONAL',$17)`,
				rc.TenantID, id, item.ServiceDefinitionID, pID, pVersion, unit, basis, zone, start, end, item.ExplicitQuantity,
				quantity.String(), provisionalDebit, authID, expected+1, proof, rc.Principal.ActorID)
			if err != nil {
				return err
			}
		}
		if len(items) > 0 && !seen[primaryService] {
			return ErrStayBillableServicesInvalid
		}
		var version int64
		err = tx.QueryRow(ctx, `UPDATE health.inpatient_stay SET updated_at=clock_timestamp(),updated_by=$3
   WHERE tenant_id=$1 AND id=$2 AND row_version=$4 RETURNING row_version`, rc.TenantID, id, rc.Principal.ActorID, expected).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrVersionMismatch
		}
		if err != nil {
			return err
		}
		out.Items, err = s.listStayBillableServicesTx(ctx, tx, rc.TenantID, id)
		out.StayRowVersion = version
		if err != nil {
			return err
		}
		return s.recordStay(ctx, tx, rc, "inpatient_stay.billable_services.put", stay, map[string]any{"count": len(out.Items), "revision": version})
	})
	return out, err
}

func stayBillingHash(stayID, serviceID, profileID uuid.UUID, version int, basis, zone string,
	start, end any, billing string, debit *string, authorizationID *uuid.UUID, revision int64, frozen bool) string {
	type evidence struct {
		StayID, ServiceID, ProfileID                                                           string
		Version                                                                                int
		Basis, Zone, StartDate, EndDate, BillingQuantity, EntitlementQuantity, AuthorizationID string
		Revision                                                                               int64
		Frozen                                                                                 bool
	}
	v := evidence{StayID: stayID.String(), ServiceID: serviceID.String(), ProfileID: profileID.String(),
		Version: version, Basis: basis, Zone: zone, BillingQuantity: billing, Revision: revision, Frozen: frozen}
	if start != nil {
		v.StartDate = fmt.Sprint(start)
	}
	if end != nil {
		v.EndDate = fmt.Sprint(end)
	}
	if debit != nil {
		v.EntitlementQuantity = *debit
	}
	if authorizationID != nil {
		v.AuthorizationID = authorizationID.String()
	}
	encoded, _ := json.Marshal(v)
	h := sha256.Sum256(encoded)
	return hex.EncodeToString(h[:])
}

// freezeStayBillableServicesTx makes priced evidence immutable alongside discharge.
func (s *Service) freezeStayBillableServicesTx(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	stay StayRecord, dischargeAt time.Time, actual benefitdomain.Quantity) error {
	rows, err := s.listStayBillableServicesTx(ctx, tx, rc.TenantID, stay.ID)
	if err != nil {
		return err
	}
	if stay.AuthorizationID == nil {
		if len(rows) == 0 {
			return nil
		}
		return ErrStayBillableServicesInvalid
	}
	var primary uuid.UUID
	err = tx.QueryRow(ctx, `SELECT ai.service_definition_id FROM service.authorization_item ai
  WHERE ai.tenant_id=$1 AND ai.authorization_id=$2`, rc.TenantID, *stay.AuthorizationID).Scan(&primary)
	if err != nil {
		if len(rows) == 0 && errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return ErrStayBillableServicesInvalid
	}
	c, err := s.stayRepo.GetStayCase(ctx, tx, rc.TenantID, stay.CaseID, healthPermissionScopeFor(rc, PermissionCaseManage))
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		zone, err := s.stayRepo.TenantZone(ctx, tx, rc.TenantID)
		if err != nil {
			return err
		}
		day, err := domain.StayCivilDate(stay.AdmissionAt, zone)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
			"stay-profile:"+rc.TenantID.String()+":"+c.ProgramID.String()+":"+primary.String()); err != nil {
			return err
		}
		var configured bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM health.stay_quantity_profile p
   WHERE p.tenant_id=$1 AND p.program_id=$2 AND p.service_definition_id=$3
    AND p.status='PUBLISHED' AND p.effective_from<=$4::date
    AND (p.effective_to IS NULL OR p.effective_to>=$4::date)
    AND NOT EXISTS(SELECT 1 FROM health.stay_quantity_profile_supersession sp
     WHERE sp.tenant_id=p.tenant_id AND sp.old_profile_id=p.id AND sp.cutoff_date<=$4::date))`,
			rc.TenantID, c.ProgramID, primary, day).Scan(&configured)
		if err != nil {
			return err
		}
		if configured {
			return ErrStayBillableServicesInvalid
		}
		return nil // source was unconfigured when this stay was discharged
	}
	primaryCount := 0
	for _, row := range rows {
		if row.State != "PROVISIONAL" || row.AuthorizationID == nil {
			return ErrStayBillableServicesInvalid
		}
		debit := row.BillingQuantity
		if row.ServiceDefinitionID == primary {
			primaryCount++
			if *row.AuthorizationID != *stay.AuthorizationID {
				return ErrStayBillableServicesInvalid
			}
			debit = actual.String()
		} else {
			var valid bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM service.authorization a
    JOIN service.service_request r ON r.tenant_id=a.tenant_id AND r.id=a.request_id
    JOIN service.authorization_item ai ON ai.tenant_id=a.tenant_id AND ai.authorization_id=a.id
    JOIN catalog.service_definition d ON d.tenant_id=ai.tenant_id AND d.id=ai.service_definition_id
    WHERE a.tenant_id=$1 AND a.id=$2 AND a.status IN ('ACTIVE','PARTIALLY_USED')
     AND ai.service_definition_id=$3 AND ai.approved_quantity-ai.consumed_quantity>=$4::numeric
     AND d.active AND r.status IN ('APPROVED','PARTIALLY_APPROVED')
     AND r.person_id=$5 AND r.enrollment_id=$6 AND r.program_id=$7
     AND r.provider_tenant_organization_id=$8 AND a.valid_to>$9)`,
				rc.TenantID, *row.AuthorizationID, row.ServiceDefinitionID, debit, stay.PersonID, c.EnrollmentID, c.ProgramID,
				stay.ProviderOrganizationID, s.now()).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid {
				return ErrStayBillableServicesInvalid
			}
		}
		if row.Basis == "INCLUSIVE_CIVIL_DAYS" {
			if row.StartDate == nil || row.EndDate == nil {
				return ErrStayBillableServicesInvalid
			}
			start, end := row.StartDate.Format("2006-01-02"), row.EndDate.Format("2006-01-02")
			n, err := domain.ValidateStayBillableDates(start, end, stay.AdmissionAt, dischargeAt, row.TenantZone)
			if err != nil || benefitdomain.MustQuantity(fmt.Sprint(n)).String() != row.BillingQuantity {
				return ErrStayBillableServicesInvalid
			}
		}
		var start, end any
		if row.StartDate != nil {
			start = row.StartDate.Format("2006-01-02")
		}
		if row.EndDate != nil {
			end = row.EndDate.Format("2006-01-02")
		}
		finalHash := stayBillingHash(stay.ID, row.ServiceDefinitionID, row.ProfileID, row.ProfileVersionNo,
			row.Basis, row.TenantZone, start, end, row.BillingQuantity, &debit, row.AuthorizationID, row.SourceRevision, true)
		_, err = tx.Exec(ctx, `UPDATE health.stay_billable_service
   SET state='FROZEN',entitlement_quantity=$3::numeric,source_hash=$5,
       frozen_at=clock_timestamp(),frozen_by=$4
   WHERE tenant_id=$1 AND id=$2 AND state='PROVISIONAL'`, rc.TenantID, row.ID, debit, rc.Principal.ActorID, finalHash)
		if err != nil {
			return err
		}
	}
	if primaryCount != 1 {
		return ErrStayBillableServicesInvalid
	}
	return nil
}
