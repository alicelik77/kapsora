-- Admit payer scope for only the two inpatient admission window fields.
-- All existing content, schedules, and activations remain unchanged.
DO $$
DECLARE constraint_name text;
BEGIN
 SELECT c.conname INTO constraint_name FROM pg_constraint c
 WHERE c.conrelid='platform.health_finance_policy_content'::regclass
   AND c.contype='c' AND pg_get_constraintdef(c.oid) LIKE '%scope_type = ''tenant''%'
   AND pg_get_constraintdef(c.oid) LIKE '%billing.batch_decision_threshold%'
   AND pg_get_constraintdef(c.oid) NOT LIKE '%value_integer%';
 IF constraint_name IS NULL THEN
  RAISE EXCEPTION 'original payer field scope constraint missing';
 END IF;
 EXECUTE format('ALTER TABLE platform.health_finance_policy_content DROP CONSTRAINT %I', constraint_name);
END $$;

-- Repository checks give callers readable errors. These deferred checks also
-- close direct app-role SQL paths through publication/head/activation. They run
-- after all entries in the transaction are present.
CREATE FUNCTION platform.health_finance_schedule_has_payer_admission(tid uuid,sid uuid)
RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 SELECT EXISTS(
  SELECT 1 FROM platform.health_finance_policy_schedule_entry e
  JOIN platform.health_finance_policy_content c ON c.tenant_id=e.tenant_id AND c.id=e.content_id
  WHERE e.tenant_id=tid AND e.schedule_id=sid AND c.scope_type='payer'
   AND c.field_key IN ('health.inpatient.backdate_days','health.inpatient.future_days'))
$$;
REVOKE ALL ON FUNCTION platform.health_finance_schedule_has_payer_admission(uuid,uuid) FROM PUBLIC;

CREATE FUNCTION platform.tg_health_finance_admission_payer_guard()
RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE sid uuid;
BEGIN
 IF TG_TABLE_NAME='health_finance_policy_admission_activation' THEN
  IF platform.health_finance_schedule_has_payer_admission(NEW.tenant_id,NEW.checked_schedule_id) THEN
   RAISE EXCEPTION 'base admission activation cannot check payer admission content' USING ERRCODE='23514';
  END IF;
 ELSE
  sid:=NEW.schedule_id;
  IF platform.health_finance_schedule_has_payer_admission(NEW.tenant_id,sid) AND
     NOT EXISTS(SELECT 1 FROM platform.health_finance_policy_admission_payer_activation p WHERE p.tenant_id=NEW.tenant_id) THEN
   RAISE EXCEPTION 'payer admission publication requires capability' USING ERRCODE='23514';
  END IF;
 END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION platform.tg_health_finance_admission_payer_guard() FROM PUBLIC;
CREATE CONSTRAINT TRIGGER tg_health_finance_base_admission_payer_guard
 AFTER INSERT ON platform.health_finance_policy_admission_activation
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 EXECUTE FUNCTION platform.tg_health_finance_admission_payer_guard();
CREATE CONSTRAINT TRIGGER tg_health_finance_payer_publication_guard
 AFTER INSERT ON platform.health_finance_policy_publication
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 EXECUTE FUNCTION platform.tg_health_finance_admission_payer_guard();
CREATE CONSTRAINT TRIGGER tg_health_finance_payer_head_guard
 AFTER INSERT OR UPDATE ON platform.health_finance_policy_head
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 EXECUTE FUNCTION platform.tg_health_finance_admission_payer_guard();
ALTER TABLE platform.health_finance_policy_content
 ADD CONSTRAINT health_finance_policy_content_payer_field_scope
 CHECK (scope_type='tenant' OR field_key IN (
  'health.inpatient.backdate_days','health.inpatient.future_days',
  'billing.allocation_tolerance','billing.invoice_requires_image',
  'billing.batch_min_invoices','billing.batch_max_invoices',
  'billing.batch_decision_threshold'));

