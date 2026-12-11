-- Typed batch eligibility is a separate, one-way activation family.
CREATE TABLE platform.health_finance_policy_batch_eligibility_schedule (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 author_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT, membership_id uuid NOT NULL,
 base_publication_id uuid, reason_code text NOT NULL CHECK (reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 schema_version integer NOT NULL DEFAULT 1 CHECK (schema_version=1), rule_count integer NOT NULL CHECK (rule_count BETWEEN 0 AND 100),
 sealed boolean NOT NULL DEFAULT false, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(tenant_id,id), FOREIGN KEY(tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE platform.health_finance_policy_batch_eligibility_rule (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL, schedule_id uuid NOT NULL,
 ordinal integer NOT NULL CHECK (ordinal BETWEEN 0 AND 99), payer_id uuid, effective_from date NOT NULL,
 effective_to date, grouping text NOT NULL CHECK (grouping IN ('NONE','HEALTH_CASE_TYPE')),
 exception_count integer NOT NULL CHECK (exception_count BETWEEN 0 AND 100),
 UNIQUE(tenant_id,id), UNIQUE(tenant_id,id,schedule_id), UNIQUE(tenant_id,schedule_id,ordinal),
 FOREIGN KEY(tenant_id,schedule_id) REFERENCES platform.health_finance_policy_batch_eligibility_schedule(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,payer_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT,
 CHECK(effective_to IS NULL OR effective_to>effective_from)
);
CREATE TABLE platform.health_finance_policy_batch_eligibility_exception (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL, rule_id uuid NOT NULL,
 ordinal integer NOT NULL CHECK(ordinal BETWEEN 0 AND 99), source_from date NOT NULL, source_to date NOT NULL,
 target_from date NOT NULL, target_to date NOT NULL, UNIQUE(tenant_id,id), UNIQUE(tenant_id,rule_id,ordinal),
 FOREIGN KEY(tenant_id,rule_id) REFERENCES platform.health_finance_policy_batch_eligibility_rule(tenant_id,id) ON DELETE RESTRICT,
 CHECK(source_from<=source_to AND source_to<target_from AND target_from<=target_to)
);
CREATE TABLE platform.health_finance_policy_batch_eligibility_publication (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 schedule_id uuid NOT NULL, previous_publication_id uuid, published_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL, reason_code text NOT NULL CHECK(reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), UNIQUE(tenant_id,id), UNIQUE(tenant_id,id,schedule_id), UNIQUE(tenant_id,schedule_id),
 FOREIGN KEY(tenant_id,schedule_id) REFERENCES platform.health_finance_policy_batch_eligibility_schedule(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,previous_publication_id) REFERENCES platform.health_finance_policy_batch_eligibility_publication(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);
ALTER TABLE platform.health_finance_policy_batch_eligibility_schedule ADD CONSTRAINT fk_batch_eligibility_base
 FOREIGN KEY(tenant_id,base_publication_id) REFERENCES platform.health_finance_policy_batch_eligibility_publication(tenant_id,id) ON DELETE RESTRICT;
CREATE TABLE platform.health_finance_policy_batch_eligibility_head (
 tenant_id uuid PRIMARY KEY REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 publication_id uuid NOT NULL, updated_at timestamptz NOT NULL DEFAULT clock_timestamp(), row_version bigint NOT NULL DEFAULT 1 CHECK(row_version>=1),
 FOREIGN KEY(tenant_id,publication_id) REFERENCES platform.health_finance_policy_batch_eligibility_publication(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE platform.health_finance_policy_batch_eligibility_activation (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 checked_publication_id uuid NOT NULL, actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL, acknowledgement_code text NOT NULL CHECK(acknowledgement_code='enforce_batch_period_and_configured_grouping_v1'),
 review_fingerprint text NOT NULL CHECK(review_fingerprint ~ '^[0-9a-f]{64}$'),
 reason_code text NOT NULL CHECK(reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), UNIQUE(tenant_id), UNIQUE(tenant_id,id),
 FOREIGN KEY(tenant_id,checked_publication_id) REFERENCES platform.health_finance_policy_batch_eligibility_publication(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE platform.health_finance_policy_batch_eligibility_receipt (
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT, membership_id uuid NOT NULL,
 operation_code text NOT NULL CHECK(operation_code IN ('schedule.create','schedule.publish','eligibility.activate')),
 key_hash bytea NOT NULL CHECK(octet_length(key_hash)=32), request_hash bytea NOT NULL CHECK(octet_length(request_hash)=32),
 result_body bytea NOT NULL CHECK(octet_length(result_body) BETWEEN 2 AND 4096),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(tenant_id,actor_id,operation_code,key_hash),
 FOREIGN KEY(tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE platform.health_finance_policy_batch_eligibility_decision (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 batch_id uuid NOT NULL, consumer text NOT NULL CHECK(consumer IN ('membership.put','batch.submit')),
 batch_row_version bigint NOT NULL CHECK(batch_row_version>=1), activation_id uuid NOT NULL,
 publication_id uuid NOT NULL, schedule_id uuid NOT NULL, rule_id uuid,
 period_from date NOT NULL, period_to date NOT NULL, origin text NOT NULL CHECK(origin IN ('PAYER','TENANT','STRICT_DEFAULT')),
 grouping text NOT NULL CHECK(grouping IN ('NONE','HEALTH_CASE_TYPE')),
 member_count integer NOT NULL CHECK(member_count BETWEEN 0 AND 5000), source_count integer NOT NULL CHECK(source_count>=0),
 proof_hash text NOT NULL CHECK(proof_hash ~ '^[0-9a-f]{64}$'), sealed boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), UNIQUE(tenant_id,id),
 FOREIGN KEY(tenant_id,batch_id) REFERENCES billing.batch(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,activation_id) REFERENCES platform.health_finance_policy_batch_eligibility_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,publication_id) REFERENCES platform.health_finance_policy_batch_eligibility_publication(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,schedule_id) REFERENCES platform.health_finance_policy_batch_eligibility_schedule(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,rule_id) REFERENCES platform.health_finance_policy_batch_eligibility_rule(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,publication_id,schedule_id) REFERENCES platform.health_finance_policy_batch_eligibility_publication(tenant_id,id,schedule_id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,rule_id,schedule_id) REFERENCES platform.health_finance_policy_batch_eligibility_rule(tenant_id,id,schedule_id) ON DELETE RESTRICT,
 CHECK(period_from<=period_to)
);
CREATE TABLE platform.health_finance_policy_batch_eligibility_member (
 tenant_id uuid NOT NULL, decision_id uuid NOT NULL, invoice_id uuid NOT NULL,
 invoice_row_version bigint NOT NULL CHECK(invoice_row_version>=1), invoice_date date NOT NULL,
 exception_id uuid, PRIMARY KEY(tenant_id,decision_id,invoice_id),
 FOREIGN KEY(tenant_id,decision_id) REFERENCES platform.health_finance_policy_batch_eligibility_decision(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,invoice_id) REFERENCES billing.invoice(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,exception_id) REFERENCES platform.health_finance_policy_batch_eligibility_exception(tenant_id,id) ON DELETE RESTRICT
);
-- Restricted clinical proof: no financial reader or policy-admin projection uses this table.
CREATE TABLE platform.health_finance_policy_batch_eligibility_source (
 tenant_id uuid NOT NULL, decision_id uuid NOT NULL, invoice_id uuid NOT NULL,
 claim_id uuid NOT NULL, claim_version_no integer NOT NULL CHECK(claim_version_no>=1), claim_row_version bigint NOT NULL CHECK(claim_row_version>=1),
 case_id uuid NOT NULL, case_row_version bigint NOT NULL CHECK(case_row_version>=1),
 case_type text NOT NULL CHECK(case_type IN ('OUTPATIENT','INPATIENT','CHRONIC','MATERNITY','OTHER')),
 source_id uuid NOT NULL, source_type text NOT NULL, source_row_version bigint NOT NULL CHECK(source_row_version>=1),
 PRIMARY KEY(tenant_id,decision_id,invoice_id,claim_id,claim_version_no),
 FOREIGN KEY(tenant_id,decision_id,invoice_id) REFERENCES platform.health_finance_policy_batch_eligibility_member(tenant_id,decision_id,invoice_id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,claim_id) REFERENCES claim.claim(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,case_id) REFERENCES health.health_case(tenant_id,id) ON DELETE RESTRICT
);

CREATE FUNCTION platform.tg_batch_eligibility_seal_parent() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' OR OLD.sealed OR NEW.sealed IS DISTINCT FROM true THEN
  RAISE EXCEPTION 'batch eligibility parent is immutable' USING ERRCODE='23514';
 END IF;
 IF (to_jsonb(NEW)-'sealed') IS DISTINCT FROM (to_jsonb(OLD)-'sealed') THEN
  RAISE EXCEPTION 'only batch eligibility sealing is permitted' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER tg_batch_eligibility_schedule_mutate BEFORE UPDATE OR DELETE ON platform.health_finance_policy_batch_eligibility_schedule
 FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_seal_parent();
CREATE TRIGGER tg_batch_eligibility_decision_mutate BEFORE UPDATE OR DELETE ON platform.health_finance_policy_batch_eligibility_decision
 FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_seal_parent();
CREATE FUNCTION platform.tg_batch_eligibility_child() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE open_parent boolean;
BEGIN
 IF TG_OP<>'INSERT' THEN RAISE EXCEPTION 'batch eligibility child is immutable' USING ERRCODE='23514'; END IF;
 IF TG_TABLE_NAME='health_finance_policy_batch_eligibility_rule' THEN
  SELECT NOT sealed INTO open_parent FROM platform.health_finance_policy_batch_eligibility_schedule WHERE tenant_id=NEW.tenant_id AND id=NEW.schedule_id FOR UPDATE;
 ELSIF TG_TABLE_NAME='health_finance_policy_batch_eligibility_exception' THEN
  SELECT NOT s.sealed INTO open_parent FROM platform.health_finance_policy_batch_eligibility_schedule s
   JOIN platform.health_finance_policy_batch_eligibility_rule r ON r.tenant_id=s.tenant_id AND r.schedule_id=s.id
   WHERE r.tenant_id=NEW.tenant_id AND r.id=NEW.rule_id FOR UPDATE OF s;
 ELSE
  SELECT NOT sealed INTO open_parent FROM platform.health_finance_policy_batch_eligibility_decision WHERE tenant_id=NEW.tenant_id AND id=NEW.decision_id FOR UPDATE;
 END IF;
 IF open_parent IS DISTINCT FROM true THEN RAISE EXCEPTION 'batch eligibility parent sealed' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER tg_batch_eligibility_rule_child BEFORE INSERT OR UPDATE OR DELETE ON platform.health_finance_policy_batch_eligibility_rule FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_child();
CREATE TRIGGER tg_batch_eligibility_exception_child BEFORE INSERT OR UPDATE OR DELETE ON platform.health_finance_policy_batch_eligibility_exception FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_child();
CREATE TRIGGER tg_batch_eligibility_member_child BEFORE INSERT OR UPDATE OR DELETE ON platform.health_finance_policy_batch_eligibility_member FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_child();
CREATE TRIGGER tg_batch_eligibility_source_child BEFORE INSERT OR UPDATE OR DELETE ON platform.health_finance_policy_batch_eligibility_source FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_child();
CREATE FUNCTION platform.tg_batch_eligibility_member_exception() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE selected_rule uuid; exception_rule uuid;
BEGIN
 IF NEW.exception_id IS NULL THEN RETURN NEW; END IF;
 SELECT rule_id INTO selected_rule FROM platform.health_finance_policy_batch_eligibility_decision
  WHERE tenant_id=NEW.tenant_id AND id=NEW.decision_id;
 SELECT rule_id INTO exception_rule FROM platform.health_finance_policy_batch_eligibility_exception
  WHERE tenant_id=NEW.tenant_id AND id=NEW.exception_id;
 IF selected_rule IS NULL OR exception_rule IS NULL OR selected_rule<>exception_rule THEN
  RAISE EXCEPTION 'batch eligibility exception does not belong to selected rule' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER tg_batch_eligibility_member_exception BEFORE INSERT ON platform.health_finance_policy_batch_eligibility_member
 FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_member_exception();
CREATE FUNCTION platform.tg_batch_eligibility_complete() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE actual integer; expected integer; current_sealed boolean;
BEGIN
 IF TG_TABLE_NAME='health_finance_policy_batch_eligibility_schedule' THEN
  SELECT sealed INTO current_sealed FROM platform.health_finance_policy_batch_eligibility_schedule WHERE tenant_id=NEW.tenant_id AND id=NEW.id;
 ELSE
  SELECT sealed INTO current_sealed FROM platform.health_finance_policy_batch_eligibility_decision WHERE tenant_id=NEW.tenant_id AND id=NEW.id;
 END IF;
 IF current_sealed IS DISTINCT FROM true THEN RAISE EXCEPTION 'unsealed batch eligibility parent' USING ERRCODE='23514'; END IF;
 IF TG_TABLE_NAME='health_finance_policy_batch_eligibility_schedule' THEN
  SELECT count(*) INTO actual FROM platform.health_finance_policy_batch_eligibility_rule WHERE tenant_id=NEW.tenant_id AND schedule_id=NEW.id;
  IF actual<>NEW.rule_count THEN RAISE EXCEPTION 'batch eligibility rule count mismatch' USING ERRCODE='23514'; END IF;
  FOR actual,expected IN SELECT count(e.id),r.exception_count FROM platform.health_finance_policy_batch_eligibility_rule r
   LEFT JOIN platform.health_finance_policy_batch_eligibility_exception e ON e.tenant_id=r.tenant_id AND e.rule_id=r.id
   WHERE r.tenant_id=NEW.tenant_id AND r.schedule_id=NEW.id GROUP BY r.id,r.exception_count LOOP
   IF actual<>expected THEN RAISE EXCEPTION 'batch eligibility exception count mismatch' USING ERRCODE='23514'; END IF;
  END LOOP;
 ELSE
  SELECT count(*) INTO actual FROM platform.health_finance_policy_batch_eligibility_member WHERE tenant_id=NEW.tenant_id AND decision_id=NEW.id;
  IF actual<>NEW.member_count THEN RAISE EXCEPTION 'batch eligibility member count mismatch' USING ERRCODE='23514'; END IF;
  SELECT count(*) INTO actual FROM platform.health_finance_policy_batch_eligibility_source WHERE tenant_id=NEW.tenant_id AND decision_id=NEW.id;
  IF actual<>NEW.source_count THEN RAISE EXCEPTION 'batch eligibility source count mismatch' USING ERRCODE='23514'; END IF;
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER tg_batch_eligibility_schedule_complete AFTER INSERT ON platform.health_finance_policy_batch_eligibility_schedule
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_complete();
CREATE CONSTRAINT TRIGGER tg_batch_eligibility_decision_complete AFTER INSERT ON platform.health_finance_policy_batch_eligibility_decision
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_complete();
CREATE FUNCTION platform.tg_batch_eligibility_actor() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE actor uuid;
BEGIN
 IF TG_TABLE_NAME='health_finance_policy_batch_eligibility_schedule' THEN actor:=NEW.author_id;
 ELSIF TG_TABLE_NAME='health_finance_policy_batch_eligibility_publication' THEN actor:=NEW.published_by;
 ELSE actor:=NEW.actor_id; END IF;
 IF actor IS DISTINCT FROM platform.current_actor_id() THEN RAISE EXCEPTION 'policy actor mismatch' USING ERRCODE='42501'; END IF;
 IF NOT EXISTS(SELECT 1 FROM iam.tenant_membership m WHERE m.tenant_id=NEW.tenant_id AND m.id=NEW.membership_id AND m.actor_id=actor) THEN
  RAISE EXCEPTION 'policy membership mismatch' USING ERRCODE='23503';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER tg_batch_eligibility_schedule_actor BEFORE INSERT ON platform.health_finance_policy_batch_eligibility_schedule FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_actor();
CREATE TRIGGER tg_batch_eligibility_publication_actor BEFORE INSERT ON platform.health_finance_policy_batch_eligibility_publication FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_actor();
CREATE TRIGGER tg_batch_eligibility_activation_actor BEFORE INSERT ON platform.health_finance_policy_batch_eligibility_activation FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_actor();
CREATE TRIGGER tg_batch_eligibility_receipt_actor BEFORE INSERT ON platform.health_finance_policy_batch_eligibility_receipt FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_actor();

SELECT platform.enable_tenant_rls(t) FROM unnest(ARRAY[
 'platform.health_finance_policy_batch_eligibility_schedule','platform.health_finance_policy_batch_eligibility_rule',
 'platform.health_finance_policy_batch_eligibility_exception','platform.health_finance_policy_batch_eligibility_publication',
 'platform.health_finance_policy_batch_eligibility_head','platform.health_finance_policy_batch_eligibility_activation',
 'platform.health_finance_policy_batch_eligibility_receipt','platform.health_finance_policy_batch_eligibility_decision',
 'platform.health_finance_policy_batch_eligibility_member','platform.health_finance_policy_batch_eligibility_source'
]::regclass[]) t;
SELECT platform.make_append_only(t) FROM unnest(ARRAY[
 'platform.health_finance_policy_batch_eligibility_rule','platform.health_finance_policy_batch_eligibility_exception',
 'platform.health_finance_policy_batch_eligibility_publication','platform.health_finance_policy_batch_eligibility_activation',
 'platform.health_finance_policy_batch_eligibility_receipt','platform.health_finance_policy_batch_eligibility_member',
 'platform.health_finance_policy_batch_eligibility_source'
]::regclass[]) t;
SELECT platform.attach_touch_row('platform.health_finance_policy_batch_eligibility_head'::regclass);
SELECT platform.grant_app_schema_usage('platform');
-- RLS is tenant isolation, not clinical read authorization. Financial writes
-- retain INSERT; no application-role SELECT is granted on restricted proof.
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  REVOKE SELECT ON platform.health_finance_policy_batch_eligibility_source FROM kapsora_app;
 END IF;
END $$;
