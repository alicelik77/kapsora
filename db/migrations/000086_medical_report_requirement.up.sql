-- Immutable versions of tenant/program/service report requirements. Disabled versions
-- are explicit so an operator can end a requirement without deleting its evidence.
CREATE TABLE health.medical_report_requirement (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 program_id uuid NOT NULL,
 service_definition_id uuid NOT NULL,
 supersedes_requirement_id uuid,
 schema_version text NOT NULL CHECK (length(schema_version) BETWEEN 1 AND 64),
 required boolean NOT NULL,
 report_type text NOT NULL CHECK (report_type ~ '^[A-Z][A-Z0-9_.-]{0,63}$'),
 report_subtype text CHECK (report_subtype IS NULL OR report_subtype ~ '^[A-Z][A-Z0-9_.-]{0,63}$'),
 effective_from date NOT NULL,
 effective_to date,
 source_ref text NOT NULL CHECK (length(source_ref) BETWEEN 1 AND 500),
 status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','ACTIVE')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 created_by uuid NOT NULL REFERENCES iam.actor(id),
 activated_at timestamptz,
 activated_by uuid REFERENCES iam.actor(id),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 row_version bigint NOT NULL DEFAULT 1,
 CONSTRAINT uq_report_requirement_tenant_id UNIQUE (tenant_id,id),
 CONSTRAINT uq_report_requirement_version UNIQUE (tenant_id,program_id,service_definition_id,schema_version),
 CONSTRAINT ck_report_requirement_dates CHECK (effective_to IS NULL OR effective_to >= effective_from),
 CONSTRAINT fk_report_requirement_program FOREIGN KEY (tenant_id,program_id) REFERENCES benefit.program(tenant_id,id),
 CONSTRAINT fk_report_requirement_service FOREIGN KEY (tenant_id,service_definition_id) REFERENCES catalog.service_definition(tenant_id,id),
 CONSTRAINT fk_report_requirement_supersedes FOREIGN KEY (tenant_id,supersedes_requirement_id) REFERENCES health.medical_report_requirement(tenant_id,id)
);
CREATE INDEX ix_report_requirement_lookup ON health.medical_report_requirement
 (tenant_id,program_id,service_definition_id,effective_from DESC) WHERE status='ACTIVE';
SELECT platform.attach_touch_row('health.medical_report_requirement'::regclass);
SELECT platform.enable_tenant_rls('health.medical_report_requirement'::regclass);
CREATE TABLE health.medical_report_requirement_supersession (
 tenant_id uuid NOT NULL,
 old_requirement_id uuid NOT NULL,
 new_requirement_id uuid NOT NULL,
 cutoff_date date NOT NULL,
 activated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 activated_by uuid NOT NULL REFERENCES iam.actor(id),
 PRIMARY KEY (tenant_id,old_requirement_id),
 UNIQUE (tenant_id,new_requirement_id),
 FOREIGN KEY (tenant_id,old_requirement_id) REFERENCES health.medical_report_requirement(tenant_id,id),
 FOREIGN KEY (tenant_id,new_requirement_id) REFERENCES health.medical_report_requirement(tenant_id,id),
 CHECK (old_requirement_id<>new_requirement_id)
);
SELECT platform.enable_tenant_rls('health.medical_report_requirement_supersession'::regclass);
CREATE FUNCTION health.guard_medical_report_requirement_supersession() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'report requirement supersession is immutable'; END $$;
CREATE TRIGGER guard_medical_report_requirement_supersession BEFORE UPDATE OR DELETE ON health.medical_report_requirement_supersession
 FOR EACH ROW EXECUTE FUNCTION health.guard_medical_report_requirement_supersession();
CREATE FUNCTION health.guard_medical_report_requirement() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.tenant_id,NEW.program_id,NEW.service_definition_id,NEW.supersedes_requirement_id,NEW.schema_version,NEW.required,
     NEW.report_type,NEW.report_subtype,NEW.effective_from,NEW.effective_to,NEW.source_ref,NEW.created_by)
    IS DISTINCT FROM
    (OLD.tenant_id,OLD.program_id,OLD.service_definition_id,OLD.supersedes_requirement_id,OLD.schema_version,OLD.required,
     OLD.report_type,OLD.report_subtype,OLD.effective_from,OLD.effective_to,OLD.source_ref,OLD.created_by)
 THEN RAISE EXCEPTION 'report requirement content is immutable'; END IF;
 IF OLD.status='ACTIVE' AND NEW.status<>OLD.status THEN RAISE EXCEPTION 'published report requirement is immutable'; END IF;
 IF OLD.status='DRAFT' AND NEW.status='ACTIVE' AND (NEW.activated_by IS NULL OR NEW.activated_by=OLD.created_by)
 THEN RAISE EXCEPTION 'report requirement checker must differ from maker'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_medical_report_requirement BEFORE UPDATE ON health.medical_report_requirement
 FOR EACH ROW EXECUTE FUNCTION health.guard_medical_report_requirement();
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT,UPDATE ON health.medical_report_requirement TO kapsora_app;
  GRANT SELECT,INSERT ON health.medical_report_requirement_supersession TO kapsora_app;
 END IF;
END $$;
