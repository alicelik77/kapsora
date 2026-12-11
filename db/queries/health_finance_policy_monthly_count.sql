-- name: HealthFinancePolicyMonthlyCountInsertException :exec
INSERT INTO platform.health_finance_policy_monthly_count_exception
 (tenant_id,rule_id,schedule_id,definition_version,date_basis,cohort,population_grouping,statuses,count_mode,population_timing,source_relation,member_mode,threshold_exclusive,waive)
VALUES(@tenant_id,@rule_id,@schedule_id,@definition_version,@date_basis,@cohort,@population_grouping,@statuses,@count_mode,@population_timing,@source_relation,@member_mode,@threshold_exclusive,@waive);

-- name: HealthFinancePolicyMonthlyCountLoadExceptions :many
SELECT rule_id,definition_version,date_basis,cohort,population_grouping,statuses,count_mode,population_timing,source_relation,member_mode,threshold_exclusive,waive
 FROM platform.health_finance_policy_monthly_count_exception WHERE tenant_id=sqlc.arg(tenant_id) AND schedule_id=sqlc.arg(schedule_id);

-- name: HealthFinancePolicyMonthlyCountActivation :one
SELECT id,checked_count_schedule_id,checked_count_activation_id,checked_eligibility_publication_id,checked_eligibility_activation_id,captured_zone,created_at
 FROM platform.health_finance_policy_monthly_count_activation WHERE tenant_id=sqlc.arg(tenant_id);

-- name: HealthFinancePolicyMonthlyCountInsertActivation :exec
INSERT INTO platform.health_finance_policy_monthly_count_activation
 (id,tenant_id,checked_count_schedule_id,checked_count_activation_id,checked_eligibility_publication_id,checked_eligibility_activation_id,actor_id,membership_id,captured_zone,acknowledgement_code,review_fingerprint,reason_code)
VALUES(@id,@tenant_id,@checked_count_schedule_id,@checked_count_activation_id,@checked_eligibility_publication_id,@checked_eligibility_activation_id,@actor_id,@membership_id,@captured_zone,@acknowledgement_code,@review_fingerprint,@reason_code);

-- name: HealthFinancePolicyMonthlyCountGetReceipt :one
SELECT request_hash,result_body FROM platform.health_finance_policy_monthly_count_receipt
 WHERE tenant_id=sqlc.arg(tenant_id) AND actor_id=sqlc.arg(actor_id) AND key_hash=sqlc.arg(key_hash);

-- name: HealthFinancePolicyMonthlyCountInsertReceipt :exec
INSERT INTO platform.health_finance_policy_monthly_count_receipt
 (tenant_id,actor_id,membership_id,key_hash,request_hash,result_body)
VALUES(@tenant_id,@actor_id,@membership_id,@key_hash,@request_hash,@result_body);

-- name: HealthFinancePolicyMonthlyCountCoupledEpoch :one
WITH epoch_time AS MATERIALIZED (SELECT clock_timestamp() AS captured_at)
SELECT epoch_time.captured_at,coalesce(t.default_time_zone,'')::text AS tenant_zone,
 ca.id AS count_activation_id,ch.schedule_id AS count_schedule_id,
 ea.id AS eligibility_activation_id,ep.id AS eligibility_publication_id,ep.schedule_id AS eligibility_schedule_id,
 ma.id AS monthly_activation_id,ma.captured_zone AS monthly_zone,
 (CASE WHEN ma.id IS NULL THEN true ELSE EXISTS(SELECT 1 FROM directory.tenant_organization p WHERE p.tenant_id=sqlc.arg(tenant_id) AND p.id=sqlc.arg(payer_id)
   AND p.relationship_role='PAYER' AND p.status='ACTIVE' AND p.valid_period @> (epoch_time.captured_at AT TIME ZONE t.default_time_zone)::date) END)::boolean AS payer_valid
 FROM platform.tenant t CROSS JOIN epoch_time
 LEFT JOIN platform.health_finance_policy_batch_count_activation ca ON ca.tenant_id=t.id
 LEFT JOIN platform.health_finance_policy_head ch ON ch.tenant_id=t.id
 LEFT JOIN platform.health_finance_policy_batch_eligibility_activation ea ON ea.tenant_id=t.id
 LEFT JOIN platform.health_finance_policy_batch_eligibility_head eh ON eh.tenant_id=t.id
 LEFT JOIN platform.health_finance_policy_batch_eligibility_publication ep ON ep.tenant_id=eh.tenant_id AND ep.id=eh.publication_id
 LEFT JOIN platform.health_finance_policy_monthly_count_activation ma ON ma.tenant_id=t.id
 WHERE t.id=sqlc.arg(tenant_id);