-- Separate one-way capability: a base admission activation must already exist.
CREATE TABLE platform.health_finance_policy_admission_payer_activation (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 base_activation_id uuid NOT NULL,
 checked_schedule_id uuid NOT NULL,
 tenant_zone text NOT NULL CHECK (length(tenant_zone) BETWEEN 1 AND 255),
 context_version text NOT NULL CHECK (context_version='admission-payer-context-v1'),
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL,
 reason_code text NOT NULL CHECK (reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 validator_version text NOT NULL CHECK (validator_version='admission-payer-activation-v1'),
 coverage_date_partitions integer NOT NULL CHECK (coverage_date_partitions BETWEEN 1 AND 2001),
 coverage_payer_contexts integer NOT NULL CHECK (coverage_payer_contexts BETWEEN 1 AND 1001),
 review_fingerprint text NOT NULL CHECK (review_fingerprint ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE (tenant_id), UNIQUE (tenant_id,id),
 FOREIGN KEY (tenant_id,base_activation_id) REFERENCES platform.health_finance_policy_admission_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,checked_schedule_id) REFERENCES platform.health_finance_policy_publication(tenant_id,schedule_id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);
SELECT platform.enable_tenant_rls('platform.health_finance_policy_admission_payer_activation'::regclass);
SELECT platform.make_append_only('platform.health_finance_policy_admission_payer_activation'::regclass);
CREATE TRIGGER tg_health_finance_policy_admission_payer_activation_actor
 BEFORE INSERT ON platform.health_finance_policy_admission_payer_activation
 FOR EACH ROW EXECUTE FUNCTION platform.tg_health_finance_policy_actor();

ALTER TABLE platform.health_finance_policy_command_receipt
 DROP CONSTRAINT health_finance_policy_command_receipt_operation_code_check;
ALTER TABLE platform.health_finance_policy_command_receipt
 ADD CONSTRAINT health_finance_policy_command_receipt_operation_code_check
 CHECK (operation_code IN ('content.create','schedule.submit','schedule.publish',
  'invoice.activate','admission.activate','batch_count.activate',
  'finance_field.activate','admission_payer.activate'));
-- Grant only the new capability relation. Regranting the whole platform schema
-- would undo the intentionally narrow monthly-count evidence privileges from
-- migration 68 and let the general app role read restricted lineage.
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
    AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT, INSERT ON platform.health_finance_policy_admission_payer_activation TO kapsora_app;
 END IF;
END $$;

-- The complete relationship proof contains clinical identifiers. Application
-- commands may append it, but the general application role cannot list it.
-- A health-authorized proof reader can be introduced through a narrow gated
-- function; broad policy/read APIs expose only safe policy references.
CREATE TABLE health.stay_admission_payer_context_proof (
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 stay_id uuid NOT NULL,
 case_id uuid NOT NULL,
 case_row_version bigint NOT NULL CHECK (case_row_version>=1),
 enrollment_id uuid NOT NULL,
 enrollment_row_version bigint NOT NULL CHECK (enrollment_row_version>=1),
 membership_id uuid NOT NULL,
 membership_row_version bigint NOT NULL CHECK (membership_row_version>=1),
 person_id uuid NOT NULL,
 plan_id uuid NOT NULL,
 plan_row_version bigint NOT NULL CHECK (plan_row_version>=1),
 program_id uuid NOT NULL,
 program_row_version bigint NOT NULL CHECK (program_row_version>=1),
 payer_id uuid NOT NULL,
 payer_row_version bigint NOT NULL CHECK (payer_row_version>=1),
 context_version text NOT NULL CHECK (context_version='admission-payer-context-v1'),
 base_activation_id uuid NOT NULL,
 payer_activation_id uuid NOT NULL,
 schedule_id uuid NOT NULL,
 backdate_content_id uuid,
 future_content_id uuid,
 admission_day date NOT NULL,
 command_day date NOT NULL,
 tenant_zone text NOT NULL CHECK (length(tenant_zone) BETWEEN 1 AND 255),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (tenant_id,stay_id),
 FOREIGN KEY (tenant_id,stay_id) REFERENCES health.inpatient_stay(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,payer_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,base_activation_id) REFERENCES platform.health_finance_policy_admission_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,payer_activation_id) REFERENCES platform.health_finance_policy_admission_payer_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,schedule_id) REFERENCES platform.health_finance_policy_publication(tenant_id,schedule_id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,backdate_content_id) REFERENCES platform.health_finance_policy_content(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY (tenant_id,future_content_id) REFERENCES platform.health_finance_policy_content(tenant_id,id) ON DELETE RESTRICT
);
SELECT platform.enable_tenant_rls('health.stay_admission_payer_context_proof'::regclass);
SELECT platform.make_append_only('health.stay_admission_payer_context_proof'::regclass);
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
    AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT INSERT ON health.stay_admission_payer_context_proof TO kapsora_app;
 END IF;
END $$;
