-- One statement captures head and all seven billing loader rows, with sensitive raw suppressed.
-- name: HealthFinancePolicyBatchCountActivationSnapshot :one
SELECT
 coalesce((SELECT h.schedule_id::text FROM platform.health_finance_policy_head h WHERE h.tenant_id=sqlc.arg('tenant_id')), '')::text AS schedule_id,
 (SELECT coalesce(jsonb_agg(jsonb_build_object(
    'key',s.setting_key,
    'raw',CASE WHEN s.is_sensitive THEN NULL ELSE s.value_json END,
    'scalar',CASE WHEN s.is_sensitive THEN NULL ELSE (s.value_json #>> '{}') END,
    'sensitive',s.is_sensitive,
    'version',s.row_version,
    'created_at',s.created_at,
    'updated_at',s.updated_at) ORDER BY s.setting_key),'[]'::jsonb)::text
  FROM platform.tenant_setting s WHERE s.tenant_id=sqlc.arg('tenant_id')
    AND s.setting_key=ANY(ARRAY['billing.allocation_tolerance','billing.invoice_requires_image',
      'billing.batch_min_invoices','billing.batch_max_invoices','billing.batch_decision_threshold',
      'billing.settlement_checker_threshold','billing.reimbursement_duplicate_window_days']::text[])) AS legacy_settings;

-- name: HealthFinancePolicyGetBatchCountActivation :one
SELECT id, checked_schedule_id, created_at
 FROM platform.health_finance_policy_batch_count_activation WHERE tenant_id=sqlc.arg('tenant_id');

-- name: HealthFinancePolicyInsertBatchCountActivation :exec
INSERT INTO platform.health_finance_policy_batch_count_activation
 (id,tenant_id,checked_schedule_id,actor_id,membership_id,reason_code,validator_version,
 minimum_source_status,minimum_normalized_value,minimum_row_version,minimum_created_at,minimum_updated_at,
 maximum_source_status,maximum_normalized_value,maximum_row_version,maximum_created_at,maximum_updated_at,
 coverage_date_partitions,coverage_payer_contexts,review_fingerprint)
 VALUES (sqlc.arg('id'),sqlc.arg('tenant_id'),sqlc.arg('checked_schedule_id'),sqlc.arg('actor_id'),sqlc.arg('membership_id'),
 sqlc.arg('reason_code'),sqlc.arg('validator_version'),
 sqlc.arg('minimum_source_status'),sqlc.arg('minimum_normalized_value'),sqlc.narg('minimum_row_version'),sqlc.narg('minimum_created_at'),sqlc.narg('minimum_updated_at'),
 sqlc.arg('maximum_source_status'),sqlc.arg('maximum_normalized_value'),sqlc.narg('maximum_row_version'),sqlc.narg('maximum_created_at'),sqlc.narg('maximum_updated_at'),
 sqlc.arg('coverage_date_partitions'),sqlc.arg('coverage_payer_contexts'),sqlc.arg('review_fingerprint'));
