-- Internal health/finance policy publication. No role or access grants are seeded.
INSERT INTO iam.permission(code, description, sensitivity) VALUES
 ('health_finance_policy.read', 'Read health and finance policy schedules', 'NORMAL'),
 ('health_finance_policy.draft', 'Draft health and finance policy', 'SENSITIVE'),
 ('health_finance_policy.publish', 'Publish health and finance policy', 'SENSITIVE');

CREATE TABLE platform.health_finance_policy_content (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 field_key text NOT NULL CHECK (field_key IN (
  'health.inpatient.backdate_days','health.inpatient.future_days',
  'billing.allocation_tolerance','billing.invoice_requires_image',
  'billing.batch_min_invoices','billing.batch_max_invoices',
  'billing.batch_decision_threshold','billing.settlement_checker_threshold',
  'billing.reimbursement_duplicate_window_days')),
 scope_type text NOT NULL CHECK (scope_type IN ('tenant','payer')),
 payer_id uuid,
 value_integer integer,
 value_boolean boolean,
 value_money numeric(20,6),
 currency_code text,
 created_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(tenant_id,id),
 FOREIGN KEY (tenant_id,payer_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT,
 CHECK ((scope_type='tenant' AND payer_id IS NULL) OR (scope_type='payer' AND payer_id IS NOT NULL)),
 CHECK (scope_type='tenant' OR field_key IN ('billing.allocation_tolerance','billing.invoice_requires_image','billing.batch_min_invoices','billing.batch_max_invoices','billing.batch_decision_threshold')),
 CHECK (
  (field_key IN ('health.inpatient.backdate_days','health.inpatient.future_days','billing.batch_min_invoices','billing.batch_max_invoices','billing.reimbursement_duplicate_window_days')
   AND value_integer IS NOT NULL AND value_boolean IS NULL AND value_money IS NULL AND currency_code IS NULL)
  OR (field_key='billing.invoice_requires_image' AND value_boolean IS NOT NULL AND value_integer IS NULL AND value_money IS NULL AND currency_code IS NULL)
  OR (field_key IN ('billing.allocation_tolerance','billing.batch_decision_threshold','billing.settlement_checker_threshold')
   AND value_money IS NOT NULL AND value_integer IS NULL AND value_boolean IS NULL AND currency_code IS NOT NULL AND currency_code ~ '^[A-Z]{3}$')
 ),
 CHECK (value_integer IS NULL OR
  (field_key IN ('health.inpatient.backdate_days','health.inpatient.future_days') AND value_integer BETWEEN 0 AND 3650) OR
  (field_key IN ('billing.batch_min_invoices','billing.batch_max_invoices') AND value_integer BETWEEN 1 AND 5000) OR
  (field_key='billing.reimbursement_duplicate_window_days' AND value_integer BETWEEN 1 AND 1825)),
 CHECK (value_money IS NULL OR
  (field_key='billing.allocation_tolerance' AND value_money BETWEEN 0 AND 1000) OR
  (field_key IN ('billing.batch_decision_threshold','billing.settlement_checker_threshold') AND value_money BETWEEN 0 AND 100000000000))
);

CREATE TABLE platform.health_finance_policy_schedule (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 expected_head_id uuid,
 entry_count integer NOT NULL CHECK (entry_count BETWEEN 0 AND 1000),
 created_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL,
 reason_code text NOT NULL CHECK (reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(tenant_id,id),
 FOREIGN KEY (tenant_id,expected_head_id) REFERENCES platform.health_finance_policy_schedule(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);

CREATE TABLE platform.health_finance_policy_schedule_entry (
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 schedule_id uuid NOT NULL,
 ordinal integer NOT NULL CHECK (ordinal >= 0),
 content_id uuid NOT NULL,
 effective_from date NOT NULL,
 effective_to date,
 PRIMARY KEY(tenant_id,schedule_id,ordinal),
 FOREIGN KEY (tenant_id,schedule_id) REFERENCES platform.health_finance_policy_schedule(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,content_id) REFERENCES platform.health_finance_policy_content(tenant_id,id) ON DELETE RESTRICT,
 CHECK (effective_to IS NULL OR effective_to > effective_from)
);

CREATE FUNCTION platform.tg_health_finance_policy_entry_bound() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM platform.health_finance_policy_schedule s
                WHERE s.tenant_id=NEW.tenant_id AND s.id=NEW.schedule_id
                  AND NEW.ordinal < s.entry_count) THEN
  RAISE EXCEPTION 'policy entry ordinal outside submitted count' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER tg_health_finance_policy_entry_bound BEFORE INSERT ON platform.health_finance_policy_schedule_entry
 FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_entry_bound();

CREATE FUNCTION platform.tg_health_finance_policy_schedule_sealed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE actual integer;
BEGIN
 SELECT count(*) INTO actual FROM platform.health_finance_policy_schedule_entry e
  WHERE e.tenant_id=NEW.tenant_id AND e.schedule_id=NEW.id;
 IF actual <> NEW.entry_count THEN
  RAISE EXCEPTION 'policy schedule entry count mismatch' USING ERRCODE='23514';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER tg_health_finance_policy_schedule_sealed
 AFTER INSERT ON platform.health_finance_policy_schedule DEFERRABLE INITIALLY DEFERRED
 FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_schedule_sealed();

CREATE TABLE platform.health_finance_policy_publication (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 schedule_id uuid NOT NULL,
 previous_schedule_id uuid,
 published_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL,
 reason_code text NOT NULL CHECK (reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(tenant_id,id), UNIQUE(tenant_id,schedule_id),
 FOREIGN KEY (tenant_id,schedule_id) REFERENCES platform.health_finance_policy_schedule(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,previous_schedule_id) REFERENCES platform.health_finance_policy_schedule(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);

CREATE TABLE platform.health_finance_policy_head (
 tenant_id uuid PRIMARY KEY REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 schedule_id uuid NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 row_version bigint NOT NULL DEFAULT 1 CHECK (row_version >= 1),
 FOREIGN KEY (tenant_id,schedule_id) REFERENCES platform.health_finance_policy_publication(tenant_id,schedule_id) ON DELETE RESTRICT
);

CREATE TABLE platform.health_finance_policy_command_receipt (
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL,
 operation_code text NOT NULL CHECK (operation_code IN ('content.create','schedule.submit','schedule.publish')),
 key_hash bytea NOT NULL CHECK (octet_length(key_hash)=32),
 request_hash bytea NOT NULL CHECK (octet_length(request_hash)=32),
 result_body bytea NOT NULL CHECK (octet_length(result_body) BETWEEN 2 AND 4096),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,actor_id,operation_code,key_hash),
 FOREIGN KEY (tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);

CREATE FUNCTION platform.tg_health_finance_policy_actor() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE actor uuid;
BEGIN
 IF TG_TABLE_NAME='health_finance_policy_content' OR TG_TABLE_NAME='health_finance_policy_schedule' THEN actor := NEW.created_by;
 ELSIF TG_TABLE_NAME='health_finance_policy_publication' THEN actor := NEW.published_by;
 ELSE actor := NEW.actor_id; END IF;
 IF actor IS DISTINCT FROM platform.current_actor_id() THEN
  RAISE EXCEPTION 'policy actor mismatch' USING ERRCODE='42501';
 END IF;
 IF NOT EXISTS (SELECT 1 FROM iam.tenant_membership m WHERE m.tenant_id=NEW.tenant_id AND m.id=NEW.membership_id AND m.actor_id=actor) THEN
  RAISE EXCEPTION 'policy membership mismatch' USING ERRCODE='23503';
 END IF;
 RETURN NEW;
END $$;

SELECT platform.enable_tenant_rls(t) FROM unnest(ARRAY[
 'platform.health_finance_policy_content','platform.health_finance_policy_schedule',
 'platform.health_finance_policy_schedule_entry','platform.health_finance_policy_publication',
 'platform.health_finance_policy_head','platform.health_finance_policy_command_receipt'
]::regclass[]) t;
SELECT platform.make_append_only(t) FROM unnest(ARRAY[
 'platform.health_finance_policy_content','platform.health_finance_policy_schedule',
 'platform.health_finance_policy_schedule_entry','platform.health_finance_policy_publication',
 'platform.health_finance_policy_command_receipt'
]::regclass[]) t;
SELECT platform.attach_touch_row('platform.health_finance_policy_head'::regclass);
CREATE TRIGGER tg_health_finance_policy_content_actor BEFORE INSERT ON platform.health_finance_policy_content FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_actor();
CREATE TRIGGER tg_health_finance_policy_schedule_actor BEFORE INSERT ON platform.health_finance_policy_schedule FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_actor();
CREATE TRIGGER tg_health_finance_policy_publication_actor BEFORE INSERT ON platform.health_finance_policy_publication FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_actor();
CREATE TRIGGER tg_health_finance_policy_receipt_actor BEFORE INSERT ON platform.health_finance_policy_command_receipt FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_actor();
SELECT platform.grant_app_schema_usage('platform');
