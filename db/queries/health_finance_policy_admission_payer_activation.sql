-- name: HealthFinancePolicyGetAdmissionPayerActivation :one
SELECT id,base_activation_id,checked_schedule_id,tenant_zone,context_version,created_at
 FROM platform.health_finance_policy_admission_payer_activation
 WHERE tenant_id=sqlc.arg('tenant_id');

-- name: HealthFinancePolicyInsertAdmissionPayerActivation :exec
INSERT INTO platform.health_finance_policy_admission_payer_activation
 (id,tenant_id,base_activation_id,checked_schedule_id,tenant_zone,context_version,
 actor_id,membership_id,reason_code,validator_version,coverage_date_partitions,
 coverage_payer_contexts,review_fingerprint)
 VALUES (sqlc.arg('id'),sqlc.arg('tenant_id'),sqlc.arg('base_activation_id'),
 sqlc.arg('checked_schedule_id'),sqlc.arg('tenant_zone'),sqlc.arg('context_version'),
 sqlc.arg('actor_id'),sqlc.arg('membership_id'),sqlc.arg('reason_code'),
 sqlc.arg('validator_version'),sqlc.arg('coverage_date_partitions'),
 sqlc.arg('coverage_payer_contexts'),sqlc.arg('review_fingerprint'));
