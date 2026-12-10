-- One PostgreSQL statement snapshot for invoice authority, head and the full
-- legacy billing group. Independent scalar subqueries avoid multiplying rows.
-- name: HealthFinancePolicyInvoiceSnapshot :one
SELECT
 coalesce((SELECT h.schedule_id::text FROM platform.health_finance_policy_head h
   WHERE h.tenant_id=sqlc.arg('tenant_id')), '')::text AS schedule_id,
 (SELECT coalesce(jsonb_agg(jsonb_build_object(
   'id', a.id, 'field_key', a.field_key, 'currency_selector', a.currency_selector)
   ORDER BY a.field_key,a.currency_selector), '[]'::jsonb)::text
  FROM platform.health_finance_policy_invoice_activation a
  WHERE a.tenant_id=sqlc.arg('tenant_id')) AS activations,
 (SELECT coalesce(jsonb_agg(jsonb_build_object(
   'key', s.setting_key,
   'scalar', (s.value_json #>> '{}')::text,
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
