-- A report attachment remains clinical after its mutable document.link is removed.
-- This relation records the exact report identity, including dangling legacy IDs:
-- absence of the report must fail closed at the application boundary.
CREATE TABLE document.medical_report_protection (
    tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
    object_id uuid NOT NULL,
    report_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, object_id, report_id),
    CONSTRAINT fk_medical_report_protection_object
        FOREIGN KEY (tenant_id, object_id)
        REFERENCES document.object(tenant_id, id) ON DELETE RESTRICT
);

CREATE INDEX ix_medical_report_protection_report
    ON document.medical_report_protection (tenant_id, report_id);

INSERT INTO document.medical_report_protection (tenant_id, object_id, report_id)
SELECT DISTINCT tenant_id, object_id, aggregate_id
  FROM document.link
 WHERE aggregate_type = 'MEDICAL_REPORT'
ON CONFLICT DO NOTHING;

SELECT platform.enable_tenant_rls('document.medical_report_protection'::regclass);

DO $$ BEGIN
    IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
       AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kapsora_app') THEN
        GRANT SELECT, INSERT ON document.medical_report_protection TO kapsora_app;
    END IF;
END $$;
