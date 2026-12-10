-- Keep each exact logical document/invoice relationship after mutable links or
-- invoice headers change. A dangling invoice ID remains restrictive at read time.
CREATE TABLE document.invoice_protection (
    tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
    object_id uuid NOT NULL,
    invoice_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, object_id, invoice_id),
    CONSTRAINT fk_invoice_protection_object
        FOREIGN KEY (tenant_id, object_id)
        REFERENCES document.object(tenant_id, id) ON DELETE RESTRICT
);

CREATE INDEX ix_invoice_protection_invoice
    ON document.invoice_protection (tenant_id, invoice_id);

INSERT INTO document.invoice_protection (tenant_id, object_id, invoice_id)
SELECT tenant_id, object_id, aggregate_id
  FROM document.link
 WHERE aggregate_type = 'INVOICE'
UNION
SELECT tenant_id, document_id, id
  FROM billing.invoice
 WHERE document_id IS NOT NULL
ON CONFLICT DO NOTHING;

SELECT platform.enable_tenant_rls('document.invoice_protection'::regclass);

DO $$ BEGIN
    IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
       AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kapsora_app') THEN
        REVOKE ALL ON document.invoice_protection FROM kapsora_app;
        GRANT SELECT, INSERT ON document.invoice_protection TO kapsora_app;
    END IF;
END $$;
