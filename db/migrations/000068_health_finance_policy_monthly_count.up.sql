-- HF-01.3l: an optional, typed exception on immutable eligibility rules.
CREATE FUNCTION platform.valid_monthly_count_statuses(v text[]) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
 SELECT coalesce(array_length(v,1) BETWEEN 7 AND 9,false)
  AND v @> ARRAY['SUBMITTED','IN_BATCH','RETURNED','APPROVED','PARTIALLY_APPROVED','REJECTED','SETTLED']::text[]
  AND v <@ ARRAY['DRAFT','SUBMITTED','IN_BATCH','RETURNED','APPROVED','PARTIALLY_APPROVED','REJECTED','SETTLED','CANCELLED']::text[]
  AND (SELECT count(DISTINCT s)=count(*) FROM unnest(v) s)
$$;
DO $$ DECLARE c text;
BEGIN
 SELECT conname INTO c FROM pg_constraint
 WHERE conrelid='platform.health_finance_policy_batch_eligibility_schedule'::regclass
  AND contype='c' AND pg_get_constraintdef(oid) LIKE '%schema_version = 1%';
 IF c IS NULL THEN RAISE EXCEPTION 'schema-version-1 constraint missing'; END IF;
 EXECUTE format('ALTER TABLE platform.health_finance_policy_batch_eligibility_schedule DROP CONSTRAINT %I',c);
END $$;
ALTER TABLE platform.health_finance_policy_batch_eligibility_schedule
 ADD CONSTRAINT health_finance_policy_batch_eligibility_schedule_schema_version_check CHECK(schema_version IN (1,2));
CREATE TABLE platform.health_finance_policy_monthly_count_exception (
 tenant_id uuid NOT NULL, rule_id uuid NOT NULL, schedule_id uuid NOT NULL,
 definition_version text NOT NULL CHECK(definition_version='monthly-invoice-count-v1'),
 date_basis text NOT NULL CHECK(date_basis IN ('INVOICE_DATE','CREATED_LOCAL_DATE')),
 cohort text NOT NULL CHECK(cohort IN ('SAME_PROVIDER_PAYER_DOMAIN_CURRENCY','PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS')),
 population_grouping text NOT NULL CHECK(population_grouping IN ('NONE','HEALTH_CASE_TYPE')),
 statuses text[] NOT NULL CHECK(platform.valid_monthly_count_statuses(statuses)),
 count_mode text NOT NULL CHECK(count_mode='INVOICE_ROWS'),
 population_timing text NOT NULL CHECK(population_timing='COMMAND_SNAPSHOT'),
 source_relation text NOT NULL CHECK(source_relation='PREVIOUS_CALENDAR_MONTH'),
 member_mode text NOT NULL CHECK(member_mode='ALL_MEMBERS_SOURCE_MONTH'),
 threshold_exclusive integer NOT NULL CHECK(threshold_exclusive BETWEEN 1 AND 5000),
 waive text NOT NULL CHECK(waive IN ('MINIMUM','MAXIMUM','BOTH')),
 PRIMARY KEY(tenant_id,rule_id),
 FOREIGN KEY(tenant_id,rule_id,schedule_id) REFERENCES platform.health_finance_policy_batch_eligibility_rule(tenant_id,id,schedule_id) ON DELETE RESTRICT
);
CREATE FUNCTION platform.tg_monthly_count_child() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE open_parent boolean;
BEGIN
 IF TG_OP<>'INSERT' THEN RAISE EXCEPTION 'monthly count child is immutable' USING ERRCODE='23514'; END IF;
 IF TG_TABLE_NAME='health_finance_policy_monthly_count_exception' THEN
  SELECT NOT sealed INTO open_parent FROM platform.health_finance_policy_batch_eligibility_schedule
   WHERE tenant_id=NEW.tenant_id AND id=NEW.schedule_id FOR UPDATE;
 ELSE
  SELECT NOT sealed INTO open_parent FROM platform.health_finance_policy_monthly_count_decision
   WHERE tenant_id=NEW.tenant_id AND id=NEW.decision_id FOR UPDATE;
 END IF;
 IF open_parent IS DISTINCT FROM true THEN RAISE EXCEPTION 'monthly count parent sealed' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER tg_monthly_count_exception_child BEFORE INSERT OR UPDATE OR DELETE ON platform.health_finance_policy_monthly_count_exception
 FOR EACH ROW EXECUTE FUNCTION platform.tg_monthly_count_child();
