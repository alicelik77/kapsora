-- Explicit immutable activation of one remaining finance field and currency.
CREATE TABLE platform.health_finance_policy_finance_activation (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 field_key text NOT NULL,
 currency_selector text NOT NULL,
 checked_schedule_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL,
 reason_code text NOT NULL CHECK (reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 validator_version text NOT NULL CHECK (validator_version = 'finance-field-parity-v1'),
 legacy_source_status text NOT NULL CHECK (legacy_source_status IN ('absent','valid_legacy')),
 legacy_normalized_value text NOT NULL CHECK (length(legacy_normalized_value) BETWEEN 1 AND 64),
 legacy_row_version bigint,
 legacy_created_at timestamptz,
 legacy_updated_at timestamptz,
 coverage_date_partitions integer NOT NULL CHECK (coverage_date_partitions BETWEEN 1 AND 2001),
 coverage_payer_contexts integer NOT NULL CHECK (coverage_payer_contexts BETWEEN 1 AND 1001),
 review_fingerprint text NOT NULL CHECK (review_fingerprint ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE (tenant_id,id),
 UNIQUE (tenant_id,field_key,currency_selector),
 FOREIGN KEY (tenant_id,checked_schedule_id) REFERENCES platform.health_finance_policy_publication(tenant_id,schedule_id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT,
 CHECK ((field_key IN ('billing.batch_decision_threshold','billing.settlement_checker_threshold') AND currency_selector ~ '^[A-Z]{3}$')
     OR (field_key='billing.reimbursement_duplicate_window_days' AND currency_selector='')),
 CHECK ((legacy_source_status='absent' AND legacy_row_version IS NULL AND legacy_created_at IS NULL AND legacy_updated_at IS NULL)
     OR (legacy_source_status='valid_legacy' AND legacy_row_version IS NOT NULL AND legacy_row_version >= 1 AND legacy_created_at IS NOT NULL AND legacy_updated_at IS NOT NULL))
);

SELECT platform.enable_tenant_rls('platform.health_finance_policy_finance_activation'::regclass);
SELECT platform.make_append_only('platform.health_finance_policy_finance_activation'::regclass);
CREATE TRIGGER tg_health_finance_policy_finance_activation_actor BEFORE INSERT ON platform.health_finance_policy_finance_activation
 FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_actor();
ALTER TABLE platform.health_finance_policy_command_receipt DROP CONSTRAINT health_finance_policy_command_receipt_operation_code_check;
ALTER TABLE platform.health_finance_policy_command_receipt ADD CONSTRAINT health_finance_policy_command_receipt_operation_code_check
 CHECK (operation_code IN ('content.create','schedule.submit','schedule.publish','invoice.activate','admission.activate','batch_count.activate','finance_field.activate'));
SELECT platform.grant_app_schema_usage('platform');
