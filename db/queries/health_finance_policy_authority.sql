-- The caller already holds platform.tenant FOR UPDATE and has checked ACTIVE.
-- name: LockHealthFinancePolicySession :one
SELECT actor_id, active_tenant_id, client_type, last_seen_at, expires_at,
       step_up_until, revoked_at
  FROM iam.session
 WHERE id_hash = sqlc.arg('id_hash')
 FOR SHARE;

-- name: LockHealthFinancePolicyMembership :one
SELECT a.actor_type, a.status AS actor_status, m.membership_status
  FROM iam.tenant_membership m
  JOIN iam.actor a ON a.id = m.actor_id
 WHERE m.tenant_id = sqlc.arg('tenant_id')
   AND m.id = sqlc.arg('membership_id')
   AND m.actor_id = sqlc.arg('actor_id')
 FOR SHARE OF a, m;

-- Lock every potentially relevant grant, even one that has already expired. Its
-- validity is evaluated only after every row-lock wait has completed.
-- name: LockHealthFinancePolicyGrants :many
SELECT g.id, rp.permission_code
  FROM iam.access_grant g
  JOIN iam.role_permission rp
    ON rp.tenant_id = g.tenant_id AND rp.role_id = g.role_id
 WHERE g.tenant_id = sqlc.arg('tenant_id')
   AND g.tenant_membership_id = sqlc.arg('membership_id')
   AND g.scope_type = 'TENANT'
   AND rp.permission_code IN ('health_finance_policy.read',
                              'health_finance_policy.draft',
                              'health_finance_policy.publish')
 ORDER BY g.id, rp.permission_code
 FOR SHARE OF g, rp;

-- name: HealthFinancePolicyAuthorityNow :one
SELECT clock_timestamp()::timestamptz;

-- The preceding queries retain locks through the caller's transaction. This
-- re-evaluates membership and grant periods at one post-wait database instant.
-- name: RecheckHealthFinancePolicyEvidence :one
SELECT EXISTS (
         SELECT 1 FROM iam.tenant_membership m
          WHERE m.tenant_id = sqlc.arg('tenant_id')
            AND m.id = sqlc.arg('membership_id')
            AND m.valid_period @> sqlc.arg('at_time')::timestamptz::date
       ) AS membership_current,
       EXISTS (
         SELECT 1 FROM iam.access_grant g
         JOIN iam.role_permission rp
           ON rp.tenant_id = g.tenant_id AND rp.role_id = g.role_id
          WHERE g.tenant_id = sqlc.arg('tenant_id')
            AND g.tenant_membership_id = sqlc.arg('membership_id')
            AND g.scope_type = 'TENANT'
            AND g.valid_period @> sqlc.arg('at_time')::timestamptz
            AND rp.permission_code = 'health_finance_policy.read'
       ) AS can_read,
       EXISTS (
         SELECT 1 FROM iam.access_grant g
         JOIN iam.role_permission rp
           ON rp.tenant_id = g.tenant_id AND rp.role_id = g.role_id
          WHERE g.tenant_id = sqlc.arg('tenant_id')
            AND g.tenant_membership_id = sqlc.arg('membership_id')
            AND g.scope_type = 'TENANT'
            AND g.valid_period @> sqlc.arg('at_time')::timestamptz
            AND rp.permission_code = 'health_finance_policy.draft'
       ) AS can_draft,
       EXISTS (
         SELECT 1 FROM iam.access_grant g
         JOIN iam.role_permission rp
           ON rp.tenant_id = g.tenant_id AND rp.role_id = g.role_id
          WHERE g.tenant_id = sqlc.arg('tenant_id')
            AND g.tenant_membership_id = sqlc.arg('membership_id')
            AND g.scope_type = 'TENANT'
            AND g.valid_period @> sqlc.arg('at_time')::timestamptz
            AND rp.permission_code = 'health_finance_policy.publish'
       ) AS can_publish;