CREATE FUNCTION platform.tg_monthly_count_schema() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.schema_version=1 AND EXISTS(SELECT 1 FROM platform.health_finance_policy_monthly_count_exception x WHERE x.tenant_id=NEW.tenant_id AND x.schedule_id=NEW.id) THEN
  RAISE EXCEPTION 'monthly exception requires schema version 2' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
CREATE CONSTRAINT TRIGGER tg_monthly_count_schema AFTER INSERT ON platform.health_finance_policy_batch_eligibility_schedule
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform.tg_monthly_count_schema();

CREATE TABLE platform.health_finance_policy_monthly_count_activation (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 checked_count_schedule_id uuid NOT NULL, checked_count_activation_id uuid NOT NULL,
 checked_eligibility_publication_id uuid NOT NULL, checked_eligibility_activation_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT, membership_id uuid NOT NULL,
 captured_zone text NOT NULL CHECK(length(captured_zone) BETWEEN 1 AND 128),
 acknowledgement_code text NOT NULL CHECK(acknowledgement_code='enforce_monthly_batch_count_exception_v1'),
 review_fingerprint text NOT NULL CHECK(review_fingerprint ~ '^[0-9a-f]{64}$'),
 reason_code text NOT NULL CHECK(reason_code IN ('OPERATING_REQUIREMENT','CORRECT_CONFIGURATION')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), UNIQUE(tenant_id), UNIQUE(tenant_id,id),
 FOREIGN KEY(tenant_id,checked_count_activation_id) REFERENCES platform.health_finance_policy_batch_count_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,checked_eligibility_activation_id) REFERENCES platform.health_finance_policy_batch_eligibility_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,checked_eligibility_publication_id) REFERENCES platform.health_finance_policy_batch_eligibility_publication(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,checked_count_schedule_id) REFERENCES platform.health_finance_policy_publication(tenant_id,schedule_id) ON DELETE RESTRICT,
 UNIQUE(tenant_id,id,checked_count_activation_id,checked_eligibility_activation_id)
);
CREATE TRIGGER tg_monthly_count_activation_actor BEFORE INSERT ON platform.health_finance_policy_monthly_count_activation
 FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_actor();
CREATE TABLE platform.health_finance_policy_monthly_count_receipt (
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT, actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL, key_hash bytea NOT NULL CHECK(octet_length(key_hash)=32),
 request_hash bytea NOT NULL CHECK(octet_length(request_hash)=32), result_body bytea NOT NULL CHECK(octet_length(result_body) BETWEEN 2 AND 4096),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(tenant_id,actor_id,key_hash),
 FOREIGN KEY(tenant_id,membership_id) REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT
);
CREATE TRIGGER tg_monthly_count_receipt_actor BEFORE INSERT ON platform.health_finance_policy_monthly_count_receipt
 FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_actor();

