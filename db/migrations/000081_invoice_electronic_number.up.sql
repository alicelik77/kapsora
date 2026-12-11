-- A later electronic-document number is distinct from the provider's invoice_number.
ALTER TABLE billing.invoice ADD COLUMN electronic_invoice_number text;
ALTER TABLE billing.invoice ADD CONSTRAINT ck_invoice_electronic_number
 CHECK (electronic_invoice_number IS NULL OR electronic_invoice_number ~ '^[A-Za-z0-9][A-Za-z0-9._/-]{0,63}$');
CREATE UNIQUE INDEX uq_invoice_electronic_number_live ON billing.invoice
 (tenant_id,provider_organization_id,fiscal_year,electronic_invoice_number)
 WHERE electronic_invoice_number IS NOT NULL AND status <> 'CANCELLED';

CREATE TABLE billing.provider_einvoice_capability (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id),
 provider_organization_id uuid NOT NULL,
 version integer NOT NULL CHECK(version>0),
 effective_from date NOT NULL,
 status text NOT NULL DEFAULT 'DRAFT' CHECK(status IN ('DRAFT','ACTIVE','RETIRED')),
 copy_on_submit boolean NOT NULL DEFAULT false,
 source_ref text NOT NULL CHECK(length(btrim(source_ref)) BETWEEN 1 AND 500),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 created_by uuid NOT NULL REFERENCES iam.actor(id),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_by uuid REFERENCES iam.actor(id),
 activated_at timestamptz,
 activated_by uuid REFERENCES iam.actor(id),
 row_version bigint NOT NULL DEFAULT 1,
 CONSTRAINT uq_provider_einvoice_capability_id_tenant UNIQUE(tenant_id,id),
 CONSTRAINT uq_provider_einvoice_capability_version UNIQUE(tenant_id,provider_organization_id,version),
 FOREIGN KEY(tenant_id,provider_organization_id) REFERENCES directory.tenant_organization(tenant_id,id),
 CONSTRAINT ck_provider_einvoice_capability_activation CHECK
   ((status='DRAFT' AND activated_at IS NULL AND activated_by IS NULL) OR
    (status<>'DRAFT' AND activated_at IS NOT NULL AND activated_by IS NOT NULL AND activated_by<>created_by))
);
CREATE INDEX ix_provider_einvoice_capability_active ON billing.provider_einvoice_capability
 (tenant_id,provider_organization_id,effective_from DESC) WHERE status='ACTIVE';
SELECT platform.enable_tenant_rls('billing.provider_einvoice_capability'::regclass);
SELECT platform.attach_touch_row('billing.provider_einvoice_capability'::regclass);
CREATE FUNCTION billing.guard_provider_einvoice_capability() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.tenant_id,NEW.provider_organization_id,NEW.version,NEW.effective_from,NEW.copy_on_submit,NEW.source_ref,NEW.created_by)
  IS DISTINCT FROM
    (OLD.tenant_id,OLD.provider_organization_id,OLD.version,OLD.effective_from,OLD.copy_on_submit,OLD.source_ref,OLD.created_by)
 THEN RAISE EXCEPTION 'provider e-invoice capability content is immutable'; END IF;
 IF NOT (OLD.status='DRAFT' AND NEW.status='ACTIVE' AND NEW.activated_by<>OLD.created_by AND NEW.activated_at IS NOT NULL)
    AND NOT (OLD.status='ACTIVE' AND NEW.status='RETIRED' AND NEW.activated_by=OLD.activated_by)
 THEN RAISE EXCEPTION 'invalid provider e-invoice capability transition'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_provider_einvoice_capability BEFORE UPDATE ON billing.provider_einvoice_capability
 FOR EACH ROW EXECUTE FUNCTION billing.guard_provider_einvoice_capability();

CREATE TABLE billing.invoice_electronic_number_event (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id),
 invoice_id uuid NOT NULL,
 previous_number text,
 new_number text NOT NULL,
 capability_id uuid,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 recorded_by uuid NOT NULL REFERENCES iam.actor(id),
 FOREIGN KEY(tenant_id,invoice_id) REFERENCES billing.invoice(tenant_id,id),
 FOREIGN KEY(tenant_id,capability_id) REFERENCES billing.provider_einvoice_capability(tenant_id,id)
);
SELECT platform.enable_tenant_rls('billing.invoice_electronic_number_event'::regclass);
SELECT platform.make_append_only('billing.invoice_electronic_number_event'::regclass);

DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on'
  AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT,UPDATE ON billing.provider_einvoice_capability TO kapsora_app;
  GRANT SELECT,INSERT ON billing.invoice_electronic_number_event TO kapsora_app;
 END IF;
END $$;
