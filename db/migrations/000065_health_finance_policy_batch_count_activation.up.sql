-- One irreversible grouped batch count activation per tenant.
CREATE TABLE platform.health_finance_policy_batch_count_activation (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 checked_schedule_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL,
 reason_code text NOT NULL CHECK (reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 validator_version text NOT NULL CHECK (validator_version = 'batch-count-parity-v1'),
 minimum_source_status text NOT NULL CHECK (minimum_source_status IN ('absent','valid_legacy')),
 minimum_normalized_value integer NOT NULL CHECK (minimum_normalized_value BETWEEN 1 AND 5000),
 minimum_row_version bigint,
 minimum_created_at timestamptz,
 minimum_updated_at timestamptz,
 maximum_source_status text NOT NULL CHECK (maximum_source_status IN ('absent','valid_legacy')),
 maximum_normalized_value integer NOT NULL CHECK (maximum_normalized_value BETWEEN 1 AND 5000),
 maximum_row_version bigint,
 maximum_created_at timestamptz,
 maximum_updated_at timestamptz,
 coverage_date_partitions integer NOT NULL CHECK (coverage_date_partitions BETWEEN 1 AND 2001),
 coverage_payer_contexts integer NOT NULL CHECK (coverage_payer_contexts BETWEEN 1 AND 1001),
 review_fingerprint text NOT NULL CHECK (review_fingerprint ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE (tenant_id), UNIQUE (tenant_id,id),
 FOREIGN KEY (tenant_id,checked_schedule_id) REFERENCES platform.health_finance_policy_publication(tenant_id,schedule_id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT,
 CHECK ((minimum_source_status='absent' AND minimum_row_version IS NULL AND minimum_created_at IS NULL AND minimum_updated_at IS NULL)
     OR (minimum_source_status='valid_legacy' AND minimum_row_version IS NOT NULL AND minimum_row_version >= 1 AND minimum_created_at IS NOT NULL AND minimum_updated_at IS NOT NULL)),
 CHECK ((maximum_source_status='absent' AND maximum_row_version IS NULL AND maximum_created_at IS NULL AND maximum_updated_at IS NULL)
     OR (maximum_source_status='valid_legacy' AND maximum_row_version IS NOT NULL AND maximum_row_version >= 1 AND maximum_created_at IS NOT NULL AND maximum_updated_at IS NOT NULL)),
 CHECK (minimum_normalized_value <= maximum_normalized_value)
);

SELECT platform.enable_tenant_rls('platform.health_finance_policy_batch_count_activation'::regclass);
SELECT platform.make_append_only('platform.health_finance_policy_batch_count_activation'::regclass);
CREATE TRIGGER tg_health_finance_policy_batch_count_activation_actor BEFORE INSERT ON platform.health_finance_policy_batch_count_activation
 FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_actor();
ALTER TABLE platform.health_finance_policy_command_receipt DROP CONSTRAINT health_finance_policy_command_receipt_operation_code_check;
ALTER TABLE platform.health_finance_policy_command_receipt ADD CONSTRAINT health_finance_policy_command_receipt_operation_code_check
 CHECK (operation_code IN ('content.create','schedule.submit','schedule.publish','invoice.activate','admission.activate','batch_count.activate'));
SELECT platform.grant_app_schema_usage('platform');
