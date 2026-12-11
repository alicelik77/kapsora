-- name: HealthFinancePolicyBatchEligibilityInsertDecision :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_decision
 (id,tenant_id,batch_id,consumer,batch_row_version,activation_id,publication_id,schedule_id,rule_id,period_from,period_to,origin,grouping,member_count,source_count,proof_hash)
VALUES(@id,@tenant_id,@batch_id,@consumer,@batch_row_version,@activation_id,@publication_id,@schedule_id,@rule_id,@period_from,@period_to,@origin,@grouping,@member_count,@source_count,@proof_hash);

-- name: HealthFinancePolicyBatchEligibilityInsertMember :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_member
 (tenant_id,decision_id,invoice_id,invoice_row_version,invoice_date,exception_id)
VALUES(@tenant_id,@decision_id,@invoice_id,@invoice_row_version,@invoice_date,@exception_id);

-- name: HealthFinancePolicyBatchEligibilityInsertSource :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_source
 (tenant_id,decision_id,invoice_id,claim_id,claim_version_no,claim_row_version,case_id,case_row_version,case_type,source_id,source_type,source_row_version)
VALUES(@tenant_id,@decision_id,@invoice_id,@claim_id,@claim_version_no,@claim_row_version,@case_id,@case_row_version,@case_type,@source_id,@source_type,@source_row_version);

-- name: HealthFinancePolicyBatchEligibilitySealDecision :exec
UPDATE platform.health_finance_policy_batch_eligibility_decision SET sealed=true
WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id) AND sealed=false;

-- name: HealthFinancePolicyBatchEligibilityRuntimeEpoch :one
SELECT a.id AS activation_id,p.id AS publication_id,p.schedule_id,
 (sqlc.narg(payer_id)::uuid IS NULL OR EXISTS(
  SELECT 1 FROM directory.tenant_organization o WHERE o.tenant_id=t.tenant_id AND o.id=sqlc.narg(payer_id)::uuid
   AND o.relationship_role='PAYER' AND o.status='ACTIVE' AND o.valid_period @> clock_timestamp()::date))::boolean AS payer_current
 FROM (SELECT sqlc.arg(tenant_id)::uuid AS tenant_id) t
 LEFT JOIN platform.health_finance_policy_batch_eligibility_activation a ON a.tenant_id=t.tenant_id
 LEFT JOIN platform.health_finance_policy_batch_eligibility_head h ON h.tenant_id=t.tenant_id
 LEFT JOIN platform.health_finance_policy_batch_eligibility_publication p ON p.tenant_id=h.tenant_id AND p.id=h.publication_id;

-- name: HealthFinancePolicyBatchEligibilityLoadScheduleCore :one
SELECT sealed,rule_count,schema_version FROM platform.health_finance_policy_batch_eligibility_schedule
 WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id);

-- name: HealthFinancePolicyBatchEligibilityLoadRules :many
SELECT id,payer_id,effective_from::text AS effective_from,coalesce(effective_to::text,'')::text AS effective_to,grouping,exception_count
 FROM platform.health_finance_policy_batch_eligibility_rule
 WHERE tenant_id=sqlc.arg(tenant_id) AND schedule_id=sqlc.arg(schedule_id) ORDER BY ordinal;

-- name: HealthFinancePolicyBatchEligibilityLoadExceptions :many
SELECT id,source_from::text AS source_from,source_to::text AS source_to,target_from::text AS target_from,target_to::text AS target_to
 FROM platform.health_finance_policy_batch_eligibility_exception
 WHERE tenant_id=sqlc.arg(tenant_id) AND rule_id=sqlc.arg(rule_id) ORDER BY ordinal;

-- name: HealthFinancePolicyBatchEligibilityHead :one
SELECT p.id AS publication_id,p.schedule_id,
 EXISTS(SELECT 1 FROM platform.health_finance_policy_batch_eligibility_activation a WHERE a.tenant_id=sqlc.arg(tenant_id)::uuid) AS active
 FROM (SELECT sqlc.arg(tenant_id)::uuid AS tenant_id) t
 LEFT JOIN platform.health_finance_policy_batch_eligibility_head h ON h.tenant_id=t.tenant_id
 LEFT JOIN platform.health_finance_policy_batch_eligibility_publication p ON p.tenant_id=h.tenant_id AND p.id=h.publication_id;

-- name: HealthFinancePolicyBatchEligibilityScheduleDetail :one
SELECT s.id,s.base_publication_id,s.author_id,s.reason_code,s.created_at,s.rule_count,s.schema_version,s.sealed,s.source_evidence,
 EXISTS(SELECT 1 FROM platform.health_finance_policy_batch_eligibility_publication p WHERE p.tenant_id=s.tenant_id AND p.schedule_id=s.id) AS published
 FROM platform.health_finance_policy_batch_eligibility_schedule s
 WHERE s.tenant_id=sqlc.arg(tenant_id) AND s.id=sqlc.arg(id);

