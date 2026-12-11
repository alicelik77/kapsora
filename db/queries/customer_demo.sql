-- Local customer-demo fixture reads. These check existing business state; mutations use
-- the ordinary application services and retain their audit trail.

-- name: CountCustomerDemoCompetingPrices :one
SELECT count(*) FROM contract.contract c
 JOIN contract.contract_version v ON v.tenant_id=c.tenant_id AND v.contract_id=c.id
 JOIN contract.price_list l ON l.tenant_id=v.tenant_id AND l.contract_version_id=v.id
 JOIN contract.price_item i ON i.tenant_id=l.tenant_id AND i.price_list_id=l.id
 WHERE c.tenant_id=sqlc.arg('tenant_id') AND c.provider_profile_id=sqlc.arg('provider_profile_id')
   AND c.code<>sqlc.arg('contract_code') AND c.status='ACTIVE' AND v.status='PUBLISHED'
   AND i.service_definition_id=sqlc.arg('service_definition_id')
   AND daterange(v.valid_from,v.valid_to,'[)') && daterange(sqlc.arg('valid_from')::date,sqlc.arg('valid_to')::date,'[)')
   AND daterange(i.valid_from,i.valid_to,'[)') && daterange(sqlc.arg('valid_from')::date,sqlc.arg('valid_to')::date,'[)');

-- name: ListCustomerDemoCurrentBalances :many
SELECT a.id AS account_id, a.total_granted::text AS total_granted, a.available_quantity::text AS available_quantity,
       a.reserved_quantity::text AS reserved_quantity, a.consumed_quantity::text AS consumed_quantity,
       a.expired_quantity::text AS expired_quantity, a.status
  FROM benefit.entitlement_account a
  JOIN benefit.entitlement_definition d ON d.tenant_id=a.tenant_id AND d.id=a.entitlement_definition_id
 WHERE a.tenant_id=sqlc.arg('tenant_id') AND a.enrollment_id=sqlc.arg('enrollment_id')
   AND d.code=sqlc.arg('entitlement_code') AND a.benefit_period @> CURRENT_DATE;

-- name: GetCustomerDemoCompletedProof :many
-- The consumed or reserved two days must trace to this person's single discharged stay,
-- this exact enrollment/provider/admission service, and this entitlement account.
SELECT s.id AS stay_id, ai.consumed_quantity::text AS authorization_consumed,
       er.consumed_quantity::text AS reservation_consumed,
       (er.quantity-er.released_quantity-er.consumed_quantity)::text AS reservation_outstanding
  FROM health.inpatient_stay s
  JOIN health.health_case c ON c.tenant_id=s.tenant_id AND c.id=s.case_id
  JOIN service.service_request r ON r.tenant_id=s.tenant_id AND r.id=s.service_request_id
    AND r.person_id=c.person_id AND r.program_id=c.program_id AND r.enrollment_id=c.enrollment_id
    AND r.provider_tenant_organization_id=s.provider_organization_id
  JOIN service.service_request_version v ON v.tenant_id=r.tenant_id AND v.service_request_id=r.id
    AND v.version_no=r.current_version_no AND v.status='SUBMITTED'
  JOIN service.authorization au ON au.tenant_id=s.tenant_id AND au.id=s.authorization_id AND au.request_id=r.id
  JOIN service.authorization_item ai ON ai.tenant_id=au.tenant_id AND ai.authorization_id=au.id
  JOIN service.service_request_item ri ON ri.tenant_id=ai.tenant_id AND ri.id=ai.request_item_id
    AND ri.service_request_version_id=v.id AND ri.service_definition_id=ai.service_definition_id
  JOIN benefit.entitlement_reservation er ON er.tenant_id=ai.tenant_id AND er.id=ai.entitlement_reservation_id
  JOIN benefit.entitlement_account ea ON ea.tenant_id=er.tenant_id AND ea.id=er.entitlement_account_id
 WHERE s.tenant_id=sqlc.arg('tenant_id') AND c.person_id=sqlc.arg('person_id')
   AND c.enrollment_id=sqlc.arg('enrollment_id') AND c.program_id=sqlc.arg('program_id')
   AND s.provider_organization_id=sqlc.arg('provider_organization_id')
   AND ai.service_definition_id=sqlc.arg('service_definition_id') AND ri.unit_type='NIGHT'
   AND ea.id=sqlc.arg('account_id') AND s.status='DISCHARGED' AND s.actual_days=2
   AND (SELECT count(*) FROM service.authorization_item x WHERE x.tenant_id=au.tenant_id AND x.authorization_id=au.id)=1
   AND (SELECT count(*) FROM service.service_request_item x WHERE x.tenant_id=v.tenant_id AND x.service_request_version_id=v.id)=1;
