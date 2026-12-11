-- name: BatchPayerBelongsToTenant :one
SELECT EXISTS (
  SELECT 1 FROM directory.tenant_organization
  WHERE tenant_id = sqlc.arg('tenant_id') AND id = sqlc.arg('payer_id')
) AS found;

-- name: ListBatchPayerOptions :many
-- Advisory references already linked to this provider. Every branch has both tenant and
-- provider predicates; no role, status, or current-date filter changes historical use.
WITH payer_refs AS (
  SELECT i.payer_organization_id AS payer_id
    FROM billing.invoice i
   WHERE i.tenant_id = sqlc.arg('tenant_id')
     AND i.provider_organization_id = sqlc.arg('provider_id')
     AND i.payer_organization_id IS NOT NULL
  UNION
  SELECT c.payer_organization_id AS payer_id
    FROM contract.contract c
    JOIN provider.provider_profile pp
      ON pp.tenant_id = c.tenant_id AND pp.id = c.provider_profile_id
   WHERE c.tenant_id = sqlc.arg('tenant_id')
     AND pp.tenant_organization_id = sqlc.arg('provider_id')
  UNION
  SELECT p.payer_tenant_organization_id AS payer_id
    FROM claim.claim cl
    JOIN benefit.program p
      ON p.tenant_id = cl.tenant_id AND p.id = cl.program_id
   WHERE cl.tenant_id = sqlc.arg('tenant_id')
     AND cl.provider_organization_id = sqlc.arg('provider_id')
)
SELECT rel.id, org.display_name
  FROM payer_refs refs
  JOIN directory.tenant_organization rel
    ON rel.tenant_id = sqlc.arg('tenant_id') AND rel.id = refs.payer_id
  JOIN directory.organization org ON org.id = rel.organization_id
 WHERE (sqlc.narg('after_name')::text IS NULL
        OR (org.display_name, rel.id) >
           (sqlc.narg('after_name')::text, sqlc.narg('after_id')::uuid))
 ORDER BY org.display_name, rel.id
 LIMIT sqlc.arg('page_size');
