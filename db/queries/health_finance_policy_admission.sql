-- Captures the tenant zone, published head and both health legacy rows in one
-- statement snapshot. Sensitive value_json never enters the returned JSON.
-- name: HealthFinancePolicyAdmissionSnapshot :one
SELECT
 coalesce((SELECT t.default_time_zone::text FROM platform.tenant t
   WHERE t.id=sqlc.arg('tenant_id')), '')::text AS tenant_zone,
 coalesce((SELECT h.schedule_id::text FROM platform.health_finance_policy_head h
   WHERE h.tenant_id=sqlc.arg('tenant_id')), '')::text AS schedule_id,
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
      'health.inpatient.backdate_days',
      'health.inpatient.future_days']::text[])) AS legacy_settings;