-- Detailed population facts are restricted; ordinary finance audit stores only a safe reference.
CREATE TABLE platform.health_finance_policy_monthly_count_decision (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 batch_id uuid NOT NULL, batch_row_version bigint NOT NULL CHECK(batch_row_version>=1),
 activation_id uuid NOT NULL, count_activation_id uuid NOT NULL, count_schedule_id uuid NOT NULL,
 eligibility_activation_id uuid NOT NULL, eligibility_publication_id uuid NOT NULL,
 eligibility_schedule_id uuid NOT NULL, eligibility_rule_id uuid NOT NULL,
 definition_version text NOT NULL CHECK(definition_version='monthly-invoice-count-v1'),
 evaluator_version text NOT NULL CHECK(evaluator_version='monthly-invoice-count-evaluator-v1'),
 query_version text NOT NULL CHECK(query_version='monthly-count-population-v1'),
 captured_at timestamptz NOT NULL, mvcc_snapshot text NOT NULL, tenant_zone text NOT NULL,
 provider_id uuid NOT NULL, payer_id uuid NOT NULL, domain_code text NOT NULL, currency_code char(3) NOT NULL,
 source_from date NOT NULL, source_to date NOT NULL, target_from date NOT NULL, target_to date NOT NULL,
 command_local_date date NOT NULL, date_basis text NOT NULL, cohort text NOT NULL,
 population_grouping text NOT NULL, selected_case_type text,
 statuses text[] NOT NULL, count_mode text NOT NULL, population_timing text NOT NULL,
 source_relation text NOT NULL, member_mode text NOT NULL, threshold_exclusive integer NOT NULL,
 waive text NOT NULL, population_count bigint NOT NULL CHECK(population_count>=0),
 selected_member_count integer NOT NULL CHECK(selected_member_count BETWEEN 1 AND 5000),
 witness_count integer NOT NULL CHECK(witness_count BETWEEN 0 AND 5000),
 witness_kind text NOT NULL CHECK(witness_kind IN ('COMPLETE','THRESHOLD')),
 original_minimum integer NOT NULL, original_maximum integer NOT NULL,
 effective_minimum integer NOT NULL, effective_maximum integer NOT NULL,
 applied boolean NOT NULL, reason text NOT NULL,
 sealed boolean NOT NULL DEFAULT false, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(tenant_id,id),
 FOREIGN KEY(tenant_id,batch_id) REFERENCES billing.batch(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,activation_id) REFERENCES platform.health_finance_policy_monthly_count_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,activation_id,count_activation_id,eligibility_activation_id) REFERENCES platform.health_finance_policy_monthly_count_activation(tenant_id,id,checked_count_activation_id,checked_eligibility_activation_id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,count_activation_id) REFERENCES platform.health_finance_policy_batch_count_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,count_schedule_id) REFERENCES platform.health_finance_policy_publication(tenant_id,schedule_id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,eligibility_activation_id) REFERENCES platform.health_finance_policy_batch_eligibility_activation(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,eligibility_publication_id,eligibility_schedule_id) REFERENCES platform.health_finance_policy_batch_eligibility_publication(tenant_id,id,schedule_id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,eligibility_rule_id,eligibility_schedule_id) REFERENCES platform.health_finance_policy_batch_eligibility_rule(tenant_id,id,schedule_id) ON DELETE RESTRICT,
 CHECK(source_from<=source_to AND target_from<=target_to)
);
CREATE TABLE platform.health_finance_policy_monthly_count_member (
 tenant_id uuid NOT NULL, decision_id uuid NOT NULL, invoice_id uuid NOT NULL,
 invoice_row_version bigint NOT NULL, basis_date date NOT NULL, status text NOT NULL,
 provider_id uuid NOT NULL, payer_id uuid NOT NULL, domain_code text NOT NULL, currency_code char(3) NOT NULL,
 case_type text, lineage jsonb NOT NULL DEFAULT '[]'::jsonb,
 PRIMARY KEY(tenant_id,decision_id,invoice_id),
 FOREIGN KEY(tenant_id,decision_id) REFERENCES platform.health_finance_policy_monthly_count_decision(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,invoice_id) REFERENCES billing.invoice(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE platform.health_finance_policy_monthly_count_witness (LIKE platform.health_finance_policy_monthly_count_member INCLUDING ALL);
ALTER TABLE platform.health_finance_policy_monthly_count_witness ADD FOREIGN KEY(tenant_id,decision_id) REFERENCES platform.health_finance_policy_monthly_count_decision(tenant_id,id) ON DELETE RESTRICT;
ALTER TABLE platform.health_finance_policy_monthly_count_witness ADD FOREIGN KEY(tenant_id,invoice_id) REFERENCES billing.invoice(tenant_id,id) ON DELETE RESTRICT;
CREATE TRIGGER tg_monthly_count_decision_mutate BEFORE UPDATE OR DELETE ON platform.health_finance_policy_monthly_count_decision
 FOR EACH ROW EXECUTE FUNCTION platform.tg_batch_eligibility_seal_parent();
CREATE TRIGGER tg_monthly_count_member_child BEFORE INSERT OR UPDATE OR DELETE ON platform.health_finance_policy_monthly_count_member
 FOR EACH ROW EXECUTE FUNCTION platform.tg_monthly_count_child();
CREATE TRIGGER tg_monthly_count_witness_child BEFORE INSERT OR UPDATE OR DELETE ON platform.health_finance_policy_monthly_count_witness
 FOR EACH ROW EXECUTE FUNCTION platform.tg_monthly_count_child();
CREATE FUNCTION platform.tg_monthly_count_complete() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE actual integer; current_decision platform.health_finance_policy_monthly_count_decision%ROWTYPE;
BEGIN
 SELECT * INTO current_decision FROM platform.health_finance_policy_monthly_count_decision WHERE tenant_id=NEW.tenant_id AND id=NEW.id;
 IF current_decision.sealed IS DISTINCT FROM true THEN RAISE EXCEPTION 'unsealed monthly count decision' USING ERRCODE='23514'; END IF;
 SELECT count(*) INTO actual FROM platform.health_finance_policy_monthly_count_member WHERE tenant_id=NEW.tenant_id AND decision_id=NEW.id;
 IF actual<>current_decision.selected_member_count THEN RAISE EXCEPTION 'monthly member proof incomplete' USING ERRCODE='23514'; END IF;
 SELECT count(*) INTO actual FROM platform.health_finance_policy_monthly_count_witness WHERE tenant_id=NEW.tenant_id AND decision_id=NEW.id;
 IF actual<>current_decision.witness_count OR (current_decision.witness_kind='COMPLETE' AND actual<>current_decision.population_count) OR (current_decision.witness_kind='THRESHOLD' AND (actual<>current_decision.threshold_exclusive OR current_decision.population_count<current_decision.threshold_exclusive)) THEN
  RAISE EXCEPTION 'monthly population proof incomplete' USING ERRCODE='23514';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER tg_monthly_count_complete AFTER INSERT ON platform.health_finance_policy_monthly_count_decision
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform.tg_monthly_count_complete();
-- Claim and health own this exact-class projection. It mirrors their batch-grouping
-- lineage contract and runs as the invoker, inside the caller's MVCC/RLS snapshot.
CREATE FUNCTION claim.monthly_invoice_case_classification(p_tenant uuid,p_invoice uuid,p_provider uuid)
RETURNS TABLE(known boolean,case_type text,lineage jsonb) LANGUAGE sql STABLE SECURITY INVOKER AS $$
 WITH refs AS (
  SELECT ic.id AS allocation_id,ic.claim_id,ic.claim_version_no,c.row_version AS claim_row_version,c.case_id,
   hc.row_version AS case_row_version,hc.case_type,c.source_id,c.source_type,
   CASE WHEN c.source_type='HEALTH_CASE' THEN hc.row_version ELSE st.row_version END AS source_row_version,
   (c.provider_organization_id=p_provider AND c.domain_code='HEALTH' AND c.current_version_no=ic.claim_version_no
    AND cv.status='SUBMITTED' AND hc.id IS NOT NULL AND hc.provider_organization_id=p_provider
    AND ((c.source_type='HEALTH_CASE' AND c.source_id=c.case_id)
      OR (c.source_type='INPATIENT_STAY' AND st.id IS NOT NULL AND st.case_id=c.case_id
       AND st.provider_organization_id=p_provider AND hc.case_type='INPATIENT'))) AS valid
  FROM billing.invoice_claim ic
  LEFT JOIN claim.claim c ON c.tenant_id=ic.tenant_id AND c.id=ic.claim_id
  LEFT JOIN claim.claim_version cv ON cv.tenant_id=c.tenant_id AND cv.claim_id=c.id AND cv.version_no=ic.claim_version_no
  LEFT JOIN health.health_case hc ON hc.tenant_id=c.tenant_id AND hc.id=c.case_id
  LEFT JOIN health.inpatient_stay st ON st.tenant_id=c.tenant_id AND st.id=c.source_id AND c.source_type='INPATIENT_STAY'
  WHERE ic.tenant_id=p_tenant AND ic.invoice_id=p_invoice AND ic.active
 )
 SELECT (count(*)>0 AND bool_and(coalesce(valid,false)) AND count(DISTINCT refs.case_type)=1)::boolean,
  CASE WHEN count(*)>0 AND bool_and(coalesce(valid,false)) AND count(DISTINCT refs.case_type)=1 THEN min(refs.case_type) ELSE NULL END,
  coalesce(jsonb_agg(jsonb_build_object('allocationId',allocation_id,'claimId',claim_id,'claimVersionNo',claim_version_no,
   'claimRowVersion',claim_row_version,'caseId',case_id,'caseRowVersion',case_row_version,
   'caseType',refs.case_type,'sourceId',source_id,'sourceType',source_type,'sourceRowVersion',source_row_version,
   'valid',coalesce(valid,false)) ORDER BY claim_id), '[]'::jsonb)
 FROM refs
$$;
REVOKE ALL ON FUNCTION claim.monthly_invoice_case_classification(uuid,uuid,uuid) FROM PUBLIC;
-- The preliminary scalar type lets SQLC parse the fixed projection; below it is
-- replaced by a narrow class-only entry point after immutable capture exists.
CREATE FUNCTION claim.monthly_invoice_case_classification_json(p_tenant uuid,p_invoice uuid,p_provider uuid)
RETURNS jsonb LANGUAGE sql STABLE SECURITY INVOKER AS $$
 SELECT to_jsonb(c) FROM claim.monthly_invoice_case_classification(p_tenant,p_invoice,p_provider) c
$$;
-- Capture a submitted HEALTH invoice's clinical class before allocations can be
-- released or claim source headers corrected. Only the claim module's scoped
-- function can write this restricted, immutable evidence.
CREATE TABLE claim.invoice_classification_capture (
 tenant_id uuid NOT NULL, invoice_id uuid NOT NULL, provider_id uuid NOT NULL,
 invoice_row_version bigint NOT NULL CHECK(invoice_row_version>=1),
 schema_version text NOT NULL CHECK(schema_version='invoice-classification-capture-v1'),
 evaluator_version text NOT NULL CHECK(evaluator_version='monthly-health-case-type-v1'),
 captured_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 outcome text NOT NULL CHECK(outcome IN ('KNOWN','UNKNOWN')),
 reason text NOT NULL CHECK(reason IN ('CLASSIFIED','UNSUPPORTED_SOURCE')),
 case_type text, allocation_count integer NOT NULL CHECK(allocation_count>=1),
 lineage jsonb NOT NULL CHECK(jsonb_typeof(lineage)='array'),
 PRIMARY KEY(tenant_id,invoice_id),
 FOREIGN KEY(tenant_id,invoice_id) REFERENCES billing.invoice(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,provider_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT,
 CHECK((outcome='KNOWN' AND reason='CLASSIFIED' AND case_type IS NOT NULL AND jsonb_array_length(lineage)=allocation_count)
    OR (outcome='UNKNOWN' AND reason='UNSUPPORTED_SOURCE' AND case_type IS NULL))
);
CREATE FUNCTION claim.tg_invoice_classification_capture_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'invoice classification capture is immutable' USING ERRCODE='23514';
END $$;
CREATE TRIGGER tg_invoice_classification_capture_immutable BEFORE UPDATE OR DELETE ON claim.invoice_classification_capture
 FOR EACH ROW EXECUTE FUNCTION claim.tg_invoice_classification_capture_immutable();
SELECT platform.enable_tenant_rls('claim.invoice_classification_capture'::regclass);

CREATE FUNCTION claim.capture_invoice_classification(p_tenant uuid,p_invoice uuid,p_provider uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform,billing,claim,health AS $$
DECLARE inv billing.invoice%ROWTYPE; fact record; allocation_count integer; invoice_xmin bigint;
BEGIN
 IF p_tenant IS DISTINCT FROM platform.current_tenant_id() OR platform.current_actor_id() IS NULL THEN
  RAISE EXCEPTION 'capture tenant or actor mismatch' USING ERRCODE='42501';
 END IF;
 SELECT * INTO inv FROM billing.invoice WHERE tenant_id=p_tenant AND id=p_invoice FOR SHARE;
 SELECT xmin::text::bigint INTO invoice_xmin FROM billing.invoice WHERE tenant_id=p_tenant AND id=p_invoice;
 IF NOT FOUND OR inv.provider_organization_id<>p_provider OR inv.domain_code<>'HEALTH' OR inv.status<>'SUBMITTED'
    OR inv.updated_by IS DISTINCT FROM platform.current_actor_id()
    OR invoice_xmin <> (txid_current() % 4294967296) THEN
  RAISE EXCEPTION 'capture requires this transaction submitted HEALTH invoice' USING ERRCODE='23514';
 END IF;
 -- The invoice's allocation and each clinical source stay fixed until capture is sealed.
 PERFORM 1 FROM billing.invoice_claim ic WHERE ic.tenant_id=p_tenant AND ic.invoice_id=p_invoice AND ic.active ORDER BY ic.id FOR SHARE;
 PERFORM 1 FROM claim.claim c JOIN billing.invoice_claim ic ON ic.tenant_id=c.tenant_id AND ic.claim_id=c.id
  WHERE ic.tenant_id=p_tenant AND ic.invoice_id=p_invoice AND ic.active ORDER BY c.id FOR SHARE OF c;
 PERFORM 1 FROM claim.claim_version cv JOIN billing.invoice_claim ic ON ic.tenant_id=cv.tenant_id AND ic.claim_id=cv.claim_id AND ic.claim_version_no=cv.version_no
  WHERE ic.tenant_id=p_tenant AND ic.invoice_id=p_invoice AND ic.active ORDER BY cv.id FOR SHARE OF cv;
 PERFORM 1 FROM health.health_case hc JOIN claim.claim c ON c.tenant_id=hc.tenant_id AND c.case_id=hc.id
  JOIN billing.invoice_claim ic ON ic.tenant_id=c.tenant_id AND ic.claim_id=c.id
  WHERE ic.tenant_id=p_tenant AND ic.invoice_id=p_invoice AND ic.active ORDER BY hc.id FOR SHARE OF hc;
 PERFORM 1 FROM health.inpatient_stay st JOIN claim.claim c ON c.tenant_id=st.tenant_id AND c.source_id=st.id AND c.source_type='INPATIENT_STAY'
  JOIN billing.invoice_claim ic ON ic.tenant_id=c.tenant_id AND ic.claim_id=c.id
  WHERE ic.tenant_id=p_tenant AND ic.invoice_id=p_invoice AND ic.active ORDER BY st.id FOR SHARE OF st;
 SELECT count(*) INTO allocation_count FROM billing.invoice_claim WHERE tenant_id=p_tenant AND invoice_id=p_invoice AND active;
 IF allocation_count<1 THEN RAISE EXCEPTION 'capture has no live allocations' USING ERRCODE='23514'; END IF;
 SELECT * INTO fact FROM claim.monthly_invoice_case_classification(p_tenant,p_invoice,p_provider);
 INSERT INTO claim.invoice_classification_capture
  (tenant_id,invoice_id,provider_id,invoice_row_version,schema_version,evaluator_version,outcome,reason,case_type,allocation_count,lineage)
 VALUES(p_tenant,p_invoice,p_provider,inv.row_version,'invoice-classification-capture-v1','monthly-health-case-type-v1',
  CASE WHEN fact.known AND jsonb_array_length(fact.lineage)=allocation_count THEN 'KNOWN' ELSE 'UNKNOWN' END,
  CASE WHEN fact.known AND jsonb_array_length(fact.lineage)=allocation_count THEN 'CLASSIFIED' ELSE 'UNSUPPORTED_SOURCE' END,
  CASE WHEN fact.known AND jsonb_array_length(fact.lineage)=allocation_count THEN fact.case_type ELSE NULL END,
  allocation_count,fact.lineage);
END $$;
REVOKE ALL ON FUNCTION claim.capture_invoice_classification(uuid,uuid,uuid) FROM PUBLIC;
-- A trigger on the actual first submit transition is the command authority.
-- The application role cannot invoke capture later against a corrected header.
CREATE FUNCTION claim.tg_capture_invoice_classification() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform,billing,claim,health AS $$
BEGIN
 IF TG_OP<>'UPDATE' OR OLD.status<>'DRAFT' OR NEW.status<>'SUBMITTED' OR NEW.domain_code<>'HEALTH' THEN
  RAISE EXCEPTION 'classification capture requires first HEALTH submit' USING ERRCODE='23514';
 END IF;
 PERFORM claim.capture_invoice_classification(NEW.tenant_id,NEW.id,NEW.provider_organization_id);
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION claim.tg_capture_invoice_classification() FROM PUBLIC;
CREATE TRIGGER tg_invoice_classification_capture_after_submit AFTER UPDATE OF status ON billing.invoice
 FOR EACH ROW WHEN (OLD.status='DRAFT' AND NEW.status='SUBMITTED' AND NEW.domain_code='HEALTH')
 EXECUTE FUNCTION claim.tg_capture_invoice_classification();
CREATE FUNCTION claim.monthly_invoice_case_classification_full(p_tenant uuid,p_invoice uuid,p_provider uuid)
RETURNS jsonb LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform,billing,claim,health AS $$
DECLARE saved claim.invoice_classification_capture%ROWTYPE; live record; actual_provider uuid;
BEGIN
 IF p_tenant IS DISTINCT FROM platform.current_tenant_id() THEN
  RAISE EXCEPTION 'classification tenant mismatch' USING ERRCODE='42501';
 END IF;
 SELECT provider_organization_id INTO actual_provider FROM billing.invoice WHERE tenant_id=p_tenant AND id=p_invoice;
 IF NOT FOUND OR actual_provider<>p_provider THEN
  RAISE EXCEPTION 'classification invoice/provider mismatch' USING ERRCODE='42501';
 END IF;
 SELECT * INTO saved FROM claim.invoice_classification_capture WHERE tenant_id=p_tenant AND invoice_id=p_invoice;
 IF FOUND THEN
  IF saved.schema_version<>'invoice-classification-capture-v1' OR saved.evaluator_version<>'monthly-health-case-type-v1' OR saved.provider_id<>p_provider THEN
   RAISE EXCEPTION 'unsupported classification capture' USING ERRCODE='23514';
  END IF;
  RETURN jsonb_build_object('known',saved.outcome='KNOWN','case_type',saved.case_type,'lineage',saved.lineage);
 END IF;
 SELECT * INTO live FROM claim.monthly_invoice_case_classification(p_tenant,p_invoice,p_provider);
 RETURN to_jsonb(live);
END $$;
REVOKE ALL ON FUNCTION claim.monthly_invoice_case_classification_full(uuid,uuid,uuid) FROM PUBLIC;
CREATE OR REPLACE FUNCTION claim.monthly_invoice_case_classification_json(p_tenant uuid,p_invoice uuid,p_provider uuid)
RETURNS jsonb LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform,billing,claim,health AS $$
DECLARE full_fact jsonb;
BEGIN
 full_fact:=claim.monthly_invoice_case_classification_full(p_tenant,p_invoice,p_provider);
 RETURN jsonb_build_object('known',full_fact->'known','case_type',full_fact->'case_type');
END $$;
REVOKE ALL ON FUNCTION claim.monthly_invoice_case_classification_json(uuid,uuid,uuid) FROM PUBLIC;
CREATE FUNCTION claim.insert_monthly_count_members(p_tenant uuid,p_decision uuid,p_basis text,p_zone text,p_grouping text,p_ids uuid[])
RETURNS bigint LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform,billing,claim,health AS $$
DECLARE inserted bigint; d platform.health_finance_policy_monthly_count_decision%ROWTYPE;
BEGIN
 IF p_tenant IS DISTINCT FROM platform.current_tenant_id() THEN
  RAISE EXCEPTION 'monthly proof parent unavailable' USING ERRCODE='42501';
 END IF;
 SELECT * INTO d FROM platform.health_finance_policy_monthly_count_decision
  WHERE tenant_id=p_tenant AND id=p_decision AND NOT sealed FOR SHARE;
 IF NOT FOUND OR p_basis<>d.date_basis OR p_zone<>d.tenant_zone OR p_grouping<>d.population_grouping
    OR coalesce(array_length(p_ids,1),0)<>d.selected_member_count
    OR (SELECT count(DISTINCT x) FROM unnest(p_ids) x)<>d.selected_member_count
    OR (SELECT count(*) FROM billing.batch_invoice bi WHERE bi.tenant_id=p_tenant AND bi.batch_id=d.batch_id AND bi.active)<>d.selected_member_count
    OR EXISTS(SELECT 1 FROM billing.batch_invoice bi WHERE bi.tenant_id=p_tenant AND bi.batch_id=d.batch_id AND bi.active AND NOT bi.invoice_id=ANY(p_ids)) THEN
  RAISE EXCEPTION 'monthly member proof does not match decision batch' USING ERRCODE='23514';
 END IF;
 INSERT INTO platform.health_finance_policy_monthly_count_member
  (tenant_id,decision_id,invoice_id,invoice_row_version,basis_date,status,provider_id,payer_id,domain_code,currency_code,case_type,lineage)
 SELECT i.tenant_id,p_decision,i.id,i.row_version,
  CASE WHEN p_basis='INVOICE_DATE' THEN i.invoice_date ELSE (i.created_at AT TIME ZONE p_zone)::date END,
  i.status,i.provider_organization_id,i.payer_organization_id,i.domain_code,i.currency_code,
  f.doc->>'case_type',coalesce(f.doc->'lineage','[]'::jsonb)
 FROM billing.invoice i
 CROSS JOIN LATERAL (SELECT CASE WHEN p_grouping='HEALTH_CASE_TYPE' THEN
  claim.monthly_invoice_case_classification_full(i.tenant_id,i.id,i.provider_organization_id) ELSE NULL::jsonb END AS doc) f
 WHERE i.tenant_id=p_tenant AND i.id=ANY(p_ids);
 GET DIAGNOSTICS inserted=ROW_COUNT;
 RETURN inserted;
END $$;
CREATE FUNCTION claim.insert_monthly_count_witness(p_tenant uuid,p_decision uuid,p_basis text,p_zone text,p_grouping text,
 p_payer uuid,p_domain text,p_currency text,p_cohort text,p_provider uuid,p_statuses text[],p_from date,p_to date,p_class text,p_limit integer)
RETURNS bigint LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform,billing,claim,health AS $$
DECLARE inserted bigint; d platform.health_finance_policy_monthly_count_decision%ROWTYPE;
BEGIN
 IF p_tenant IS DISTINCT FROM platform.current_tenant_id() THEN
  RAISE EXCEPTION 'monthly proof parent unavailable' USING ERRCODE='42501';
 END IF;
 SELECT * INTO d FROM platform.health_finance_policy_monthly_count_decision
  WHERE tenant_id=p_tenant AND id=p_decision AND NOT sealed FOR SHARE;
 IF NOT FOUND OR p_basis<>d.date_basis OR p_zone<>d.tenant_zone OR p_grouping<>d.population_grouping
    OR p_payer<>d.payer_id OR p_domain<>d.domain_code OR p_currency<>d.currency_code OR p_cohort<>d.cohort
    OR p_provider<>d.provider_id OR p_statuses<>d.statuses OR p_from<>d.source_from OR p_to<>d.source_to
    OR p_class IS DISTINCT FROM coalesce(d.selected_case_type,'') OR p_limit<>d.witness_count THEN
  RAISE EXCEPTION 'monthly witness request does not match decision' USING ERRCODE='23514';
 END IF;
 INSERT INTO platform.health_finance_policy_monthly_count_witness
  (tenant_id,decision_id,invoice_id,invoice_row_version,basis_date,status,provider_id,payer_id,domain_code,currency_code,case_type,lineage)
 SELECT i.tenant_id,p_decision,i.id,i.row_version,
  CASE WHEN p_basis='INVOICE_DATE' THEN i.invoice_date ELSE (i.created_at AT TIME ZONE p_zone)::date END,
  i.status,i.provider_organization_id,i.payer_organization_id,i.domain_code,i.currency_code,
  f.doc->>'case_type',coalesce(f.doc->'lineage','[]'::jsonb)
 FROM billing.invoice i
 CROSS JOIN LATERAL (SELECT CASE WHEN p_grouping='HEALTH_CASE_TYPE' THEN
  claim.monthly_invoice_case_classification_full(i.tenant_id,i.id,i.provider_organization_id) ELSE NULL::jsonb END AS doc) f
 WHERE i.tenant_id=p_tenant AND i.payer_organization_id=p_payer
  AND i.domain_code=p_domain AND i.currency_code=p_currency
  AND (p_cohort='PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS' OR i.provider_organization_id=p_provider)
  AND i.status=ANY(p_statuses)
  AND (CASE WHEN p_basis='INVOICE_DATE' THEN i.invoice_date ELSE (i.created_at AT TIME ZONE p_zone)::date END) BETWEEN p_from AND p_to
  AND (p_grouping='NONE' OR f.doc->>'case_type'=p_class)
 ORDER BY i.id LIMIT p_limit;
 GET DIAGNOSTICS inserted=ROW_COUNT;
 RETURN inserted;
END $$;
REVOKE ALL ON FUNCTION claim.insert_monthly_count_members(uuid,uuid,text,text,text,uuid[]) FROM PUBLIC;
REVOKE ALL ON FUNCTION claim.insert_monthly_count_witness(uuid,uuid,text,text,text,uuid,text,text,text,uuid,text[],date,date,text,integer) FROM PUBLIC;
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT EXECUTE ON FUNCTION claim.monthly_invoice_case_classification_json(uuid,uuid,uuid) TO kapsora_app;
  GRANT EXECUTE ON FUNCTION claim.insert_monthly_count_members(uuid,uuid,text,text,text,uuid[]) TO kapsora_app;
  GRANT EXECUTE ON FUNCTION claim.insert_monthly_count_witness(uuid,uuid,text,text,text,uuid,text,text,text,uuid,text[],date,date,text,integer) TO kapsora_app;
  REVOKE ALL ON claim.invoice_classification_capture FROM kapsora_app;
 END IF;
END $$;
SELECT platform.enable_tenant_rls(t) FROM unnest(ARRAY[
 'platform.health_finance_policy_monthly_count_exception','platform.health_finance_policy_monthly_count_activation',
 'platform.health_finance_policy_monthly_count_receipt','platform.health_finance_policy_monthly_count_decision',
 'platform.health_finance_policy_monthly_count_member','platform.health_finance_policy_monthly_count_witness']::regclass[]) t;
SELECT platform.make_append_only(t) FROM unnest(ARRAY[
 'platform.health_finance_policy_monthly_count_exception','platform.health_finance_policy_monthly_count_activation',
 'platform.health_finance_policy_monthly_count_receipt','platform.health_finance_policy_monthly_count_member',
 'platform.health_finance_policy_monthly_count_witness']::regclass[]) t;
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT ON platform.health_finance_policy_monthly_count_exception,
    platform.health_finance_policy_monthly_count_activation,platform.health_finance_policy_monthly_count_receipt TO kapsora_app;
  GRANT INSERT,UPDATE ON platform.health_finance_policy_monthly_count_decision TO kapsora_app;
  REVOKE INSERT ON platform.health_finance_policy_monthly_count_member,platform.health_finance_policy_monthly_count_witness FROM kapsora_app;
  REVOKE SELECT ON platform.health_finance_policy_monthly_count_decision, platform.health_finance_policy_monthly_count_member, platform.health_finance_policy_monthly_count_witness FROM kapsora_app;
  GRANT SELECT(tenant_id,id,sealed) ON platform.health_finance_policy_monthly_count_decision TO kapsora_app;
 END IF;
END $$;
