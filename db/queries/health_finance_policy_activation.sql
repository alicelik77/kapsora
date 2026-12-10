-- Activation readiness reads the same scalar projection consumed by billing/settings.Load.
-- name: HealthFinancePolicyActivationLegacyRows :many
SELECT tenant_id, setting_key, coalesce((value_json #>> '{}')::text,'')::text AS scalar_value,
       (value_json #>> '{}') IS NULL AS scalar_is_null,
       CASE WHEN is_sensitive THEN '' ELSE value_json::text END AS raw_value_json,
       is_sensitive, row_version, created_at, updated_at
 FROM platform.tenant_setting
 WHERE tenant_id=sqlc.arg('tenant_id')
   AND setting_key = ANY(sqlc.arg('setting_keys')::text[])
 ORDER BY setting_key;

-- name: HealthFinancePolicyListInvoiceActivations :many
SELECT id, field_key, currency_selector, checked_schedule_id, created_at
 FROM platform.health_finance_policy_invoice_activation
 WHERE tenant_id=sqlc.arg('tenant_id') ORDER BY field_key,currency_selector;

-- name: HealthFinancePolicyGetInvoiceActivation :one
SELECT id FROM platform.health_finance_policy_invoice_activation
 WHERE tenant_id=sqlc.arg('tenant_id') AND field_key=sqlc.arg('field_key')
   AND currency_selector=sqlc.arg('currency_selector');

-- name: HealthFinancePolicyInsertInvoiceActivation :exec
INSERT INTO platform.health_finance_policy_invoice_activation
 (id,tenant_id,field_key,currency_selector,checked_schedule_id,actor_id,membership_id,
  reason_code,validator_version,legacy_source_status,legacy_normalized_value,
  legacy_row_version,legacy_created_at,legacy_updated_at,coverage_date_partitions,
  coverage_payer_contexts,review_fingerprint)
 VALUES(sqlc.arg('id'),sqlc.arg('tenant_id'),sqlc.arg('field_key'),sqlc.arg('currency_selector'),
 sqlc.arg('checked_schedule_id'),sqlc.arg('actor_id'),sqlc.arg('membership_id'),
 sqlc.arg('reason_code'),sqlc.arg('validator_version'),sqlc.arg('legacy_source_status'),
 sqlc.arg('legacy_normalized_value'),sqlc.narg('legacy_row_version'),
 sqlc.narg('legacy_created_at'),sqlc.narg('legacy_updated_at'),
 sqlc.arg('coverage_date_partitions'),sqlc.arg('coverage_payer_contexts'),
 sqlc.arg('review_fingerprint'));
