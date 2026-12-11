-- Structural evidence is separate from fiscal trust and financial state.
ALTER TABLE fiscal.review_inbox ADD CONSTRAINT uq_fiscal_review_source_hash UNIQUE(tenant_id,id,raw_sha256);

CREATE TABLE fiscal.xml_validation_evidence (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 inbox_id uuid NOT NULL,
 raw_sha256 bytea NOT NULL CHECK (octet_length(raw_sha256)=32),
 schema_manifest_sha256 bytea NOT NULL CHECK (octet_length(schema_manifest_sha256)=32),
 schema_archive_sha256 bytea NOT NULL CHECK (octet_length(schema_archive_sha256)=32),
 engine_version text NOT NULL CHECK (length(engine_version) BETWEEN 1 AND 128),
 policy_version text NOT NULL CHECK (length(policy_version) BETWEEN 1 AND 64),
 xsd_outcome text NOT NULL CHECK (xsd_outcome IN ('PASS','REJECT','UNSUPPORTED')),
 rules_outcome text NOT NULL DEFAULT 'UNAVAILABLE' CHECK (rules_outcome='UNAVAILABLE'),
 signature_outcome text NOT NULL DEFAULT 'NOT_CHECKED' CHECK (signature_outcome='NOT_CHECKED'),
 checked_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CONSTRAINT fk_fiscal_xml_evidence_source FOREIGN KEY(tenant_id,inbox_id,raw_sha256) REFERENCES fiscal.review_inbox(tenant_id,id,raw_sha256) ON DELETE RESTRICT,
 CONSTRAINT uq_fiscal_xml_evidence_identity UNIQUE(tenant_id,inbox_id,raw_sha256,schema_manifest_sha256,engine_version,policy_version)
);

CREATE TABLE fiscal.xml_validation_attempt (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 inbox_id uuid NOT NULL,
 raw_sha256 bytea NOT NULL CHECK (octet_length(raw_sha256)=32),
 schema_manifest_sha256 bytea NOT NULL CHECK (octet_length(schema_manifest_sha256)=32),
 engine_version text NOT NULL CHECK (length(engine_version) BETWEEN 1 AND 128),
 policy_version text NOT NULL CHECK (length(policy_version) BETWEEN 1 AND 64),
 outcome text NOT NULL CHECK (outcome IN ('RESOURCE_LIMIT','UNAVAILABLE','INTERNAL')),
 checked_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CONSTRAINT fk_fiscal_xml_attempt_source FOREIGN KEY(tenant_id,inbox_id,raw_sha256) REFERENCES fiscal.review_inbox(tenant_id,id,raw_sha256) ON DELETE RESTRICT
);
CREATE INDEX ix_fiscal_xml_attempt_latest ON fiscal.xml_validation_attempt(tenant_id,inbox_id,checked_at DESC,id DESC);
SELECT platform.enable_tenant_rls('fiscal.xml_validation_evidence'::regclass);
SELECT platform.enable_tenant_rls('fiscal.xml_validation_attempt'::regclass);
SELECT platform.make_append_only('fiscal.xml_validation_evidence'::regclass);
SELECT platform.make_append_only('fiscal.xml_validation_attempt'::regclass);
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT ON fiscal.xml_validation_evidence,fiscal.xml_validation_attempt TO kapsora_app;
 END IF;
END $$;
