-- Capture the published head and all seven nullable billing loader rows together.
-- name: HealthFinancePolicyFinanceActivationSnapshot :one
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

-- name: HealthFinancePolicyListFinanceActivations :many
SELECT id, field_key, currency_selector, checked_schedule_id, created_at
 FROM platform.health_finance_policy_finance_activation
 WHERE tenant_id=sqlc.arg('tenant_id') ORDER BY field_key, currency_selector;

-- name: HealthFinancePolicyGetFinanceActivation :one
SELECT id, checked_schedule_id, validator_version, created_at
 FROM platform.health_finance_policy_finance_activation
 WHERE tenant_id=sqlc.arg('tenant_id') AND field_key=sqlc.arg('field_key') AND currency_selector=sqlc.arg('currency_selector');

-- name: HealthFinancePolicyInsertFinanceActivation :exec
INSERT INTO platform.health_finance_policy_finance_activation
 (id,tenant_id,field_key,currency_selector,checked_schedule_id,actor_id,membership_id,reason_code,validator_version,
 legacy_source_status,legacy_normalized_value,legacy_row_version,legacy_created_at,legacy_updated_at,
 coverage_date_partitions,coverage_payer_contexts,review_fingerprint)
 VALUES (sqlc.arg('id'),sqlc.arg('tenant_id'),sqlc.arg('field_key'),sqlc.arg('currency_selector'),sqlc.arg('checked_schedule_id'),
 sqlc.arg('actor_id'),sqlc.arg('membership_id'),sqlc.arg('reason_code'),sqlc.arg('validator_version'),
 sqlc.arg('legacy_source_status'),sqlc.arg('legacy_normalized_value'),sqlc.narg('legacy_row_version'),sqlc.narg('legacy_created_at'),sqlc.narg('legacy_updated_at'),
 sqlc.arg('coverage_date_partitions'),sqlc.arg('coverage_payer_contexts'),sqlc.arg('review_fingerprint'));
