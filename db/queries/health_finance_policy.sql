-- Read-only legacy inventory. Caller binds tenant through db.WithTenantTx.
-- name: ListHealthFinanceLegacySettings :many
SELECT tenant_id, setting_key,
       CASE WHEN is_sensitive THEN '' ELSE value_json::text END AS raw_value_json,
       is_sensitive, row_version, created_at, updated_at
  FROM platform.tenant_setting
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND setting_key = ANY(sqlc.arg('setting_keys')::text[])
 ORDER BY setting_key;

-- name: HealthFinancePolicyLockParent :one
SELECT status FROM platform.tenant WHERE id=sqlc.arg('tenant_id') FOR UPDATE;

-- name: HealthFinancePolicyGetReceipt :one
SELECT request_hash,result_body FROM platform.health_finance_policy_command_receipt
 WHERE tenant_id=sqlc.arg('tenant_id') AND actor_id=sqlc.arg('actor_id')
 AND operation_code=sqlc.arg('operation_code') AND key_hash=sqlc.arg('key_hash');

-- name: HealthFinancePolicyInsertReceipt :exec
INSERT INTO platform.health_finance_policy_command_receipt
 (tenant_id,actor_id,membership_id,operation_code,key_hash,request_hash,result_body)
 VALUES(sqlc.arg('tenant_id'),sqlc.arg('actor_id'),sqlc.arg('membership_id'),sqlc.arg('operation_code'),sqlc.arg('key_hash'),sqlc.arg('request_hash'),sqlc.arg('result_body'));

-- name: HealthFinancePolicyGetHead :one
SELECT schedule_id,row_version FROM platform.health_finance_policy_head
 WHERE tenant_id=sqlc.arg('tenant_id');

-- name: HealthFinancePolicyLockPayer :one
SELECT id FROM directory.tenant_organization WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('payer_id') FOR SHARE;

-- name: HealthFinancePolicyCheckPayer :one
SELECT relationship_role='PAYER' AND status='ACTIVE' AND valid_period @> clock_timestamp()::date AS is_current
 FROM directory.tenant_organization WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('payer_id');

-- name: HealthFinancePolicyInsertContent :exec
INSERT INTO platform.health_finance_policy_content
 (id,tenant_id,field_key,scope_type,payer_id,value_integer,value_boolean,value_money,currency_code,created_by,membership_id,source_evidence)
 VALUES(sqlc.arg('id'),sqlc.arg('tenant_id'),sqlc.arg('field_key'),sqlc.arg('scope_type'),sqlc.narg('payer_id'),sqlc.narg('value_integer'),sqlc.narg('value_boolean'),sqlc.narg('value_money'),sqlc.narg('currency_code'),sqlc.arg('created_by'),sqlc.arg('membership_id'),sqlc.arg('source_evidence'));

-- name: HealthFinancePolicyGetContent :one
SELECT field_key,scope_type,payer_id,value_integer,value_boolean,coalesce(value_money::text,'')::text AS value_money,currency_code,created_by,source_evidence
 FROM platform.health_finance_policy_content WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('id');

-- name: HealthFinancePolicyInsertSchedule :exec
INSERT INTO platform.health_finance_policy_schedule
 (id,tenant_id,expected_head_id,entry_count,created_by,membership_id,reason_code)
 VALUES(sqlc.arg('id'),sqlc.arg('tenant_id'),sqlc.narg('expected_head_id'),sqlc.arg('entry_count'),sqlc.arg('created_by'),sqlc.arg('membership_id'),sqlc.arg('reason_code'));

-- name: HealthFinancePolicyInsertEntry :exec
INSERT INTO platform.health_finance_policy_schedule_entry
 (tenant_id,schedule_id,ordinal,content_id,effective_from,effective_to)
 VALUES(sqlc.arg('tenant_id'),sqlc.arg('schedule_id'),sqlc.arg('ordinal'),sqlc.arg('content_id'),sqlc.arg('effective_from')::date,sqlc.narg('effective_to')::date);

-- name: HealthFinancePolicyGetSchedule :one
SELECT s.expected_head_id,s.entry_count,s.created_by,
 EXISTS(SELECT 1 FROM platform.health_finance_policy_publication p WHERE p.tenant_id=s.tenant_id AND p.schedule_id=s.id) AS published
 FROM platform.health_finance_policy_schedule s WHERE s.tenant_id=sqlc.arg('tenant_id') AND s.id=sqlc.arg('id');

