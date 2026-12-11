-- One statement captures count activation, current published head and payer validity
-- inside the caller's tenant-bound transaction. Inactive needs no head or payer.
-- name: HealthFinancePolicyBatchCountRuntimeSnapshot :one
SELECT
 coalesce((SELECT a.id::text FROM platform.health_finance_policy_batch_count_activation a
   WHERE a.tenant_id=sqlc.arg('tenant_id')), '')::text AS activation_id,
 coalesce((SELECT a.checked_schedule_id::text FROM platform.health_finance_policy_batch_count_activation a
   WHERE a.tenant_id=sqlc.arg('tenant_id')), '')::text AS checked_schedule_id,
 coalesce((SELECT a.validator_version::text FROM platform.health_finance_policy_batch_count_activation a
   WHERE a.tenant_id=sqlc.arg('tenant_id')), '')::text AS validator_version,
 coalesce((SELECT h.schedule_id::text FROM platform.health_finance_policy_head h
   WHERE h.tenant_id=sqlc.arg('tenant_id')), '')::text AS schedule_id,
 (sqlc.arg('payer_id')::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR EXISTS (
   SELECT 1 FROM directory.tenant_organization p
   WHERE p.tenant_id=sqlc.arg('tenant_id') AND p.id=sqlc.arg('payer_id')
     AND p.relationship_role='PAYER' AND p.status='ACTIVE'
     AND p.valid_period @> clock_timestamp()::date))::boolean AS payer_valid;
