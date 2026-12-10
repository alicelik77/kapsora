-- Generic, source-backed stay billing. Occupancy segments and historical NIGHT
-- reconciliation remain separate from these priced service rows.
CREATE TABLE health.stay_quantity_profile (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 program_id uuid NOT NULL,
 service_definition_id uuid NOT NULL,
 supersedes_profile_id uuid,
 version_no integer NOT NULL CHECK (version_no > 0),
 basis text NOT NULL CHECK (basis IN ('EXPLICIT_QUANTITY','INCLUSIVE_CIVIL_DAYS')),
 tenant_zone text NOT NULL CHECK (length(tenant_zone) BETWEEN 1 AND 100),
 source_reference text NOT NULL CHECK (length(source_reference) BETWEEN 1 AND 400),
 effective_from date NOT NULL,
 effective_to date,
 status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','PUBLISHED')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 created_by uuid NOT NULL REFERENCES iam.actor(id),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 published_at timestamptz,
 published_by uuid REFERENCES iam.actor(id),
 row_version bigint NOT NULL DEFAULT 1,
 CONSTRAINT uq_stay_quantity_profile_tenant_id UNIQUE (tenant_id,id),
 CONSTRAINT uq_stay_quantity_profile_version UNIQUE (tenant_id,program_id,service_definition_id,version_no),
 CONSTRAINT fk_stay_quantity_profile_program FOREIGN KEY (tenant_id,program_id) REFERENCES benefit.program(tenant_id,id),
 CONSTRAINT fk_stay_quantity_profile_service FOREIGN KEY (tenant_id,service_definition_id) REFERENCES catalog.service_definition(tenant_id,id),
 CONSTRAINT fk_stay_quantity_profile_supersedes FOREIGN KEY (tenant_id,supersedes_profile_id) REFERENCES health.stay_quantity_profile(tenant_id,id),
 CONSTRAINT ck_stay_quantity_profile_dates CHECK (effective_to IS NULL OR effective_to >= effective_from),
 CONSTRAINT ck_stay_quantity_profile_publication CHECK ((status='DRAFT' AND published_at IS NULL AND published_by IS NULL) OR (status='PUBLISHED' AND published_at IS NOT NULL AND published_by IS NOT NULL AND published_by<>created_by))
);
CREATE INDEX ix_stay_quantity_profile_lookup ON health.stay_quantity_profile
 (tenant_id,program_id,service_definition_id,effective_from DESC) WHERE status='PUBLISHED';
-- Publication serialises by tenant/program/service. A separate immutable event cuts
-- the old operational interval while retaining its published content and frozen rows.
CREATE TABLE health.stay_quantity_profile_supersession (
 tenant_id uuid NOT NULL,
 old_profile_id uuid NOT NULL,
 new_profile_id uuid NOT NULL,
 cutoff_date date NOT NULL,
 published_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 published_by uuid NOT NULL REFERENCES iam.actor(id),
 PRIMARY KEY (tenant_id,old_profile_id),
 UNIQUE (tenant_id,new_profile_id),
 CONSTRAINT fk_stay_profile_supersession_old FOREIGN KEY (tenant_id,old_profile_id) REFERENCES health.stay_quantity_profile(tenant_id,id),
 CONSTRAINT fk_stay_profile_supersession_new FOREIGN KEY (tenant_id,new_profile_id) REFERENCES health.stay_quantity_profile(tenant_id,id),
 CHECK (old_profile_id<>new_profile_id)
);
SELECT platform.enable_tenant_rls('health.stay_quantity_profile_supersession'::regclass);
CREATE FUNCTION health.guard_stay_profile_supersession() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'stay profile supersession is immutable'; END $$;
CREATE TRIGGER guard_stay_profile_supersession BEFORE UPDATE OR DELETE ON health.stay_quantity_profile_supersession
 FOR EACH ROW EXECUTE FUNCTION health.guard_stay_profile_supersession();
SELECT platform.attach_touch_row('health.stay_quantity_profile'::regclass);
SELECT platform.enable_tenant_rls('health.stay_quantity_profile'::regclass);
CREATE FUNCTION health.guard_stay_quantity_profile() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.tenant_id,NEW.program_id,NEW.service_definition_id,NEW.version_no,NEW.basis,
     NEW.tenant_zone,NEW.source_reference,NEW.effective_from,NEW.effective_to,NEW.created_by,NEW.supersedes_profile_id)
    IS DISTINCT FROM
    (OLD.tenant_id,OLD.program_id,OLD.service_definition_id,OLD.version_no,OLD.basis,
     OLD.tenant_zone,OLD.source_reference,OLD.effective_from,OLD.effective_to,OLD.created_by,OLD.supersedes_profile_id)
    OR OLD.status<>'DRAFT' OR NEW.status<>'PUBLISHED' THEN
   RAISE EXCEPTION 'stay quantity profile content is immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_stay_quantity_profile BEFORE UPDATE ON health.stay_quantity_profile
 FOR EACH ROW EXECUTE FUNCTION health.guard_stay_quantity_profile();