-- name: HealthFinancePolicyGetEntries :many
SELECT ordinal,content_id,effective_from,effective_to
 FROM platform.health_finance_policy_schedule_entry
 WHERE tenant_id=sqlc.arg('tenant_id') AND schedule_id=sqlc.arg('schedule_id') ORDER BY ordinal;

-- name: HealthFinancePolicyScheduleHasSourceEvidence :one
SELECT EXISTS(SELECT 1 FROM platform.health_finance_policy_schedule_entry e
 JOIN platform.health_finance_policy_content c ON c.tenant_id=e.tenant_id AND c.id=e.content_id
 WHERE e.tenant_id=sqlc.arg('tenant_id') AND e.schedule_id=sqlc.arg('schedule_id')
 AND jsonb_array_length(c.source_evidence)>0)::boolean;

-- Runtime shadow hydration of one previously captured immutable revision. The explicit
-- tenant predicates on both sides prevent foreign content even under an admin test role.
-- name: HealthFinancePolicyObserveEntries :many
SELECT e.ordinal, e.content_id, e.effective_from::text AS effective_from,
       coalesce(e.effective_to::text, '')::text AS effective_to, c.field_key, c.scope_type, c.payer_id,
       c.currency_code, coalesce(c.value_integer::text, c.value_boolean::text,
       c.value_money::text, '')::text AS value_text
  FROM platform.health_finance_policy_schedule_entry e
  JOIN platform.health_finance_policy_content c
    ON c.tenant_id=e.tenant_id AND c.id=e.content_id
 WHERE e.tenant_id=sqlc.arg('tenant_id') AND e.schedule_id=sqlc.arg('schedule_id')
 ORDER BY e.ordinal;

-- name: HealthFinancePolicyInsertPublication :exec
INSERT INTO platform.health_finance_policy_publication
 (id,tenant_id,schedule_id,previous_schedule_id,published_by,membership_id,reason_code)
 VALUES(sqlc.arg('id'),sqlc.arg('tenant_id'),sqlc.arg('schedule_id'),sqlc.narg('previous_schedule_id'),sqlc.arg('published_by'),sqlc.arg('membership_id'),sqlc.arg('reason_code'));

-- name: HealthFinancePolicyInsertFirstHead :exec
INSERT INTO platform.health_finance_policy_head(tenant_id,schedule_id)
 VALUES(sqlc.arg('tenant_id'),sqlc.arg('schedule_id'));

-- name: HealthFinancePolicyCASHead :execrows
UPDATE platform.health_finance_policy_head SET schedule_id=sqlc.arg('schedule_id')
 WHERE tenant_id=sqlc.arg('tenant_id') AND row_version=sqlc.arg('row_version');

-- name: HealthFinancePolicyListContentIDs :many
SELECT id FROM platform.health_finance_policy_content
 WHERE tenant_id=sqlc.arg('tenant_id') AND (sqlc.narg('before_id')::uuid IS NULL OR id < sqlc.narg('before_id')::uuid)
 ORDER BY id DESC LIMIT sqlc.arg('page_size');

-- name: HealthFinancePolicyListSchedules :many
SELECT s.id,s.expected_head_id,s.created_by,s.entry_count,s.created_at,
 EXISTS(SELECT 1 FROM platform.health_finance_policy_publication p WHERE p.tenant_id=s.tenant_id AND p.schedule_id=s.id) AS published
 FROM platform.health_finance_policy_schedule s
 WHERE s.tenant_id=sqlc.arg('tenant_id') AND (sqlc.narg('before_id')::uuid IS NULL OR s.id < sqlc.narg('before_id')::uuid)
 ORDER BY s.id DESC LIMIT sqlc.arg('page_size');

-- name: HealthFinancePolicyListPayers :many
SELECT p.id,o.display_name FROM directory.tenant_organization p
 JOIN directory.organization o ON o.id=p.organization_id
 WHERE p.tenant_id=sqlc.arg('tenant_id') AND p.relationship_role='PAYER'
 AND p.status='ACTIVE' AND p.valid_period @> clock_timestamp()::date
 AND (sqlc.narg('before_id')::uuid IS NULL OR p.id < sqlc.narg('before_id')::uuid)
 ORDER BY p.id DESC LIMIT sqlc.arg('page_size');
