-- Separate, append-only observations of supplied synthetic direct CRLs.
ALTER TABLE fiscal.signature_evidence ADD CONSTRAINT uq_fiscal_signature_evidence_tenant_id UNIQUE(tenant_id,id);
ALTER TABLE fiscal.signature_evidence ADD CONSTRAINT uq_fiscal_signature_evidence_bound UNIQUE(tenant_id,id,inbox_id,raw_sha256,policy_sha256);

CREATE TABLE fiscal.revocation_evidence (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 inbox_id uuid NOT NULL,
 signature_evidence_id uuid NOT NULL,
 raw_sha256 bytea NOT NULL CHECK(octet_length(raw_sha256)=32),
 policy_sha256 bytea NOT NULL CHECK(octet_length(policy_sha256)=32),
 issuer_sha256 bytea NOT NULL CHECK(octet_length(issuer_sha256)=32),
 leaf_sha256 bytea NOT NULL CHECK(octet_length(leaf_sha256)=32),
 crl_sha256 bytea NOT NULL CHECK(octet_length(crl_sha256)=32),
 crl_der bytea NOT NULL CHECK(octet_length(crl_der) BETWEEN 1 AND 716800),
 engine_version text NOT NULL CHECK(length(engine_version) BETWEEN 1 AND 128),
 policy_version text NOT NULL CHECK(length(policy_version) BETWEEN 1 AND 80),
 evaluation_at timestamptz NOT NULL,
 this_update timestamptz NOT NULL,
 next_update timestamptz NOT NULL CHECK(next_update>this_update),
 outcome text NOT NULL CHECK(outcome IN ('GOOD','REVOKED')),
 checked_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CONSTRAINT ck_fiscal_crl_bytes CHECK(sha256(crl_der)=crl_sha256),
 CONSTRAINT ck_fiscal_crl_freshness CHECK(evaluation_at>=this_update AND evaluation_at<next_update),
 CONSTRAINT fk_fiscal_crl_signature FOREIGN KEY(tenant_id,signature_evidence_id,inbox_id,raw_sha256,policy_sha256)
  REFERENCES fiscal.signature_evidence(tenant_id,id,inbox_id,raw_sha256,policy_sha256) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_crl_source FOREIGN KEY(tenant_id,inbox_id,raw_sha256)
  REFERENCES fiscal.review_inbox(tenant_id,id,raw_sha256) ON DELETE RESTRICT,
 CONSTRAINT uq_fiscal_crl_identity UNIQUE(tenant_id,inbox_id,signature_evidence_id,raw_sha256,policy_sha256,issuer_sha256,leaf_sha256,crl_sha256,engine_version,policy_version,evaluation_at)
);
CREATE INDEX ix_fiscal_crl_current ON fiscal.revocation_evidence(tenant_id,inbox_id,raw_sha256,policy_sha256,checked_at DESC,id DESC);
SELECT platform.enable_tenant_rls('fiscal.revocation_evidence'::regclass);
SELECT platform.make_append_only('fiscal.revocation_evidence'::regclass);
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT ON fiscal.revocation_evidence TO kapsora_app;
 END IF;
END $$;
