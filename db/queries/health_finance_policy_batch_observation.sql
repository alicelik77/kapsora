-- One statement snapshot for the batch command's tenant zone, published head,
-- payer context and complete legacy billing loader group. Payer validity uses
-- the existing policy payer-check semantics.
-- Sensitive JSON is removed before leaving PostgreSQL.
-- name: HealthFinancePolicyBatchSnapshot :one
WITH tenant_context AS (
 SELECT t.default_time_zone::text AS tenant_zone
 FROM platform.tenant t WHERE t.id=sqlc.arg('tenant_id')
)
SELECT
 coalesce((SELECT tenant_zone FROM tenant_context), '')::text AS tenant_zone,
 coalesce((SELECT h.schedule_id::text FROM platform.health_finance_policy_head h
   WHERE h.tenant_id=sqlc.arg('tenant_id')), '')::text AS schedule_id,
 (sqlc.arg('payer_id')::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR EXISTS (
   SELECT 1 FROM directory.tenant_organization p
   WHERE p.tenant_id=sqlc.arg('tenant_id') AND p.id=sqlc.arg('payer_id')
     AND p.relationship_role='PAYER' AND p.status='ACTIVE'
     AND p.valid_period @> clock_timestamp()::date))::boolean AS payer_valid,
 (SELECT coalesce(jsonb_agg(jsonb_build_object(
   'key', s.setting_key,
   'raw', CASE WHEN s.is_sensitive THEN NULL ELSE s.value_json END,
   'sensitive', s.is_sensitive,
   'version', s.row_version,
   'created_at', s.created_at,
   'updated_at', s.updated_at)
   ORDER BY s.setting_key), '[]'::jsonb)::text
  FROM platform.tenant_setting s
  WHERE s.tenant_id=sqlc.arg('tenant_id')
    AND s.setting_key = ANY(ARRAY[
      'billing.allocation_tolerance', 'billing.invoice_requires_image',
      'billing.batch_min_invoices', 'billing.batch_max_invoices',
      'billing.batch_decision_threshold', 'billing.settlement_checker_threshold',
      'billing.reimbursement_duplicate_window_days']::text[])) AS legacy_settings;