-- name: HealthFinancePolicyBatchEligibilityListSchedules :many
SELECT s.id,s.base_publication_id,s.author_id,s.rule_count,s.schema_version,s.created_at,
 EXISTS(SELECT 1 FROM platform.health_finance_policy_batch_eligibility_publication p WHERE p.tenant_id=s.tenant_id AND p.schedule_id=s.id) AS published
 FROM platform.health_finance_policy_batch_eligibility_schedule s
 WHERE s.tenant_id=sqlc.arg(tenant_id) AND (sqlc.narg(before_id)::uuid IS NULL OR s.id<sqlc.narg(before_id)::uuid)
 ORDER BY s.id DESC LIMIT sqlc.arg(page_size);

-- name: HealthFinancePolicyBatchEligibilityGetReceipt :one
SELECT request_hash,result_body FROM platform.health_finance_policy_batch_eligibility_receipt
 WHERE tenant_id=sqlc.arg(tenant_id) AND actor_id=sqlc.arg(actor_id) AND operation_code=sqlc.arg(operation_code) AND key_hash=sqlc.arg(key_hash);

-- name: HealthFinancePolicyBatchEligibilityInsertReceipt :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_receipt
 (tenant_id,actor_id,membership_id,operation_code,key_hash,request_hash,result_body)
 VALUES(sqlc.arg(tenant_id),sqlc.arg(actor_id),sqlc.arg(membership_id),sqlc.arg(operation_code),sqlc.arg(key_hash),sqlc.arg(request_hash),sqlc.arg(result_body));

-- name: HealthFinancePolicyBatchEligibilityInsertSchedule :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_schedule
 (id,tenant_id,author_id,membership_id,base_publication_id,reason_code,rule_count,schema_version,source_evidence)
 VALUES(sqlc.arg(id),sqlc.arg(tenant_id),sqlc.arg(author_id),sqlc.arg(membership_id),sqlc.narg(base_publication_id),sqlc.arg(reason_code),sqlc.arg(rule_count),sqlc.arg(schema_version),sqlc.arg(source_evidence));

-- name: HealthFinancePolicyBatchEligibilityInsertRule :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_rule
 (id,tenant_id,schedule_id,ordinal,payer_id,effective_from,effective_to,grouping,exception_count)
 VALUES(sqlc.arg(id),sqlc.arg(tenant_id),sqlc.arg(schedule_id),sqlc.arg(ordinal),sqlc.narg(payer_id),sqlc.arg(effective_from),sqlc.narg(effective_to),sqlc.arg(grouping),sqlc.arg(exception_count));

-- name: HealthFinancePolicyBatchEligibilityInsertException :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_exception
 (id,tenant_id,rule_id,ordinal,source_from,source_to,target_from,target_to)
 VALUES(sqlc.arg(id),sqlc.arg(tenant_id),sqlc.arg(rule_id),sqlc.arg(ordinal),sqlc.arg(source_from),sqlc.arg(source_to),sqlc.arg(target_from),sqlc.arg(target_to));

-- name: HealthFinancePolicyBatchEligibilitySealSchedule :exec
UPDATE platform.health_finance_policy_batch_eligibility_schedule SET sealed=true
 WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id) AND sealed=false;

-- name: HealthFinancePolicyBatchEligibilityInsertPublication :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_publication
 (id,tenant_id,schedule_id,previous_publication_id,published_by,membership_id,reason_code)
 VALUES(sqlc.arg(id),sqlc.arg(tenant_id),sqlc.arg(schedule_id),sqlc.narg(previous_publication_id),sqlc.arg(published_by),sqlc.arg(membership_id),sqlc.arg(reason_code));

-- name: HealthFinancePolicyBatchEligibilityUpsertHead :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_head(tenant_id,publication_id)
 VALUES(sqlc.arg(tenant_id),sqlc.arg(publication_id))
 ON CONFLICT(tenant_id) DO UPDATE SET publication_id=EXCLUDED.publication_id;

-- name: HealthFinancePolicyBatchEligibilityGetActivation :one
SELECT id,checked_publication_id FROM platform.health_finance_policy_batch_eligibility_activation
 WHERE tenant_id=sqlc.arg(tenant_id);

-- name: HealthFinancePolicyBatchEligibilityGetPublicationAuthor :one
SELECT s.author_id FROM platform.health_finance_policy_batch_eligibility_publication p
 JOIN platform.health_finance_policy_batch_eligibility_schedule s ON s.tenant_id=p.tenant_id AND s.id=p.schedule_id
 WHERE p.tenant_id=sqlc.arg(tenant_id) AND p.id=sqlc.arg(id);

-- name: HealthFinancePolicyBatchEligibilityInsertActivation :exec
INSERT INTO platform.health_finance_policy_batch_eligibility_activation
 (id,tenant_id,checked_publication_id,actor_id,membership_id,acknowledgement_code,review_fingerprint,reason_code)
 VALUES(sqlc.arg(id),sqlc.arg(tenant_id),sqlc.arg(checked_publication_id),sqlc.arg(actor_id),sqlc.arg(membership_id),sqlc.arg(acknowledgement_code),sqlc.arg(review_fingerprint),sqlc.arg(reason_code));
-- name: HealthFinancePolicyBatchEligibilityScheduleSchemaVersion :one
SELECT schema_version FROM platform.health_finance_policy_batch_eligibility_schedule
 WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id);

-- name: HealthFinancePolicyBatchEligibilityScheduleHasSourceEvidence :one
SELECT (jsonb_array_length(source_evidence)>0)::boolean FROM platform.health_finance_policy_batch_eligibility_schedule
 WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id);
