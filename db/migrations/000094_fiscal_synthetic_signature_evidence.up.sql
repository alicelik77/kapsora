-- Isolated synthetic signature evidence. No fiscal trust or inbox status change.
INSERT INTO iam.permission(code,description,sensitivity) VALUES
 ('fiscal.signature.verify','Sentetik e-Belge XML imza kanitini kontrol et','NORMAL')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE fiscal.signature_evidence (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 inbox_id uuid NOT NULL,
 raw_sha256 bytea NOT NULL CHECK(octet_length(raw_sha256)=32),
 policy_sha256 bytea NOT NULL CHECK(octet_length(policy_sha256)=32),
 fixture_key text NOT NULL CHECK(length(fixture_key) BETWEEN 1 AND 80),
 fixture_sha256 bytea NOT NULL CHECK(octet_length(fixture_sha256)=32),
 root_sha256 bytea NOT NULL CHECK(octet_length(root_sha256)=32),
 allowed_signer_sha256 bytea NOT NULL CHECK(octet_length(allowed_signer_sha256)=32),
 engine_version text NOT NULL CHECK(length(engine_version) BETWEEN 1 AND 128),
 policy_version text NOT NULL CHECK(length(policy_version) BETWEEN 1 AND 80),
 evaluation_at timestamptz NOT NULL,
 integrity_outcome text NOT NULL CHECK(integrity_outcome IN('PASS','REJECT','UNSUPPORTED','NOT_CHECKED')),
 signer_outcome text NOT NULL CHECK(signer_outcome IN('PASS','REJECT','UNSUPPORTED')),
 revocation_outcome text NOT NULL DEFAULT 'NOT_CHECKED' CHECK(revocation_outcome='NOT_CHECKED'),
 trust_domain text NOT NULL DEFAULT 'SYNTHETIC_TEST' CHECK(trust_domain='SYNTHETIC_TEST'),
 signer_sha256 bytea CHECK(signer_sha256 IS NULL OR octet_length(signer_sha256)=32),
 covered_element text NOT NULL DEFAULT '' CHECK(length(covered_element)<=160),
 checked_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CONSTRAINT ck_fiscal_signature_pass_shape CHECK(integrity_outcome<>'PASS' OR (signer_outcome='PASS' AND signer_sha256 IS NOT NULL AND signer_sha256=allowed_signer_sha256 AND covered_element='{urn:oasis:names:specification:ubl:schema:xsd:Invoice-2}Invoice')),
 CONSTRAINT fk_fiscal_signature_evidence_source FOREIGN KEY(tenant_id,inbox_id,raw_sha256)
  REFERENCES fiscal.review_inbox(tenant_id,id,raw_sha256) ON DELETE RESTRICT,
 CONSTRAINT uq_fiscal_signature_evidence_identity UNIQUE(tenant_id,inbox_id,raw_sha256,policy_sha256,engine_version,policy_version,evaluation_at)
);
CREATE TABLE fiscal.signature_attempt (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 inbox_id uuid NOT NULL,
 raw_sha256 bytea NOT NULL CHECK(octet_length(raw_sha256)=32),
 policy_sha256 bytea NOT NULL CHECK(octet_length(policy_sha256)=32),
 fixture_key text NOT NULL CHECK(length(fixture_key) BETWEEN 1 AND 80),
 fixture_sha256 bytea NOT NULL CHECK(octet_length(fixture_sha256)=32),
 engine_version text NOT NULL CHECK(length(engine_version) BETWEEN 1 AND 128),
 policy_version text NOT NULL CHECK(length(policy_version) BETWEEN 1 AND 80),
 evaluation_at timestamptz NOT NULL,
 outcome text NOT NULL CHECK(outcome IN('RESOURCE_LIMIT','UNAVAILABLE','INTERNAL')),
 checked_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CONSTRAINT fk_fiscal_signature_attempt_source FOREIGN KEY(tenant_id,inbox_id,raw_sha256)
  REFERENCES fiscal.review_inbox(tenant_id,id,raw_sha256) ON DELETE RESTRICT
);
CREATE INDEX ix_fiscal_signature_attempt_latest ON fiscal.signature_attempt(tenant_id,inbox_id,checked_at DESC,id DESC);
SELECT platform.enable_tenant_rls('fiscal.signature_evidence'::regclass);
SELECT platform.enable_tenant_rls('fiscal.signature_attempt'::regclass);
SELECT platform.make_append_only('fiscal.signature_evidence'::regclass);
SELECT platform.make_append_only('fiscal.signature_attempt'::regclass);
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT ON fiscal.signature_evidence,fiscal.signature_attempt TO kapsora_app;
 END IF;
END $$;
