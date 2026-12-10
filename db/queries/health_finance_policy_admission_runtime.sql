-- One statement snapshot captures the tenant's activation, current published head,
-- and current tenant zone. The inactive branch never reads legacy settings here:
-- CreateStay preserves its existing sequential WindowSetting reads.
-- name: HealthFinancePolicyAdmissionRuntimeSnapshot :one
SELECT
 coalesce((SELECT a.id::text FROM platform.health_finance_policy_admission_activation a
   WHERE a.tenant_id=sqlc.arg('tenant_id')), '')::text AS activation_id,
 coalesce((SELECT a.checked_schedule_id::text FROM platform.health_finance_policy_admission_activation a
   WHERE a.tenant_id=sqlc.arg('tenant_id')), '')::text AS checked_schedule_id,
 coalesce((SELECT a.tenant_zone::text FROM platform.health_finance_policy_admission_activation a
   WHERE a.tenant_id=sqlc.arg('tenant_id')), '')::text AS activation_tenant_zone,
 coalesce((SELECT a.date_basis::text FROM platform.health_finance_policy_admission_activation a
   WHERE a.tenant_id=sqlc.arg('tenant_id')), '')::text AS date_basis,
 coalesce((SELECT a.date_transition_ack::text FROM platform.health_finance_policy_admission_activation a
   WHERE a.tenant_id=sqlc.arg('tenant_id')), '')::text AS date_transition_ack,
 coalesce((SELECT p.id::text FROM platform.health_finance_policy_admission_payer_activation p
   WHERE p.tenant_id=sqlc.arg('tenant_id')), '')::text AS payer_activation_id,
 coalesce((SELECT p.base_activation_id::text FROM platform.health_finance_policy_admission_payer_activation p
   WHERE p.tenant_id=sqlc.arg('tenant_id')), '')::text AS payer_base_activation_id,
 coalesce((SELECT p.tenant_zone::text FROM platform.health_finance_policy_admission_payer_activation p
   WHERE p.tenant_id=sqlc.arg('tenant_id')), '')::text AS payer_tenant_zone,
 coalesce((SELECT p.context_version::text FROM platform.health_finance_policy_admission_payer_activation p
   WHERE p.tenant_id=sqlc.arg('tenant_id')), '')::text AS payer_context_version,
 coalesce((SELECT h.schedule_id::text FROM platform.health_finance_policy_head h
   WHERE h.tenant_id=sqlc.arg('tenant_id')), '')::text AS schedule_id,
 coalesce((SELECT t.default_time_zone::text FROM platform.tenant t
   WHERE t.id=sqlc.arg('tenant_id')), '')::text AS tenant_zone;
