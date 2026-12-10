-- One statement snapshot binds the head, exact zone and both legacy source identities.
-- Raw sensitive values are never returned.
-- name: HealthFinancePolicyAdmissionActivationSnapshot :one
SELECT
 coalesce((SELECT t.default_time_zone::text FROM platform.tenant t WHERE t.id=sqlc.arg('tenant_id')), '')::text AS tenant_zone,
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
    AND s.setting_key=ANY(ARRAY['health.inpatient.backdate_days','health.inpatient.future_days']::text[])) AS legacy_settings;

-- name: HealthFinancePolicyGetAdmissionActivation :one
SELECT id, checked_schedule_id, tenant_zone, date_basis, date_transition_ack, created_at
 FROM platform.health_finance_policy_admission_activation WHERE tenant_id=sqlc.arg('tenant_id');

-- name: HealthFinancePolicyInsertAdmissionActivation :exec
INSERT INTO platform.health_finance_policy_admission_activation
 (id,tenant_id,checked_schedule_id,tenant_zone,date_basis,date_transition_ack,actor_id,membership_id,reason_code,validator_version,
 backdate_source_status,backdate_normalized_value,backdate_row_version,backdate_created_at,backdate_updated_at,
 future_source_status,future_normalized_value,future_row_version,future_created_at,future_updated_at,
 coverage_date_partitions,review_fingerprint)
 VALUES (sqlc.arg('id'),sqlc.arg('tenant_id'),sqlc.arg('checked_schedule_id'),sqlc.arg('tenant_zone'),sqlc.arg('date_basis'),sqlc.arg('date_transition_ack'),
 sqlc.arg('actor_id'),sqlc.arg('membership_id'),sqlc.arg('reason_code'),sqlc.arg('validator_version'),
 sqlc.arg('backdate_source_status'),sqlc.arg('backdate_normalized_value'),sqlc.narg('backdate_row_version'),sqlc.narg('backdate_created_at'),sqlc.narg('backdate_updated_at'),
 sqlc.arg('future_source_status'),sqlc.arg('future_normalized_value'),sqlc.narg('future_row_version'),sqlc.narg('future_created_at'),sqlc.narg('future_updated_at'),
 sqlc.arg('coverage_date_partitions'),sqlc.arg('review_fingerprint'));
