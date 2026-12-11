-- name: LockBatchEligibilityInvoice :one
SELECT id, provider_organization_id, payer_organization_id, status,
       currency_code, domain_code, invoice_number, invoice_date,
       payable_amount::text AS payable_amount, batch_id, row_version, created_at
  FROM billing.invoice
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('id')
 FOR SHARE;

-- name: ListBatchEligibilityAllocationRefs :many
SELECT invoice_id, claim_id, claim_version_no
  FROM billing.invoice_claim
 WHERE tenant_id=sqlc.arg('tenant_id') AND invoice_id=sqlc.arg('invoice_id') AND active
 ORDER BY id;

-- name: LockBatchEligibilityAllocationRefs :many
SELECT invoice_id, claim_id, claim_version_no
  FROM billing.invoice_claim
 WHERE tenant_id=sqlc.arg('tenant_id') AND invoice_id=sqlc.arg('invoice_id') AND active
 ORDER BY id FOR SHARE;

-- name: LockBatchEligibilityAllocationRefsSet :many
SELECT invoice_id, claim_id, claim_version_no
  FROM billing.invoice_claim
 WHERE tenant_id=sqlc.arg('tenant_id') AND invoice_id=ANY(sqlc.arg('invoice_ids')::uuid[]) AND active
 ORDER BY id FOR SHARE;

-- name: ListBatchEligibilityAllocationRefsSet :many
SELECT invoice_id, claim_id, claim_version_no
  FROM billing.invoice_claim
 WHERE tenant_id=sqlc.arg('tenant_id') AND invoice_id=ANY(sqlc.arg('invoice_ids')::uuid[]) AND active
 ORDER BY id;

-- name: PageBatchEligibilityCandidates :many
SELECT id, provider_organization_id, payer_organization_id, status,
       currency_code, domain_code, invoice_number, invoice_date,
       payable_amount::text AS payable_amount, batch_id, row_version, created_at
  FROM billing.invoice
 WHERE tenant_id=sqlc.arg('tenant_id')
   AND provider_organization_id=sqlc.arg('provider_id')
   AND payer_organization_id IS NOT DISTINCT FROM sqlc.narg('payer_id')::uuid
   AND currency_code=sqlc.arg('currency_code')
   AND domain_code=sqlc.arg('domain_code')
   AND status='SUBMITTED'
   AND (batch_id IS NULL OR batch_id=sqlc.arg('batch_id'))
   AND (sqlc.narg('after_time')::timestamptz IS NULL
        OR (created_at,id)<(sqlc.narg('after_time')::timestamptz,sqlc.narg('after_id')::uuid))
 ORDER BY created_at DESC,id DESC LIMIT sqlc.arg('page_size');

-- name: LockBatchGroupingClaim :one
SELECT provider_organization_id,domain_code,current_version_no,case_id,
       source_type,source_id,row_version
  FROM claim.claim WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('id') FOR SHARE;

-- name: GetBatchGroupingClaim :one
SELECT provider_organization_id,domain_code,current_version_no,case_id,
       source_type,source_id,row_version
  FROM claim.claim WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('id');

-- name: LockBatchGroupingClaimVersion :one
SELECT status FROM claim.claim_version WHERE tenant_id=sqlc.arg('tenant_id')
 AND claim_id=sqlc.arg('claim_id') AND version_no=sqlc.arg('version_no') FOR SHARE;

-- name: GetBatchGroupingClaimVersion :one
SELECT status FROM claim.claim_version WHERE tenant_id=sqlc.arg('tenant_id')
 AND claim_id=sqlc.arg('claim_id') AND version_no=sqlc.arg('version_no');

-- name: LockBatchGroupingClaimsSet :many
SELECT c.id,c.provider_organization_id,c.domain_code,c.current_version_no,c.case_id,
       c.source_type,c.source_id,c.row_version,v.status AS version_status
  FROM claim.claim c
  JOIN claim.claim_version v ON v.tenant_id=c.tenant_id AND v.claim_id=c.id
       AND v.version_no=c.current_version_no
 WHERE c.tenant_id=sqlc.arg('tenant_id') AND c.id=ANY(sqlc.arg('claim_ids')::uuid[])
 ORDER BY c.id FOR SHARE OF c,v;

-- name: ListBatchGroupingClaimsSet :many
SELECT c.id,c.provider_organization_id,c.domain_code,c.current_version_no,c.case_id,
       c.source_type,c.source_id,c.row_version,v.status AS version_status
  FROM claim.claim c
  JOIN claim.claim_version v ON v.tenant_id=c.tenant_id AND v.claim_id=c.id
       AND v.version_no=c.current_version_no
 WHERE c.tenant_id=sqlc.arg('tenant_id') AND c.id=ANY(sqlc.arg('claim_ids')::uuid[])
 ORDER BY c.id;

-- name: LockBatchGroupingStay :one
SELECT case_id,provider_organization_id,row_version FROM health.inpatient_stay
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('id') FOR SHARE;

-- name: GetBatchGroupingStay :one
SELECT case_id,provider_organization_id,row_version FROM health.inpatient_stay
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('id');

-- name: LockBatchGroupingCase :one
SELECT case_type,provider_organization_id,row_version FROM health.health_case
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('id') FOR SHARE;

-- name: GetBatchGroupingCase :one
SELECT case_type,provider_organization_id,row_version FROM health.health_case
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=sqlc.arg('id');

-- name: LockBatchGroupingStaysSet :many
SELECT id,case_id,provider_organization_id,row_version FROM health.inpatient_stay
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=ANY(sqlc.arg('stay_ids')::uuid[])
 ORDER BY id FOR SHARE;

-- name: ListBatchGroupingStaysSet :many
SELECT id,case_id,provider_organization_id,row_version FROM health.inpatient_stay
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=ANY(sqlc.arg('stay_ids')::uuid[])
 ORDER BY id;

-- name: LockBatchGroupingCasesSet :many
SELECT id,case_type,provider_organization_id,row_version FROM health.health_case
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=ANY(sqlc.arg('case_ids')::uuid[])
 ORDER BY id FOR SHARE;

-- name: ListBatchGroupingCasesSet :many
SELECT id,case_type,provider_organization_id,row_version FROM health.health_case
 WHERE tenant_id=sqlc.arg('tenant_id') AND id=ANY(sqlc.arg('case_ids')::uuid[])
 ORDER BY id;