CREATE TABLE health.stay_billable_service (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL,
 stay_id uuid NOT NULL,
 service_definition_id uuid NOT NULL,
 profile_id uuid NOT NULL,
 profile_version_no integer NOT NULL,
 unit_type text NOT NULL,
 basis text NOT NULL CHECK (basis IN ('EXPLICIT_QUANTITY','INCLUSIVE_CIVIL_DAYS')),
 tenant_zone text NOT NULL,
 start_date date,
 end_date date,
 explicit_quantity numeric(20,6),
 billing_quantity numeric(20,6) NOT NULL CHECK (billing_quantity > 0),
 entitlement_quantity numeric(20,6) CHECK (entitlement_quantity > 0),
 authorization_id uuid,
 source_revision bigint NOT NULL,
 source_hash text NOT NULL CHECK (length(source_hash)=64),
 state text NOT NULL CHECK (state IN ('PROVISIONAL','FROZEN')),
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 accepted_by uuid NOT NULL REFERENCES iam.actor(id),
 frozen_at timestamptz,
 frozen_by uuid REFERENCES iam.actor(id),
 CONSTRAINT uq_stay_billable_service_tenant_id UNIQUE (tenant_id,id),
 CONSTRAINT uq_stay_billable_service_stay_service UNIQUE (tenant_id,stay_id,service_definition_id),
 CONSTRAINT fk_stay_billable_service_stay FOREIGN KEY (tenant_id,stay_id) REFERENCES health.inpatient_stay(tenant_id,id),
 CONSTRAINT fk_stay_billable_service_service FOREIGN KEY (tenant_id,service_definition_id) REFERENCES catalog.service_definition(tenant_id,id),
 CONSTRAINT fk_stay_billable_service_profile FOREIGN KEY (tenant_id,profile_id) REFERENCES health.stay_quantity_profile(tenant_id,id),
 CONSTRAINT fk_stay_billable_service_authorization FOREIGN KEY (tenant_id,authorization_id) REFERENCES service.authorization(tenant_id,id),
 CONSTRAINT ck_stay_billable_service_basis CHECK (
   (basis='INCLUSIVE_CIVIL_DAYS' AND start_date IS NOT NULL AND end_date IS NOT NULL AND end_date>=start_date AND explicit_quantity IS NULL)
   OR (basis='EXPLICIT_QUANTITY' AND explicit_quantity>0 AND start_date IS NULL AND end_date IS NULL)),
 CONSTRAINT ck_stay_billable_service_state CHECK (
   (state='PROVISIONAL' AND frozen_at IS NULL AND frozen_by IS NULL)
   OR (state='FROZEN' AND frozen_at IS NOT NULL AND frozen_by IS NOT NULL AND entitlement_quantity IS NOT NULL))
);
CREATE INDEX ix_stay_billable_service_stay ON health.stay_billable_service(tenant_id,stay_id);
SELECT platform.enable_tenant_rls('health.stay_billable_service'::regclass);
CREATE FUNCTION health.guard_stay_billable_service() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.state='FROZEN' THEN RAISE EXCEPTION 'frozen stay billing evidence is immutable'; END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 IF NEW.state<>'FROZEN' THEN RAISE EXCEPTION 'stay billing rows must be replaced, not mutated'; END IF;
 IF NEW.state='FROZEN' AND (NEW.tenant_id,NEW.stay_id,NEW.service_definition_id,NEW.profile_id,
    NEW.profile_version_no,NEW.unit_type,NEW.basis,NEW.tenant_zone,NEW.start_date,NEW.end_date,
    NEW.explicit_quantity,NEW.billing_quantity,NEW.authorization_id,NEW.source_revision,
    NEW.accepted_at,NEW.accepted_by)
   IS DISTINCT FROM (OLD.tenant_id,OLD.stay_id,OLD.service_definition_id,OLD.profile_id,
    OLD.profile_version_no,OLD.unit_type,OLD.basis,OLD.tenant_zone,OLD.start_date,OLD.end_date,
    OLD.explicit_quantity,OLD.billing_quantity,OLD.authorization_id,OLD.source_revision,
    OLD.accepted_at,OLD.accepted_by) THEN
   RAISE EXCEPTION 'stay billing source changed during freeze';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_stay_billable_service BEFORE UPDATE ON health.stay_billable_service
 FOR EACH ROW EXECUTE FUNCTION health.guard_stay_billable_service();
CREATE TRIGGER guard_stay_billable_service_delete BEFORE DELETE ON health.stay_billable_service
 FOR EACH ROW EXECUTE FUNCTION health.guard_stay_billable_service();
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT,UPDATE ON health.stay_quantity_profile TO kapsora_app;
  GRANT SELECT,INSERT ON health.stay_quantity_profile_supersession TO kapsora_app;
  GRANT SELECT,INSERT,UPDATE,DELETE ON health.stay_billable_service TO kapsora_app;
 END IF;
END $$;
