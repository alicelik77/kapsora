-- name: HealthFinancePolicyMonthlyMemberFacts :many
SELECT i.id,i.row_version,
 (CASE WHEN sqlc.arg(date_basis)='INVOICE_DATE' THEN i.invoice_date ELSE (i.created_at AT TIME ZONE sqlc.arg(tenant_zone)::text)::date END)::text AS basis_date,
 i.status,i.provider_organization_id,i.payer_organization_id,i.domain_code,i.currency_code::text AS currency_code,
 coalesce(((CASE WHEN sqlc.arg(population_grouping)::text='HEALTH_CASE_TYPE' THEN claim.monthly_invoice_case_classification_json(i.tenant_id,i.id,i.provider_organization_id) ELSE NULL::jsonb END)->>'known')::boolean,false)::boolean AS classification_known,
 coalesce((CASE WHEN sqlc.arg(population_grouping)::text='HEALTH_CASE_TYPE' THEN claim.monthly_invoice_case_classification_json(i.tenant_id,i.id,i.provider_organization_id) ELSE NULL::jsonb END)->>'case_type','')::text AS case_type,
 coalesce((CASE WHEN sqlc.arg(population_grouping)::text='HEALTH_CASE_TYPE' THEN claim.monthly_invoice_case_classification_json(i.tenant_id,i.id,i.provider_organization_id) ELSE NULL::jsonb END)->'lineage','[]'::jsonb)::text AS lineage_json
 FROM billing.invoice i
 WHERE i.tenant_id=sqlc.arg(tenant_id) AND i.id=ANY(sqlc.arg(invoice_ids)::uuid[]) ORDER BY i.id;

-- name: HealthFinancePolicyMonthlyPopulationCounts :one
SELECT (count(*) FILTER(WHERE sqlc.arg(population_grouping)='NONE' OR (CASE WHEN sqlc.arg(population_grouping)::text='HEALTH_CASE_TYPE' THEN claim.monthly_invoice_case_classification_json(i.tenant_id,i.id,i.provider_organization_id) ELSE NULL::jsonb END)->>'case_type'=sqlc.arg(selected_class)::text))::bigint AS population_count,
 (count(*) FILTER(WHERE sqlc.arg(population_grouping)='HEALTH_CASE_TYPE' AND NOT coalesce(((CASE WHEN sqlc.arg(population_grouping)::text='HEALTH_CASE_TYPE' THEN claim.monthly_invoice_case_classification_json(i.tenant_id,i.id,i.provider_organization_id) ELSE NULL::jsonb END)->>'known')::boolean,false)))::bigint AS unknown_count
 FROM billing.invoice i
 WHERE i.tenant_id=sqlc.arg(tenant_id) AND i.payer_organization_id=sqlc.arg(payer_id)
  AND i.domain_code=sqlc.arg(domain_code) AND i.currency_code=sqlc.arg(currency_code)
  AND (sqlc.arg(cohort)='PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS' OR i.provider_organization_id=sqlc.arg(provider_id))
  AND i.status=ANY(sqlc.arg(statuses)::text[])
  AND (CASE WHEN sqlc.arg(date_basis)='INVOICE_DATE' THEN i.invoice_date ELSE (i.created_at AT TIME ZONE sqlc.arg(tenant_zone)::text)::date END)
   BETWEEN sqlc.arg(source_from)::date AND sqlc.arg(source_to)::date;

