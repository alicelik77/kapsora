-- A provision is an immutable rendering of a specific authorization/request state.
INSERT INTO iam.permission(code,description,sensitivity) VALUES
 ('provision.generate','Kaynak kapsamındaki provizyon formunu oluşturma','NORMAL'),
 ('provision.sign','Kaynak kapsamındaki provizyon imza teslimini kaydetme','SENSITIVE')
ON CONFLICT (code) DO NOTHING;

DO $migration$
DECLARE tenant uuid; previous_tenant text := current_setting('app.tenant_id', true);
BEGIN
 FOR tenant IN SELECT id FROM platform.tenant LOOP
  PERFORM set_config('app.tenant_id',tenant::text,true);
  INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
  SELECT tenant_id,id,permission_code FROM iam.role
  CROSS JOIN (VALUES('provision.generate'),('provision.sign')) AS p(permission_code)
  WHERE tenant_id=tenant AND code='PROVIDER_STAFF' AND is_system_role
  ON CONFLICT (tenant_id,role_id,permission_code) DO NOTHING;
 END LOOP;
 PERFORM set_config('app.tenant_id',coalesce(previous_tenant,''),true);
END $migration$;

CREATE TABLE service.provision_template (
    tenant_id uuid NOT NULL REFERENCES platform.tenant(id),
    program_id uuid NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    requires_discharge boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, program_id, version),
    FOREIGN KEY (tenant_id, program_id) REFERENCES benefit.program(tenant_id, id)
);
SELECT platform.enable_tenant_rls('service.provision_template'::regclass);
SELECT platform.make_append_only('service.provision_template'::regclass);

CREATE TABLE service.provision_artifact (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    tenant_id uuid NOT NULL REFERENCES platform.tenant(id),
    authorization_id uuid NOT NULL,
    request_id uuid NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    template_version integer NOT NULL CHECK (template_version > 0),
    source_authorization_version bigint NOT NULL,
    source_request_version integer NOT NULL,
    source_stay_version bigint,
    snapshot jsonb NOT NULL,
    content_sha256 bytea NOT NULL CHECK (octet_length(content_sha256) = 32),
    document_id uuid NOT NULL,
    generated_at timestamptz NOT NULL,
    generated_by uuid,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT uq_provision_artifact_id_tenant UNIQUE (tenant_id, id),
    CONSTRAINT uq_provision_revision UNIQUE (tenant_id, authorization_id, revision),
    CONSTRAINT uq_provision_document UNIQUE (tenant_id, document_id),
    FOREIGN KEY (tenant_id, authorization_id) REFERENCES service.authorization(tenant_id, id),
    FOREIGN KEY (tenant_id, request_id) REFERENCES service.service_request(tenant_id, id),
    FOREIGN KEY (tenant_id, document_id) REFERENCES document.object(tenant_id, id)
);
CREATE INDEX ix_provision_request ON service.provision_artifact (tenant_id, request_id, generated_at DESC);
SELECT platform.enable_tenant_rls('service.provision_artifact'::regclass);
SELECT platform.make_append_only('service.provision_artifact'::regclass);

CREATE TABLE service.provision_signature (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    tenant_id uuid NOT NULL REFERENCES platform.tenant(id),
    artifact_id uuid NOT NULL,
    recipient_name text NOT NULL CHECK (length(btrim(recipient_name)) BETWEEN 1 AND 200),
    collected_at timestamptz NOT NULL,
    collected_by uuid NOT NULL REFERENCES iam.actor(id),
    signed_document_id uuid,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT uq_provision_signature UNIQUE (tenant_id, artifact_id),
    FOREIGN KEY (tenant_id, artifact_id) REFERENCES service.provision_artifact(tenant_id, id),
    FOREIGN KEY (tenant_id, signed_document_id) REFERENCES document.object(tenant_id, id)
);
SELECT platform.enable_tenant_rls('service.provision_signature'::regclass);
SELECT platform.make_append_only('service.provision_signature'::regclass);

CREATE TABLE service.provision_access (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    tenant_id uuid NOT NULL REFERENCES platform.tenant(id),
    artifact_id uuid NOT NULL,
    accessed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    accessed_by uuid,
    action text NOT NULL CHECK (action IN ('DOWNLOAD','REPRINT')),
    FOREIGN KEY (tenant_id, artifact_id) REFERENCES service.provision_artifact(tenant_id, id)
);
SELECT platform.enable_tenant_rls('service.provision_access'::regclass);
SELECT platform.make_append_only('service.provision_access'::regclass);
DO $$ BEGIN
    IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
       AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
        GRANT SELECT ON service.provision_template TO kapsora_app;
        GRANT SELECT, INSERT ON service.provision_artifact, service.provision_signature,
            service.provision_access TO kapsora_app;
    END IF;
END $$;
