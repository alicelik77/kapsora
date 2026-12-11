-- Isolated synthetic matching rehearsal. No billing/claim/payment association.
CREATE TABLE fiscal.synthetic_match_cohort (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 provider_organization_id uuid NOT NULL,
 scenario_key text NOT NULL CHECK(length(scenario_key) BETWEEN 1 AND 80),
 fixture_set text NOT NULL,
 fixture_version integer NOT NULL CHECK(fixture_version>0),
 generator_version text NOT NULL,
 policy_version text NOT NULL,
 manifest_sha256 bytea NOT NULL CHECK(octet_length(manifest_sha256)=32),
 target_set_sha256 bytea NOT NULL CHECK(octet_length(target_set_sha256)=32),
 source_count integer NOT NULL CHECK(source_count BETWEEN 1 AND 1000),
 target_count integer NOT NULL CHECK(target_count BETWEEN 1 AND 2000),
 state text NOT NULL DEFAULT 'OPEN' CHECK(state IN('OPEN','SEALED','COMPLETE')),
 row_version bigint NOT NULL DEFAULT 1 CHECK(row_version>0),
 created_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 sealed_at timestamptz,
 completed_at timestamptz,
 UNIQUE(tenant_id,id),
 CONSTRAINT uq_match_cohort_scenario UNIQUE(tenant_id,provider_organization_id,scenario_key,manifest_sha256),
 CONSTRAINT fk_match_cohort_provider FOREIGN KEY(tenant_id,provider_organization_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_match_cohort_state CHECK((state='OPEN' AND sealed_at IS NULL AND completed_at IS NULL) OR (state='SEALED' AND sealed_at IS NOT NULL AND completed_at IS NULL) OR (state='COMPLETE' AND sealed_at IS NOT NULL AND completed_at IS NOT NULL))
);
CREATE TABLE fiscal.synthetic_match_source (
 tenant_id uuid NOT NULL,
 cohort_id uuid NOT NULL,
 sequence_no integer NOT NULL CHECK(sequence_no BETWEEN 0 AND 999),
 document_id uuid NOT NULL,
 inbox_id uuid NOT NULL,
 raw_sha256 bytea NOT NULL CHECK(octet_length(raw_sha256)=32),
 fixture_key text NOT NULL CHECK(length(fixture_key) BETWEEN 1 AND 80),
 ettn uuid NOT NULL,
 enrolled_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,cohort_id,sequence_no),
 UNIQUE(tenant_id,cohort_id,sequence_no,raw_sha256),
 UNIQUE(tenant_id,cohort_id,inbox_id),
 FOREIGN KEY(tenant_id,cohort_id) REFERENCES fiscal.synthetic_match_cohort(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,inbox_id,raw_sha256) REFERENCES fiscal.review_inbox(tenant_id,id,raw_sha256) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,document_id) REFERENCES document.object(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE fiscal.synthetic_match_provider (
 tenant_id uuid NOT NULL,
 cohort_id uuid NOT NULL,
 supplier_key text NOT NULL CHECK(length(supplier_key) BETWEEN 1 AND 64),
 provider_organization_id uuid NOT NULL,
 mapping_version integer NOT NULL DEFAULT 1 CHECK(mapping_version=1),
 PRIMARY KEY(tenant_id,cohort_id,supplier_key),
 FOREIGN KEY(tenant_id,cohort_id) REFERENCES fiscal.synthetic_match_cohort(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,provider_organization_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE fiscal.synthetic_match_target (
 tenant_id uuid NOT NULL,
 cohort_id uuid NOT NULL,
 target_key text NOT NULL CHECK(length(target_key) BETWEEN 1 AND 80),
 claim_ref text NOT NULL CHECK(length(claim_ref) BETWEEN 1 AND 64),
 batch_ref text NOT NULL CHECK(length(batch_ref) BETWEEN 1 AND 64),
 provider_organization_id uuid NOT NULL,
 issue_date date NOT NULL,
 currency_code char(3) NOT NULL,
 amount_text text NOT NULL CHECK(amount_text ~ '^(0|[1-9][0-9]*)(\.[0-9]+)?$' AND length(amount_text)<=64),
 PRIMARY KEY(tenant_id,cohort_id,target_key),
 FOREIGN KEY(tenant_id,cohort_id) REFERENCES fiscal.synthetic_match_cohort(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,provider_organization_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE fiscal.synthetic_match_run (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL,
 cohort_id uuid NOT NULL,
 manifest_sha256 bytea NOT NULL CHECK(octet_length(manifest_sha256)=32),
 target_set_sha256 bytea NOT NULL CHECK(octet_length(target_set_sha256)=32),
 policy_version text NOT NULL,
 status text NOT NULL DEFAULT 'ACTIVE' CHECK(status IN('ACTIVE','COMPLETE','FAILED')),
 next_sequence integer NOT NULL DEFAULT 0 CHECK(next_sequence BETWEEN 0 AND 1000),
 lease_owner uuid,
 lease_until timestamptz,
 matched_count integer NOT NULL DEFAULT 0,
 ambiguous_count integer NOT NULL DEFAULT 0,
 unknown_provider_count integer NOT NULL DEFAULT 0,
 unmatched_count integer NOT NULL DEFAULT 0,
 invalid_source_count integer NOT NULL DEFAULT 0,
 started_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 completed_at timestamptz,
 UNIQUE(tenant_id,id),
 UNIQUE(tenant_id,id,cohort_id),
 UNIQUE(tenant_id,cohort_id,manifest_sha256,target_set_sha256,policy_version),
 FOREIGN KEY(tenant_id,cohort_id) REFERENCES fiscal.synthetic_match_cohort(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_match_run_complete CHECK(status<>'COMPLETE' OR completed_at IS NOT NULL)
);
CREATE TABLE fiscal.synthetic_match_trace (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL,
 cohort_id uuid NOT NULL,
 run_id uuid NOT NULL,
 sequence_no integer NOT NULL,
 raw_sha256 bytea NOT NULL CHECK(octet_length(raw_sha256)=32),
 outcome text NOT NULL CHECK(outcome IN('SYNTHETIC_MATCHED','AMBIGUOUS','UNMATCHED','UNKNOWN_PROVIDER','INVALID_SOURCE')),
 target_key text,
 reason_code text NOT NULL CHECK(length(reason_code) BETWEEN 1 AND 80),
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(tenant_id,run_id,sequence_no),
 FOREIGN KEY(tenant_id,cohort_id,sequence_no,raw_sha256) REFERENCES fiscal.synthetic_match_source(tenant_id,cohort_id,sequence_no,raw_sha256) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,run_id,cohort_id) REFERENCES fiscal.synthetic_match_run(tenant_id,id,cohort_id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,cohort_id,target_key) REFERENCES fiscal.synthetic_match_target(tenant_id,cohort_id,target_key) ON DELETE RESTRICT,
 CONSTRAINT ck_match_trace_target CHECK((outcome='SYNTHETIC_MATCHED' AND target_key IS NOT NULL) OR (outcome<>'SYNTHETIC_MATCHED' AND target_key IS NULL))
);
CREATE INDEX ix_match_trace_page ON fiscal.synthetic_match_trace(tenant_id,run_id,sequence_no);

CREATE FUNCTION fiscal.guard_synthetic_match_cohort() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='UPDATE' THEN
  IF NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR NEW.provider_organization_id IS DISTINCT FROM OLD.provider_organization_id OR NEW.scenario_key IS DISTINCT FROM OLD.scenario_key OR NEW.fixture_set IS DISTINCT FROM OLD.fixture_set OR NEW.fixture_version IS DISTINCT FROM OLD.fixture_version OR NEW.generator_version IS DISTINCT FROM OLD.generator_version OR NEW.policy_version IS DISTINCT FROM OLD.policy_version OR NEW.manifest_sha256 IS DISTINCT FROM OLD.manifest_sha256 OR NEW.target_set_sha256 IS DISTINCT FROM OLD.target_set_sha256 OR NEW.source_count IS DISTINCT FROM OLD.source_count OR NEW.target_count IS DISTINCT FROM OLD.target_count OR NEW.created_by IS DISTINCT FROM OLD.created_by THEN
   RAISE EXCEPTION 'synthetic cohort provenance immutable' USING ERRCODE='23000';
  END IF;
  IF NOT ((OLD.state='OPEN' AND NEW.state IN('OPEN','SEALED')) OR (OLD.state='SEALED' AND NEW.state IN('SEALED','COMPLETE')) OR (OLD.state='COMPLETE' AND NEW.state='COMPLETE')) THEN
   RAISE EXCEPTION 'synthetic cohort state transition forbidden' USING ERRCODE='23000';
  END IF;
  IF NEW.row_version<>OLD.row_version+1 OR (OLD.state<>'OPEN' AND NEW.sealed_at IS DISTINCT FROM OLD.sealed_at) OR (OLD.state='COMPLETE' AND NEW.completed_at IS DISTINCT FROM OLD.completed_at) OR (OLD.state='SEALED' AND NEW.state='SEALED' AND NEW.completed_at IS NOT NULL) THEN
   RAISE EXCEPTION 'synthetic cohort transition evidence immutable' USING ERRCODE='23000';
  END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_guard_synthetic_match_cohort BEFORE UPDATE ON fiscal.synthetic_match_cohort FOR EACH ROW EXECUTE FUNCTION fiscal.guard_synthetic_match_cohort();
CREATE FUNCTION fiscal.guard_synthetic_match_run() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE expected_sources integer; cohort_state text; traced_sources integer; actual_matched integer; actual_ambiguous integer; actual_unknown integer; actual_unmatched integer; actual_invalid integer;
BEGIN
 SELECT source_count,state INTO expected_sources,cohort_state FROM fiscal.synthetic_match_cohort WHERE tenant_id=NEW.tenant_id AND id=NEW.cohort_id;
 IF expected_sources IS NULL OR NEW.next_sequence>expected_sources OR NEW.matched_count<0 OR NEW.ambiguous_count<0 OR NEW.unknown_provider_count<0 OR NEW.unmatched_count<0 OR NEW.invalid_source_count<0 OR NEW.matched_count+NEW.ambiguous_count+NEW.unknown_provider_count+NEW.unmatched_count+NEW.invalid_source_count<>NEW.next_sequence OR (NEW.lease_owner IS NULL)<>(NEW.lease_until IS NULL) THEN
  RAISE EXCEPTION 'synthetic run progress invalid' USING ERRCODE='23000';
 END IF;
 IF TG_OP='INSERT' THEN
  IF cohort_state<>'SEALED' OR NEW.status<>'ACTIVE' OR NEW.next_sequence<>0 OR NEW.completed_at IS NOT NULL THEN
   RAISE EXCEPTION 'synthetic run initial state invalid' USING ERRCODE='23000';
  END IF;
  RETURN NEW;
 END IF;
 IF NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR NEW.cohort_id IS DISTINCT FROM OLD.cohort_id OR NEW.manifest_sha256 IS DISTINCT FROM OLD.manifest_sha256 OR NEW.target_set_sha256 IS DISTINCT FROM OLD.target_set_sha256 OR NEW.policy_version IS DISTINCT FROM OLD.policy_version OR NEW.started_by IS DISTINCT FROM OLD.started_by OR NEW.started_at IS DISTINCT FROM OLD.started_at THEN
  RAISE EXCEPTION 'synthetic run provenance immutable' USING ERRCODE='23000';
 END IF;
 IF OLD.status='COMPLETE' OR OLD.status='FAILED' OR NEW.next_sequence<OLD.next_sequence OR NOT (OLD.status='ACTIVE' AND NEW.status IN('ACTIVE','COMPLETE','FAILED')) THEN
  RAISE EXCEPTION 'synthetic run terminal/progress immutable' USING ERRCODE='23000';
 END IF;
 IF NEW.status='COMPLETE' AND (NEW.next_sequence<>expected_sources OR NEW.completed_at IS NULL OR NEW.lease_owner IS NOT NULL OR NEW.lease_until IS NOT NULL) THEN
  RAISE EXCEPTION 'synthetic run completion invalid' USING ERRCODE='23000';
 END IF;
 IF NEW.status='COMPLETE' THEN
  SELECT count(*) INTO traced_sources FROM fiscal.synthetic_match_trace WHERE tenant_id=NEW.tenant_id AND run_id=NEW.id;
  IF traced_sources<>expected_sources THEN
   RAISE EXCEPTION 'synthetic run traces incomplete' USING ERRCODE='23000';
  END IF;
 END IF;
 IF NEW.status='ACTIVE' AND NEW.completed_at IS NOT NULL THEN
  RAISE EXCEPTION 'synthetic active run completed_at invalid' USING ERRCODE='23000';
 END IF;
 SELECT count(*),count(*) FILTER(WHERE outcome='SYNTHETIC_MATCHED'),count(*) FILTER(WHERE outcome='AMBIGUOUS'),count(*) FILTER(WHERE outcome='UNKNOWN_PROVIDER'),count(*) FILTER(WHERE outcome='UNMATCHED'),count(*) FILTER(WHERE outcome='INVALID_SOURCE')
 INTO traced_sources,actual_matched,actual_ambiguous,actual_unknown,actual_unmatched,actual_invalid
 FROM fiscal.synthetic_match_trace WHERE tenant_id=NEW.tenant_id AND run_id=NEW.id;
 IF traced_sources<>NEW.next_sequence OR actual_matched<>NEW.matched_count OR actual_ambiguous<>NEW.ambiguous_count OR actual_unknown<>NEW.unknown_provider_count OR actual_unmatched<>NEW.unmatched_count OR actual_invalid<>NEW.invalid_source_count THEN
  RAISE EXCEPTION 'synthetic run category counts mismatch immutable traces' USING ERRCODE='23000';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_guard_synthetic_match_run BEFORE INSERT OR UPDATE ON fiscal.synthetic_match_run FOR EACH ROW EXECUTE FUNCTION fiscal.guard_synthetic_match_run();
CREATE FUNCTION fiscal.guard_synthetic_match_enrollment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM fiscal.synthetic_match_cohort WHERE tenant_id=NEW.tenant_id AND id=NEW.cohort_id AND state='OPEN') THEN
  RAISE EXCEPTION 'synthetic cohort sealed' USING ERRCODE='23000';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_guard_synthetic_match_source BEFORE INSERT ON fiscal.synthetic_match_source FOR EACH ROW EXECUTE FUNCTION fiscal.guard_synthetic_match_enrollment();
CREATE TRIGGER trg_guard_synthetic_match_target BEFORE INSERT ON fiscal.synthetic_match_target FOR EACH ROW EXECUTE FUNCTION fiscal.guard_synthetic_match_enrollment();
CREATE TRIGGER trg_guard_synthetic_match_provider BEFORE INSERT ON fiscal.synthetic_match_provider FOR EACH ROW EXECUTE FUNCTION fiscal.guard_synthetic_match_enrollment();

SELECT platform.enable_tenant_rls('fiscal.synthetic_match_cohort'::regclass);
SELECT platform.enable_tenant_rls('fiscal.synthetic_match_source'::regclass);
SELECT platform.enable_tenant_rls('fiscal.synthetic_match_provider'::regclass);
SELECT platform.enable_tenant_rls('fiscal.synthetic_match_target'::regclass);
SELECT platform.enable_tenant_rls('fiscal.synthetic_match_run'::regclass);
SELECT platform.enable_tenant_rls('fiscal.synthetic_match_trace'::regclass);
SELECT platform.make_append_only('fiscal.synthetic_match_source'::regclass);
SELECT platform.make_append_only('fiscal.synthetic_match_provider'::regclass);
SELECT platform.make_append_only('fiscal.synthetic_match_target'::regclass);
SELECT platform.make_append_only('fiscal.synthetic_match_trace'::regclass);
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on' AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT,UPDATE ON fiscal.synthetic_match_cohort,fiscal.synthetic_match_run TO kapsora_app;
  GRANT SELECT,INSERT ON fiscal.synthetic_match_source,fiscal.synthetic_match_provider,fiscal.synthetic_match_target,fiscal.synthetic_match_trace TO kapsora_app;
 END IF;
END $$;