-- name: HealthFinancePolicyMonthlyInsertDecision :exec
INSERT INTO platform.health_finance_policy_monthly_count_decision
 (id,tenant_id,batch_id,batch_row_version,activation_id,count_activation_id,count_schedule_id,
 eligibility_activation_id,eligibility_publication_id,eligibility_schedule_id,eligibility_rule_id,
 definition_version,evaluator_version,query_version,captured_at,mvcc_snapshot,tenant_zone,
 provider_id,payer_id,domain_code,currency_code,source_from,source_to,target_from,target_to,command_local_date,
 date_basis,cohort,population_grouping,selected_case_type,statuses,count_mode,population_timing,source_relation,member_mode,
 threshold_exclusive,waive,population_count,selected_member_count,witness_count,witness_kind,
 original_minimum,original_maximum,effective_minimum,effective_maximum,applied,reason)
 VALUES(sqlc.arg(id),sqlc.arg(tenant_id),sqlc.arg(batch_id),sqlc.arg(batch_row_version),sqlc.arg(activation_id),sqlc.arg(count_activation_id),sqlc.arg(count_schedule_id),
 sqlc.arg(eligibility_activation_id),sqlc.arg(eligibility_publication_id),sqlc.arg(eligibility_schedule_id),sqlc.arg(eligibility_rule_id),
 sqlc.arg(definition_version),sqlc.arg(evaluator_version),'monthly-count-population-v1',sqlc.arg(captured_at),pg_current_snapshot()::text,sqlc.arg(tenant_zone),
 sqlc.arg(provider_id),sqlc.arg(payer_id),sqlc.arg(domain_code),sqlc.arg(currency_code),sqlc.arg(source_from)::date,sqlc.arg(source_to)::date,sqlc.arg(target_from)::date,sqlc.arg(target_to)::date,sqlc.arg(command_local_date)::date,
 sqlc.arg(date_basis),sqlc.arg(cohort),sqlc.arg(population_grouping),sqlc.narg(selected_case_type),sqlc.arg(statuses),sqlc.arg(count_mode),sqlc.arg(population_timing),sqlc.arg(source_relation),sqlc.arg(member_mode),
 sqlc.arg(threshold_exclusive),sqlc.arg(waive),sqlc.arg(population_count),sqlc.arg(selected_member_count),sqlc.arg(witness_count),sqlc.arg(witness_kind),
 sqlc.arg(original_minimum),sqlc.arg(original_maximum),sqlc.arg(effective_minimum),sqlc.arg(effective_maximum),sqlc.arg(applied),sqlc.arg(reason));

-- name: HealthFinancePolicyMonthlyInsertMembers :one
SELECT claim.insert_monthly_count_members(sqlc.arg(tenant_id)::uuid,sqlc.arg(decision_id)::uuid,sqlc.arg(date_basis)::text,
 sqlc.arg(tenant_zone)::text,sqlc.arg(population_grouping)::text,sqlc.arg(invoice_ids)::uuid[])::bigint AS inserted_count;
-- name: HealthFinancePolicyMonthlyInsertWitness :one
SELECT claim.insert_monthly_count_witness(sqlc.arg(tenant_id)::uuid,sqlc.arg(decision_id)::uuid,sqlc.arg(date_basis)::text,
 sqlc.arg(tenant_zone)::text,sqlc.arg(population_grouping)::text,sqlc.arg(payer_id)::uuid,sqlc.arg(domain_code)::text,
 sqlc.arg(currency_code)::text,sqlc.arg(cohort)::text,sqlc.arg(provider_id)::uuid,sqlc.arg(statuses)::text[],
 sqlc.arg(source_from)::date,sqlc.arg(source_to)::date,sqlc.arg(selected_class)::text,sqlc.arg(witness_limit)::integer)::bigint AS inserted_count;
-- name: HealthFinancePolicyMonthlySealDecision :execrows
UPDATE platform.health_finance_policy_monthly_count_decision SET sealed=true
 WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id) AND sealed=false;

-- name: HealthFinancePolicyMonthlyPreviewBatch :one
SELECT provider_organization_id,payer_organization_id,domain_code,currency_code::text AS currency_code,period_from,period_to,status,row_version
 FROM billing.batch WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id);

-- name: HealthFinancePolicyMonthlyPreviewBatchMembers :many
SELECT invoice_id FROM billing.batch_invoice WHERE tenant_id=sqlc.arg(tenant_id) AND batch_id=sqlc.arg(batch_id) AND active ORDER BY invoice_id;
