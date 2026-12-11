-- name: ClaimInpatientStayPlan :one
SELECT s.id, s.authorization_id, s.status, s.over_authorization,
       COALESCE(s.actual_days::text, '')::text AS actual_days,
       COALESCE(s.authorized_days::text, '')::text AS authorized_days
  FROM health.inpatient_stay s
 WHERE s.tenant_id = sqlc.arg('tenant_id')
   AND s.id = sqlc.arg('stay_id')
   AND s.case_id = sqlc.arg('case_id')
   AND s.provider_organization_id = sqlc.arg('provider_organization_id')
   AND s.authorization_id = sqlc.arg('authorization_id');

-- name: ClaimInpatientExtensions :many
SELECT e.authorization_id,
       COALESCE((SELECT sum(ai.approved_quantity)::text
                   FROM service.authorization_item ai
                  WHERE ai.tenant_id = e.tenant_id
                    AND ai.authorization_id = e.authorization_id), '')::text AS approved_days,
       (SELECT count(*) FROM service.authorization_item ai
         WHERE ai.tenant_id=e.tenant_id AND ai.authorization_id=e.authorization_id) AS item_count,
       (SELECT count(*) FROM service.authorization a
         JOIN service.service_request r ON r.tenant_id=a.tenant_id AND r.id=a.request_id
         JOIN service.service_request_version v ON v.tenant_id=r.tenant_id
           AND v.service_request_id=r.id AND v.version_no=r.current_version_no AND v.status='SUBMITTED'
         JOIN service.authorization_item ai ON ai.tenant_id=a.tenant_id AND ai.authorization_id=a.id
         JOIN service.service_request_item ri ON ri.tenant_id=ai.tenant_id AND ri.id=ai.request_item_id
           AND ri.service_request_version_id=v.id
         WHERE a.tenant_id=e.tenant_id AND a.id=e.authorization_id AND a.request_id=e.service_request_id
           AND r.request_type='PREAUTHORIZATION' AND ai.service_definition_id=sqlc.arg('service_definition_id')
           AND r.person_id=c.person_id AND r.program_id=c.program_id AND r.enrollment_id=c.enrollment_id
           AND r.provider_tenant_organization_id=s.provider_organization_id
           AND ri.service_definition_id=ai.service_definition_id AND ri.unit_type='NIGHT'
           AND (SELECT count(*) FROM service.service_request_item x
                WHERE x.tenant_id=v.tenant_id AND x.service_request_version_id=v.id)=1) AS matching_item_count
  FROM health.stay_extension e
  JOIN health.inpatient_stay s ON s.tenant_id=e.tenant_id AND s.id=e.stay_id
  JOIN health.health_case c ON c.tenant_id=s.tenant_id AND c.id=s.case_id
 WHERE e.tenant_id = sqlc.arg('tenant_id')
   AND e.stay_id = sqlc.arg('stay_id')
   AND e.status = 'APPROVED'
 ORDER BY e.sequence_no;

-- name: ClaimInpatientOriginalItems :many
-- The one original admitted line and its authorization prove which service the stay
-- reserved, independent of a later program setting or a catalogue code.
SELECT ai.service_definition_id, ri.unit_type
  FROM health.inpatient_stay s
  JOIN health.health_case c ON c.tenant_id=s.tenant_id AND c.id=s.case_id
  JOIN service.authorization a ON a.tenant_id=s.tenant_id AND a.id=s.authorization_id
    AND a.request_id=s.service_request_id
  JOIN service.service_request r ON r.tenant_id=s.tenant_id AND r.id=s.service_request_id
    AND r.person_id=c.person_id AND r.program_id=c.program_id AND r.enrollment_id=c.enrollment_id
    AND r.provider_tenant_organization_id=s.provider_organization_id
  JOIN service.service_request_version v ON v.tenant_id=r.tenant_id AND v.service_request_id=r.id
    AND v.version_no=r.current_version_no AND v.status='SUBMITTED'
  JOIN service.authorization_item ai ON ai.tenant_id=a.tenant_id AND ai.authorization_id=a.id
  JOIN service.service_request_item ri ON ri.tenant_id=ai.tenant_id AND ri.id=ai.request_item_id
    AND ri.service_request_version_id=v.id AND ri.service_definition_id=ai.service_definition_id
 WHERE s.tenant_id=sqlc.arg('tenant_id') AND s.id=sqlc.arg('stay_id') AND s.case_id=sqlc.arg('case_id')
   AND s.provider_organization_id=sqlc.arg('provider_organization_id') AND s.authorization_id=sqlc.arg('authorization_id')
   AND r.request_type='PREAUTHORIZATION' AND ri.unit_type='NIGHT'
   AND (SELECT count(*) FROM service.authorization_item x WHERE x.tenant_id=a.tenant_id AND x.authorization_id=a.id)=1
   AND (SELECT count(*) FROM service.service_request_item x WHERE x.tenant_id=v.tenant_id AND x.service_request_version_id=v.id)=1;

-- name: CreateClaimLineAllocation :exec
INSERT INTO claim.claim_line_authorization_allocation
    (tenant_id, version_id, line_id, authorization_id, allocation_order,
     planned_quantity, applied_quantity, idempotency_key)
VALUES (sqlc.arg('tenant_id'), sqlc.arg('version_id'), sqlc.arg('line_id'),
        sqlc.arg('authorization_id'), sqlc.arg('allocation_order'),
        sqlc.arg('planned_quantity'), sqlc.arg('applied_quantity'), sqlc.arg('idempotency_key'));

-- name: ListClaimVersionAllocations :many
SELECT a.version_id, a.line_id, a.authorization_id, a.allocation_order,
       a.planned_quantity::text AS planned_quantity,
       a.applied_quantity::text AS applied_quantity, a.idempotency_key,
       l.service_definition_id
  FROM claim.claim_line_authorization_allocation a
  JOIN claim.claim_line l ON l.tenant_id = a.tenant_id AND l.id = a.line_id
 WHERE a.tenant_id = sqlc.arg('tenant_id') AND a.version_id = sqlc.arg('version_id')
 ORDER BY l.line_no, a.allocation_order;



-- name: ClaimCaseType :one
SELECT case_type FROM health.health_case
 WHERE tenant_id = sqlc.arg('tenant_id') AND id = sqlc.arg('case_id');
