-- Versioned, tenant-scoped clinical report metadata. A report version points to the
-- exact schema selected when its draft was written; later configuration cannot change it.
CREATE TABLE health.medical_report_detail_schema (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
    report_type text NOT NULL,
    report_subtype text,
    schema_version text NOT NULL,
    allowed_detail_keys text[] NOT NULL DEFAULT '{}',
    allowed_service_definition_ids uuid[] NOT NULL DEFAULT '{}',
    preparation_types text[] NOT NULL DEFAULT '{}',
    source_ref text NOT NULL,
    effective_from date NOT NULL,
    status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','ACTIVE','RETIRED')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    created_by uuid REFERENCES iam.actor(id),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    activated_at timestamptz,
    activated_by uuid REFERENCES iam.actor(id),
    row_version bigint NOT NULL DEFAULT 1,
    CONSTRAINT uq_report_detail_schema_tenant_id UNIQUE (tenant_id,id),
    CONSTRAINT ck_report_detail_schema_type CHECK (report_type ~ '^[A-Z][A-Z0-9_.-]{0,63}$'),
    CONSTRAINT ck_report_detail_schema_subtype CHECK (report_subtype IS NULL OR report_subtype ~ '^[A-Z][A-Z0-9_.-]{0,63}$'),
    CONSTRAINT ck_report_detail_schema_version CHECK (length(schema_version) BETWEEN 1 AND 64),
    CONSTRAINT ck_report_detail_schema_source CHECK (length(source_ref) BETWEEN 1 AND 500)
);
CREATE UNIQUE INDEX uq_report_detail_schema_version ON health.medical_report_detail_schema
    (tenant_id,report_type,COALESCE(report_subtype,''),schema_version);
CREATE UNIQUE INDEX uq_report_detail_schema_active_day ON health.medical_report_detail_schema
    (tenant_id,report_type,COALESCE(report_subtype,''),effective_from) WHERE status='ACTIVE';
CREATE INDEX ix_report_detail_schema_active ON health.medical_report_detail_schema
    (tenant_id,report_type,report_subtype,effective_from DESC)
    WHERE status = 'ACTIVE';
SELECT platform.attach_touch_row('health.medical_report_detail_schema'::regclass);
SELECT platform.enable_tenant_rls('health.medical_report_detail_schema'::regclass);

CREATE FUNCTION health.guard_medical_report_detail_schema() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.tenant_id,NEW.report_type,NEW.report_subtype,NEW.schema_version,
        NEW.allowed_detail_keys,NEW.allowed_service_definition_ids,NEW.preparation_types,
        NEW.source_ref,NEW.effective_from,NEW.created_by)
       IS DISTINCT FROM
       (OLD.tenant_id,OLD.report_type,OLD.report_subtype,OLD.schema_version,
        OLD.allowed_detail_keys,OLD.allowed_service_definition_ids,OLD.preparation_types,
        OLD.source_ref,OLD.effective_from,OLD.created_by) THEN
        RAISE EXCEPTION 'report detail schema content is immutable';
    END IF;
    IF NOT (OLD.status='DRAFT' AND NEW.status='ACTIVE' AND NEW.activated_by IS NOT NULL
        AND NEW.activated_by IS DISTINCT FROM OLD.created_by AND NEW.activated_at IS NOT NULL)
       AND NOT (OLD.status='ACTIVE' AND NEW.status='RETIRED'
        AND NEW.activated_by=OLD.activated_by AND NEW.activated_at=OLD.activated_at) THEN
        RAISE EXCEPTION 'invalid report detail schema transition';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER guard_medical_report_detail_schema BEFORE UPDATE ON health.medical_report_detail_schema
    FOR EACH ROW EXECUTE FUNCTION health.guard_medical_report_detail_schema();

CREATE TABLE health.medical_report_detail (
    tenant_id uuid NOT NULL,
    report_id uuid NOT NULL,
    external_report_number text,
    preparation_type text,
    schema_id uuid,
    schema_version text,
    specialty_details jsonb,
    PRIMARY KEY (tenant_id,report_id),
    CONSTRAINT fk_report_detail_report FOREIGN KEY (tenant_id,report_id)
        REFERENCES health.medical_report(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT fk_report_detail_schema FOREIGN KEY (tenant_id,schema_id)
        REFERENCES health.medical_report_detail_schema(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT ck_report_detail_external_number CHECK (external_report_number IS NULL OR length(external_report_number) BETWEEN 1 AND 128),
    CONSTRAINT ck_report_detail_prep CHECK (preparation_type IS NULL OR preparation_type ~ '^[A-Z][A-Z0-9_.-]{0,63}$'),
    CONSTRAINT ck_report_detail_schema_pair CHECK ((schema_id IS NULL) = (schema_version IS NULL)),
    CONSTRAINT ck_report_detail_object CHECK (specialty_details IS NULL OR jsonb_typeof(specialty_details) = 'object')
);
CREATE FUNCTION health.guard_medical_report_detail() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE report_status text;
BEGIN
    SELECT status INTO report_status FROM health.medical_report
     WHERE tenant_id=NEW.tenant_id AND id=NEW.report_id FOR UPDATE;
    IF report_status IS DISTINCT FROM 'DRAFT' THEN
        RAISE EXCEPTION 'decided medical report detail is immutable';
    END IF;
    IF NEW.schema_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM health.medical_report_detail_schema s
         WHERE s.tenant_id=NEW.tenant_id AND s.id=NEW.schema_id
           AND s.schema_version=NEW.schema_version
    ) THEN
        RAISE EXCEPTION 'report detail schema version mismatch';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER guard_medical_report_detail BEFORE INSERT OR UPDATE ON health.medical_report_detail
    FOR EACH ROW EXECUTE FUNCTION health.guard_medical_report_detail();
SELECT platform.enable_tenant_rls('health.medical_report_detail'::regclass);

DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kapsora_app') THEN
        GRANT SELECT, INSERT, UPDATE ON health.medical_report_detail_schema TO kapsora_app;
        GRANT SELECT, INSERT, UPDATE ON health.medical_report_detail TO kapsora_app;
    END IF;
END $$;
