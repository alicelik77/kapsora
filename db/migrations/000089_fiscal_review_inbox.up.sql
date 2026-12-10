-- Local evidence review only. This schema does not validate or issue fiscal documents.
CREATE SCHEMA IF NOT EXISTS fiscal;

INSERT INTO iam.permission(code,description,sensitivity) VALUES
 ('fiscal.edocument.import','e-Belge XML kanıtını inceleme kuyruğuna alma','NORMAL')
ON CONFLICT (code) DO NOTHING;

-- Upgrade existing finance reviewer system roles only when their prior finance
-- authority is intact. A customised role with deliberately removed grants is
-- not widened by this migration.
DO $migration$
DECLARE
 tenant uuid;
 previous_tenant text := current_setting('app.tenant_id', true);
BEGIN
 FOR tenant IN SELECT id FROM platform.tenant LOOP
  PERFORM set_config('app.tenant_id',tenant::text,true);
  INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
  SELECT r.tenant_id,r.id,p.code
    FROM iam.role r
    CROSS JOIN (VALUES ('fiscal.edocument.import'),('provider.read'),('document.upload')) AS p(code)
   WHERE r.tenant_id=tenant AND r.code='FINANCIAL_REVIEWER' AND r.is_system_role
     AND EXISTS(SELECT 1 FROM iam.role_permission x WHERE x.tenant_id=r.tenant_id AND x.role_id=r.id AND x.permission_code='fiscal.edocument.read')
     AND EXISTS(SELECT 1 FROM iam.role_permission x WHERE x.tenant_id=r.tenant_id AND x.role_id=r.id AND x.permission_code='fiscal.edocument.match')
     AND EXISTS(SELECT 1 FROM iam.role_permission x WHERE x.tenant_id=r.tenant_id AND x.role_id=r.id AND x.permission_code='invoice.manage')
  ON CONFLICT DO NOTHING;
 END LOOP;
 PERFORM set_config('app.tenant_id',coalesce(previous_tenant,''),true);
END
$migration$;

CREATE TABLE fiscal.review_inbox (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 document_id uuid NOT NULL,
 provider_organization_id uuid NOT NULL,
 xml_uuid uuid NOT NULL CHECK (xml_uuid <> '00000000-0000-0000-0000-000000000000'::uuid),
 raw_sha256 bytea NOT NULL CHECK (octet_length(raw_sha256)=32),
 invoice_number text NOT NULL CHECK (length(invoice_number) BETWEEN 1 AND 64),
 issue_date date NOT NULL,
 profile_id text NOT NULL DEFAULT '' CHECK (length(profile_id)<=64),
 invoice_type_code text NOT NULL DEFAULT '' CHECK (length(invoice_type_code)<=64),
 currency_code char(3) NOT NULL CHECK (currency_code ~ '^[A-Z]{3}$'),
 payable_amount text NOT NULL CHECK (length(payable_amount) BETWEEN 1 AND 4096 AND payable_amount ~ '^-?[0-9]+(\.[0-9]+)?$'),
 trust_status text NOT NULL DEFAULT 'PARSED_UNVERIFIED' CHECK (trust_status='PARSED_UNVERIFIED'),
 review_status text NOT NULL DEFAULT 'UNMATCHED' CHECK (review_status IN ('UNMATCHED','LINKED_TO_MANUAL_INVOICE')),
 invoice_id uuid,
 created_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 row_version bigint NOT NULL DEFAULT 1 CHECK (row_version>=1),
 CONSTRAINT uq_fiscal_review_tenant_id UNIQUE (tenant_id,id),
 CONSTRAINT uq_fiscal_review_xml_uuid UNIQUE (tenant_id,xml_uuid),
 CONSTRAINT uq_fiscal_review_raw_hash UNIQUE (tenant_id,raw_sha256),
 CONSTRAINT fk_fiscal_review_document FOREIGN KEY(tenant_id,document_id) REFERENCES document.object(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_review_provider FOREIGN KEY(tenant_id,provider_organization_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_review_invoice FOREIGN KEY(tenant_id,invoice_id) REFERENCES billing.invoice(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_fiscal_review_association CHECK ((review_status='UNMATCHED' AND invoice_id IS NULL) OR (review_status='LINKED_TO_MANUAL_INVOICE' AND invoice_id IS NOT NULL))
);
CREATE UNIQUE INDEX uq_fiscal_review_current_invoice ON fiscal.review_inbox(tenant_id,invoice_id) WHERE invoice_id IS NOT NULL;
CREATE INDEX ix_fiscal_review_provider_page ON fiscal.review_inbox(tenant_id,provider_organization_id,id DESC);
CREATE INDEX ix_fiscal_review_status_page ON fiscal.review_inbox(tenant_id,review_status,id DESC);

CREATE FUNCTION fiscal.guard_review_inbox() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.tenant_id,NEW.document_id,NEW.provider_organization_id,NEW.xml_uuid,NEW.raw_sha256,
     NEW.invoice_number,NEW.issue_date,NEW.profile_id,NEW.invoice_type_code,NEW.currency_code,
     NEW.payable_amount,NEW.trust_status,NEW.created_by,NEW.created_at)
 IS DISTINCT FROM
    (OLD.tenant_id,OLD.document_id,OLD.provider_organization_id,OLD.xml_uuid,OLD.raw_sha256,
     OLD.invoice_number,OLD.issue_date,OLD.profile_id,OLD.invoice_type_code,OLD.currency_code,
     OLD.payable_amount,OLD.trust_status,OLD.created_by,OLD.created_at)
 OR NEW.row_version <> OLD.row_version+1 OR NEW.updated_at <= OLD.updated_at THEN
  RAISE EXCEPTION 'fiscal review evidence is immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_review_inbox BEFORE UPDATE ON fiscal.review_inbox FOR EACH ROW EXECUTE FUNCTION fiscal.guard_review_inbox();

CREATE TABLE fiscal.review_event (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 inbox_id uuid NOT NULL,
 action text NOT NULL CHECK (action IN ('LINK','REPLACE','UNLINK')),
 previous_invoice_id uuid,
 invoice_id uuid,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CONSTRAINT fk_fiscal_event_inbox FOREIGN KEY(tenant_id,inbox_id) REFERENCES fiscal.review_inbox(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_event_previous_invoice FOREIGN KEY(tenant_id,previous_invoice_id) REFERENCES billing.invoice(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_event_invoice FOREIGN KEY(tenant_id,invoice_id) REFERENCES billing.invoice(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_fiscal_event_shape CHECK (
  (action='LINK' AND previous_invoice_id IS NULL AND invoice_id IS NOT NULL) OR
  (action='REPLACE' AND previous_invoice_id IS NOT NULL AND invoice_id IS NOT NULL AND previous_invoice_id<>invoice_id) OR
  (action='UNLINK' AND previous_invoice_id IS NOT NULL AND invoice_id IS NULL))
);
CREATE INDEX ix_fiscal_review_event_history ON fiscal.review_event(tenant_id,inbox_id,occurred_at DESC,id DESC);

SELECT platform.enable_tenant_rls('fiscal.review_inbox'::regclass);
SELECT platform.enable_tenant_rls('fiscal.review_event'::regclass);
SELECT platform.make_append_only('fiscal.review_event'::regclass);

DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT USAGE ON SCHEMA fiscal TO kapsora_app;
  GRANT SELECT,INSERT,UPDATE ON fiscal.review_inbox TO kapsora_app;
  GRANT SELECT,INSERT ON fiscal.review_event TO kapsora_app;
 END IF;
END $$;
