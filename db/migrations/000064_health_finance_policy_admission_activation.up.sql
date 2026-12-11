-- A single irreversible admission-window activation for each tenant.
CREATE TABLE platform.health_finance_policy_admission_activation (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 checked_schedule_id uuid NOT NULL,
 tenant_zone text NOT NULL CHECK (length(tenant_zone) BETWEEN 1 AND 255),
 date_basis text NOT NULL CHECK (date_basis = 'tenant_calendar_day'),
 date_transition_ack text NOT NULL CHECK (date_transition_ack = 'utc_to_tenant_calendar_day_v1'),
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL,
 reason_code text NOT NULL CHECK (reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 validator_version text NOT NULL CHECK (validator_version = 'admission-parity-v1'),
 backdate_source_status text NOT NULL CHECK (backdate_source_status IN ('absent','valid_legacy')),
 backdate_normalized_value integer NOT NULL CHECK (backdate_normalized_value BETWEEN 0 AND 3650),
 backdate_row_version bigint,
 backdate_created_at timestamptz,
 backdate_updated_at timestamptz,
 future_source_status text NOT NULL CHECK (future_source_status IN ('absent','valid_legacy')),
 future_normalized_value integer NOT NULL CHECK (future_normalized_value BETWEEN 0 AND 3650),
 future_row_version bigint,
 future_created_at timestamptz,
 future_updated_at timestamptz,
 coverage_date_partitions integer NOT NULL CHECK (coverage_date_partitions BETWEEN 1 AND 2001),
 review_fingerprint text NOT NULL CHECK (review_fingerprint ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE (tenant_id), UNIQUE (tenant_id,id),
 FOREIGN KEY (tenant_id,checked_schedule_id) REFERENCES platform.health_finance_policy_publication(tenant_id,schedule_id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT,
 CHECK ((backdate_source_status='absent' AND backdate_row_version IS NULL AND backdate_created_at IS NULL AND backdate_updated_at IS NULL)
     OR (backdate_source_status='valid_legacy' AND backdate_row_version IS NOT NULL AND backdate_row_version >= 1 AND backdate_created_at IS NOT NULL AND backdate_updated_at IS NOT NULL)),
 CHECK ((future_source_status='absent' AND future_row_version IS NULL AND future_created_at IS NULL AND future_updated_at IS NULL)
     OR (future_source_status='valid_legacy' AND future_row_version IS NOT NULL AND future_row_version >= 1 AND future_created_at IS NOT NULL AND future_updated_at IS NOT NULL))
);

SELECT platform.enable_tenant_rls('platform.health_finance_policy_admission_activation'::regclass);
SELECT platform.make_append_only('platform.health_finance_policy_admission_activation'::regclass);
CREATE TRIGGER tg_health_finance_policy_admission_activation_actor BEFORE INSERT ON platform.health_finance_policy_admission_activation
 FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_actor();
ALTER TABLE platform.health_finance_policy_command_receipt DROP CONSTRAINT health_finance_policy_command_receipt_operation_code_check;
ALTER TABLE platform.health_finance_policy_command_receipt ADD CONSTRAINT health_finance_policy_command_receipt_operation_code_check
 CHECK (operation_code IN ('content.create','schedule.submit','schedule.publish','invoice.activate','admission.activate'));
SELECT platform.grant_app_schema_usage('platform');
