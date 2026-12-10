-- Clinical claim-line metadata references tenant-maintained, date-valid catalogue rows.
-- The existing claim line remains the unit priced by the contract/rules engine.
CREATE TABLE claim.claim_line_specialty (
    tenant_id uuid NOT NULL,
    claim_line_id uuid NOT NULL,
    version_id uuid NOT NULL,
    item_kind text NOT NULL CHECK (item_kind IN ('DEVICE','SURGERY')),
    device_barcode text,
    device_code_system_id uuid,
    device_code_system_code text,
    device_code_system_version text,
    device_code_value_id uuid,
    device_mapping_id uuid,
    operator_practitioner_id uuid,
    anesthetist_practitioner_id uuid,
    operating_room_service_definition_id uuid,
    criterion_code_system_id uuid,
    criterion_code_system_version text,
    special_circumstance_codes text[] NOT NULL DEFAULT '{}',
    PRIMARY KEY (tenant_id,claim_line_id),
    CONSTRAINT fk_claim_specialty_line FOREIGN KEY (tenant_id,claim_line_id)
        REFERENCES claim.claim_line(tenant_id,id) ON DELETE CASCADE,
    CONSTRAINT fk_claim_specialty_version FOREIGN KEY (tenant_id,version_id)
        REFERENCES claim.claim_version(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT fk_claim_specialty_device_system FOREIGN KEY (tenant_id,device_code_system_id)
        REFERENCES catalog.code_system(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT fk_claim_specialty_device_value FOREIGN KEY (tenant_id,device_code_value_id)
        REFERENCES catalog.code_value(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT fk_claim_specialty_device_mapping FOREIGN KEY (tenant_id,device_mapping_id)
        REFERENCES catalog.service_code_mapping(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT fk_claim_specialty_operator FOREIGN KEY (tenant_id,operator_practitioner_id)
        REFERENCES provider.practitioner(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT fk_claim_specialty_anesthetist FOREIGN KEY (tenant_id,anesthetist_practitioner_id)
        REFERENCES provider.practitioner(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT fk_claim_specialty_room_service FOREIGN KEY (tenant_id,operating_room_service_definition_id)
        REFERENCES catalog.service_definition(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT fk_claim_specialty_criterion_system FOREIGN KEY (tenant_id,criterion_code_system_id)
        REFERENCES catalog.code_system(tenant_id,id) ON DELETE RESTRICT,
    CONSTRAINT ck_claim_specialty_shape CHECK (
      (item_kind='DEVICE' AND device_barcode IS NOT NULL AND device_code_system_id IS NOT NULL
       AND device_code_system_code IS NOT NULL AND device_code_system_version IS NOT NULL
       AND device_code_value_id IS NOT NULL AND device_mapping_id IS NOT NULL
       AND operator_practitioner_id IS NULL AND anesthetist_practitioner_id IS NULL
       AND operating_room_service_definition_id IS NULL AND criterion_code_system_id IS NULL
       AND criterion_code_system_version IS NULL
       AND cardinality(special_circumstance_codes)=0)
      OR
      (item_kind='SURGERY' AND device_barcode IS NULL AND device_code_system_id IS NULL
       AND device_code_system_code IS NULL AND device_code_system_version IS NULL
       AND device_code_value_id IS NULL AND device_mapping_id IS NULL
       AND operator_practitioner_id IS NOT NULL
       AND (criterion_code_system_id IS NULL OR criterion_code_system_version IS NOT NULL)
       AND (cardinality(special_circumstance_codes)=0 OR criterion_code_system_id IS NOT NULL))
    ),
    CONSTRAINT ck_claim_specialty_barcode CHECK (device_barcode IS NULL OR length(device_barcode) BETWEEN 1 AND 64),
    CONSTRAINT ck_claim_specialty_criteria_count CHECK (cardinality(special_circumstance_codes)<=16)
);
CREATE INDEX ix_claim_line_specialty_version ON claim.claim_line_specialty (tenant_id,version_id);

CREATE FUNCTION claim.guard_claim_line_specialty() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE version_status text;
BEGIN
    SELECT status INTO version_status FROM claim.claim_version
     WHERE tenant_id=NEW.tenant_id AND id=NEW.version_id FOR UPDATE;
    IF version_status IS DISTINCT FROM 'DRAFT' THEN
        RAISE EXCEPTION 'submitted claim line specialty is immutable';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM claim.claim_line l
        WHERE l.tenant_id=NEW.tenant_id AND l.id=NEW.claim_line_id AND l.version_id=NEW.version_id) THEN
        RAISE EXCEPTION 'claim line specialty version mismatch';
    END IF;
    RETURN NEW;
END $$;

-- Existing clinical staff need named practitioner choices for their own organization.
-- The provider repository applies the role's ORGANIZATION scope on reads.
DO $migration$
DECLARE tenant uuid;
    previous_tenant text := current_setting('app.tenant_id', true);
BEGIN
    FOR tenant IN SELECT id FROM platform.tenant LOOP
        PERFORM set_config('app.tenant_id', tenant::text, true);
        INSERT INTO iam.role_permission (tenant_id,role_id,permission_code)
        SELECT tenant_id,id,'provider.read' FROM iam.role
        WHERE tenant_id=tenant AND code='PROVIDER_STAFF' AND is_system_role
        ON CONFLICT (tenant_id,role_id,permission_code) DO NOTHING;
    END LOOP;
    PERFORM set_config('app.tenant_id', coalesce(previous_tenant, ''), true);
END
$migration$;
CREATE TRIGGER guard_claim_line_specialty BEFORE INSERT OR UPDATE ON claim.claim_line_specialty
    FOR EACH ROW EXECUTE FUNCTION claim.guard_claim_line_specialty();
SELECT platform.enable_tenant_rls('claim.claim_line_specialty'::regclass);
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON claim.claim_line_specialty TO kapsora_app;
    END IF;
END $$;
