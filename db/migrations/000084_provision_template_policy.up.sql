-- Operator-managed versions of provision discharge policy. Legacy provision_template
-- rows remain readable for sites that configured them before this workflow.
CREATE TABLE service.provision_template_policy (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id),
 program_id uuid NOT NULL,
 version integer NOT NULL CHECK(version>0),
 effective_from date NOT NULL,
 requires_discharge boolean NOT NULL,
 source_ref text NOT NULL CHECK(length(btrim(source_ref)) BETWEEN 1 AND 500),
 status text NOT NULL DEFAULT 'DRAFT' CHECK(status IN ('DRAFT','ACTIVE')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 created_by uuid NOT NULL REFERENCES iam.actor(id),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_by uuid REFERENCES iam.actor(id),
 activated_at timestamptz,
 activated_by uuid REFERENCES iam.actor(id),
 row_version bigint NOT NULL DEFAULT 1,
 CONSTRAINT uq_provision_template_policy_tenant_id UNIQUE(tenant_id,id),
 CONSTRAINT uq_provision_template_policy_version UNIQUE(tenant_id,program_id,version),
 FOREIGN KEY(tenant_id,program_id) REFERENCES benefit.program(tenant_id,id),
 CONSTRAINT ck_provision_template_policy_checker CHECK (
   (status='DRAFT' AND activated_at IS NULL AND activated_by IS NULL) OR
   (status='ACTIVE' AND activated_at IS NOT NULL AND activated_by IS NOT NULL AND activated_by<>created_by))
);
CREATE INDEX ix_provision_template_policy_effective ON service.provision_template_policy
 (tenant_id,program_id,effective_from DESC,version DESC) WHERE status='ACTIVE';
SELECT platform.enable_tenant_rls('service.provision_template_policy'::regclass);
SELECT platform.attach_touch_row('service.provision_template_policy'::regclass);
CREATE FUNCTION service.guard_provision_template_policy() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.tenant_id,NEW.program_id,NEW.version,NEW.effective_from,NEW.requires_discharge,NEW.source_ref,NEW.created_by)
  IS DISTINCT FROM
  (OLD.tenant_id,OLD.program_id,OLD.version,OLD.effective_from,OLD.requires_discharge,OLD.source_ref,OLD.created_by)
 THEN RAISE EXCEPTION 'provision template policy content is immutable'; END IF;
 IF NOT (OLD.status='DRAFT' AND NEW.status='ACTIVE' AND NEW.activated_by<>OLD.created_by AND NEW.activated_at IS NOT NULL)
 THEN RAISE EXCEPTION 'invalid provision template policy transition'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_provision_template_policy BEFORE UPDATE ON service.provision_template_policy
 FOR EACH ROW EXECUTE FUNCTION service.guard_provision_template_policy();
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
    AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT,UPDATE ON service.provision_template_policy TO kapsora_app;
 END IF;
END $$;
